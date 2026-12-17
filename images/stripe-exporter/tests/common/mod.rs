//! A fake Stripe: list endpoints over fixture JSON with real `limit`/`starting_after`/`has_more`
//! paging, plus switches for 429s and error bodies. Shared by the tests and `examples/fake_stripe`.
#![allow(dead_code)]

use std::{
    collections::HashMap,
    sync::{Arc, Mutex},
    time::Duration,
};

use axum::{
    Json, Router,
    extract::{Path, Query, State},
    http::{HeaderMap, StatusCode, header},
    response::{IntoResponse, Response},
    routing::get,
};
use serde_json::{Value, json};
use stripe_exporter::config::{Config, KeySource};

#[derive(Default)]
pub struct Stub {
    pub lists: HashMap<String, Vec<Value>>,
    pub coupon: Option<Value>,
    pub page_size: usize,
    /// 429s to answer (with `Retry-After: 0`) before the next good response.
    pub throttle: u32,
    /// Every request fails with this status and a Stripe error body.
    pub fail: Option<(u16, &'static str, &'static str)>,
    /// Path and query of every request.
    pub log: Vec<(String, HashMap<String, String>)>,
    pub keys: Vec<String>,
}

pub type Shared = Arc<Mutex<Stub>>;

pub fn fixture(name: &str) -> Value {
    let p = format!("{}/tests/fixtures/{name}.json", env!("CARGO_MANIFEST_DIR"));
    serde_json::from_str(&std::fs::read_to_string(p).unwrap()).unwrap()
}

pub fn stub() -> Shared {
    let arr = |n: &str| fixture(n).as_array().unwrap().clone();
    let lists = HashMap::from([
        ("/v1/subscriptions".to_owned(), arr("subscriptions")),
        ("/v1/events".to_owned(), arr("events")),
        ("/v1/balance_transactions".to_owned(), arr("balance_transactions")),
    ]);
    Arc::new(Mutex::new(Stub { lists, coupon: Some(fixture("coupon_amt")), page_size: 2, ..Default::default() }))
}

async fn list(
    State(s): State<Shared>,
    Path(rest): Path<String>,
    Query(q): Query<HashMap<String, String>>,
    headers: HeaderMap,
) -> Response {
    let path = format!("/v1/{rest}");
    let mut s = s.lock().unwrap();
    s.log.push((path.clone(), q.clone()));
    if let Some(a) = headers.get(header::AUTHORIZATION).and_then(|v| v.to_str().ok()) {
        s.keys.push(a.to_owned());
    }
    if s.throttle > 0 {
        s.throttle -= 1;
        return (StatusCode::TOO_MANY_REQUESTS, [("retry-after", "0")], Json(json!({"error": {"type": "rate_limit"}})))
            .into_response();
    }
    if let Some((status, kind, code)) = s.fail {
        let body = json!({"error": {"type": kind, "code": code, "message": "leaky message for cus_secret"}});
        return (StatusCode::from_u16(status).unwrap(), Json(body)).into_response();
    }
    if let Some(id) = path.strip_prefix("/v1/coupons/") {
        return match &s.coupon {
            Some(c) if c["id"] == id => Json(c.clone()).into_response(),
            _ => (
                StatusCode::NOT_FOUND,
                Json(json!({"error": {"type": "invalid_request_error", "code": "resource_missing"}})),
            )
                .into_response(),
        };
    }
    let Some(all) = s.lists.get(&path) else { return StatusCode::NOT_FOUND.into_response() };
    let want = q.get("status").filter(|v| v.as_str() != "all");
    let rows: Vec<&Value> = all.iter().filter(|o| want.is_none_or(|w| o["status"] == w.as_str())).collect();
    let start = q
        .get("starting_after")
        .map_or(0, |id| rows.iter().position(|o| o["id"] == id.as_str()).map_or(rows.len(), |i| i + 1));
    let limit: usize = q.get("limit").and_then(|l| l.parse().ok()).unwrap_or(10).min(s.page_size.max(1));
    let page: Vec<&Value> = rows.iter().skip(start).take(limit).copied().collect();
    Json(json!({"object": "list", "data": page, "has_more": start + page.len() < rows.len()})).into_response()
}

pub fn router(s: Shared) -> Router {
    Router::new().route("/v1/{*rest}", get(list)).with_state(s)
}

/// Serves on a free port; returns its base URL.
pub async fn serve(s: Shared) -> String {
    let app = router(s);
    let l = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let url = format!("http://{}", l.local_addr().unwrap());
    tokio::spawn(async move { axum::serve(l, app).await.unwrap() });
    url
}

pub fn config(api_base: &str) -> Config {
    Config {
        key: KeySource::Inline("rk_test_fake".into()),
        api_base: api_base.into(),
        listen: "127.0.0.1:0".parse().unwrap(),
        interval: Duration::from_secs(600),
        push_url: None,
        pace: Duration::ZERO,
        request_timeout: Duration::from_secs(5),
        max_attempts: 3,
        backoff: Duration::from_millis(1),
    }
}
