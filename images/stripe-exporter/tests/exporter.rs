mod common;

use common::{Shared, config, serve, stub};
use stripe_exporter::{
    client::Stripe,
    metrics::Seen,
    sample::sample,
    server::{Cache, router, run_once},
};

// A fixed instant, 12 hours into its UTC day.
const NOW: i64 = 1_797_508_800;

async fn sampled(s: &Shared) -> anyhow::Result<stripe_exporter::metrics::Snapshot> {
    let cfg = config(&serve(s.clone()).await);
    let mut stripe = Stripe::new(Stripe::http_client(&cfg)?, &cfg, "rk_test_fake".into());
    sample(&mut stripe, NOW).await
}

#[tokio::test]
async fn mrr_is_normalised_discounted_and_per_currency() {
    let s = stub();
    let snap = sampled(&s).await.unwrap();
    // sub_1 10.00, sub_2 120.00/yr = 10.00, sub_3 4 x 5.00 less 25% = 15.00, sub_6 10.00 less a
    // coupon read by id (2.00) = 8.00; the trialing sub_4 is out.
    assert_eq!(snap.mrr["usd"], 43.0);
    assert_eq!(snap.mrr["eur"], 20.0);
    assert_eq!(snap.active_by_price["price_basic"], 2);
    assert_eq!(snap.active_by_price["price_pro_year"], 1);
    assert_eq!(snap.active_by_price["price_team"], 1);
    assert_eq!(snap.active_by_price["price_basic_eur"], 1);
    assert!(!snap.active_by_price.contains_key("price_missing"));
    // Created today: every sub bar the incomplete one, trialing included.
    assert_eq!(snap.created_today, 6);
    assert_eq!(snap.canceled_today, 3);
    assert_eq!(snap.gross["usd"], 75.0);
    assert_eq!(snap.gross["eur"], 10.0);
    assert_eq!(snap.refunds["usd"], 10.0);
    assert_eq!(snap.disputes["usd"], 20.0);
    assert!((snap.fees["usd"] - 18.30).abs() < 1e-9);
    assert!((snap.fees["eur"] - 0.60).abs() < 1e-9);
}

#[tokio::test]
async fn lists_are_paged_with_starting_after_and_filtered_by_day() {
    let s = stub();
    sampled(&s).await.unwrap();
    let s = s.lock().unwrap();
    let subs: Vec<_> = s
        .log
        .iter()
        .filter(|(p, q)| p == "/v1/subscriptions" && q.get("status").is_some_and(|v| v == "active"))
        .collect();
    // 5 active subs, 2 per page: 3 pages, each after the last id of the one before.
    assert_eq!(subs.len(), 3);
    assert_eq!(subs[0].1.get("starting_after"), None);
    assert_eq!(subs[1].1["starting_after"], "sub_2");
    assert_eq!(subs[2].1["starting_after"], "sub_5");
    assert!(subs.iter().all(|(_, q)| q["limit"] == "100" && q["expand[]"] == "data.discounts"));
    let midnight = (NOW - NOW % 86_400).to_string();
    let events: Vec<_> = s.log.iter().filter(|(p, _)| p == "/v1/events").collect();
    assert_eq!(events.len(), 2);
    assert!(events.iter().all(|(_, q)| q["created[gte]"] == midnight && q["type"] == "customer.subscription.deleted"));
    // The key goes as a bearer token on every request.
    assert!(s.keys.iter().all(|k| k == "Bearer rk_test_fake"));
}

#[tokio::test]
async fn a_429_is_retried_then_succeeds() {
    let s = stub();
    s.lock().unwrap().throttle = 2;
    let snap = sampled(&s).await.unwrap();
    assert_eq!(snap.mrr["usd"], 43.0);
}

#[tokio::test]
async fn a_stripe_error_fails_the_sample_without_leaking_its_message() {
    let s = stub();
    s.lock().unwrap().fail = Some((403, "invalid_request_error", "secret_key_required"));
    let err = format!("{:#}", sampled(&s).await.unwrap_err());
    assert!(
        err.contains("403") && err.contains("invalid_request_error") && err.contains("secret_key_required"),
        "{err}"
    );
    assert!(!err.contains("cus_secret"), "{err}");
    // A 4xx is final: one request, no retry.
    assert_eq!(s.lock().unwrap().log.len(), 1);
}

#[tokio::test]
async fn a_persistent_5xx_gives_up_after_the_attempt_limit() {
    let s = stub();
    s.lock().unwrap().fail = Some((500, "api_error", "x"));
    assert!(sampled(&s).await.is_err());
    assert_eq!(s.lock().unwrap().log.len(), 3);
}

#[tokio::test]
async fn metrics_serve_the_cache_carry_no_personal_data_and_survive_a_failed_pass() {
    let s = stub();
    let cfg = config(&serve(s.clone()).await);
    let http = Stripe::http_client(&cfg).unwrap();
    let cache = Cache::default();
    let mut seen = Seen::default();
    let app = serve_metrics(cache.clone()).await;

    assert_eq!(get(&app).await, "", "empty before the first good sample");
    run_once(&cfg, &http, &cache, &mut seen).await.unwrap();
    let body = get(&app).await;
    assert!(body.contains("stripe_mrr{currency=\"usd\"} 43\n"), "{body}");
    assert!(body.contains("stripe_subscriptions_active{price=\"price_basic\"} 2\n"));
    assert!(body.contains("stripe_subscriptions_created_today 6\n"));
    assert!(body.contains("# TYPE stripe_last_success_timestamp_seconds gauge"));
    for needle in ["cus_", "sub_", "@", "alice", "evt_", "txn_"] {
        assert!(!body.contains(needle), "{needle} in the metrics");
    }

    s.lock().unwrap().fail = Some((500, "api_error", "x"));
    assert!(run_once(&cfg, &http, &cache, &mut seen).await.is_err());
    assert_eq!(get(&app).await, body, "a failed pass keeps the last text, and its timestamp");
}

#[tokio::test]
async fn a_price_that_disappears_reads_zero_not_absent() {
    let s = stub();
    let cfg = config(&serve(s.clone()).await);
    let http = Stripe::http_client(&cfg).unwrap();
    let (cache, mut seen) = (Cache::default(), Seen::default());
    run_once(&cfg, &http, &cache, &mut seen).await.unwrap();
    s.lock().unwrap().lists.get_mut("/v1/subscriptions").unwrap().retain(|o| o["currency"] != "eur");
    run_once(&cfg, &http, &cache, &mut seen).await.unwrap();
    let body = cache.lock().unwrap().clone();
    assert!(body.contains("stripe_mrr{currency=\"eur\"} 0\n"), "{body}");
    assert!(body.contains("stripe_subscriptions_active{price=\"price_basic_eur\"} 0\n"), "{body}");
}

async fn serve_metrics(cache: Cache) -> String {
    let l = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let url = format!("http://{}/metrics", l.local_addr().unwrap());
    tokio::spawn(async move { axum::serve(l, router(cache)).await.unwrap() });
    url
}

async fn get(url: &str) -> String {
    reqwest::get(url).await.unwrap().text().await.unwrap()
}
