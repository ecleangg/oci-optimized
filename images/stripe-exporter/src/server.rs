//! The sampler loop and the HTTP surface (`/metrics` from the cache, `/healthz`).

use std::{
    sync::{Arc, Mutex},
    time::{Duration, Instant, SystemTime, UNIX_EPOCH},
};

use anyhow::{Context, Result};
use axum::{Router, extract::State, http::header, routing::get};
use tokio::sync::watch;

use crate::{
    client::Stripe,
    config::Config,
    metrics::{Seen, Snapshot},
    sample::sample,
};

/// The latest good text; empty until the first sample succeeds.
pub type Cache = Arc<Mutex<String>>;

pub fn unix_now() -> i64 {
    SystemTime::now().duration_since(UNIX_EPOCH).map_or(0, |d| d.as_secs() as i64)
}

pub fn router(cache: Cache) -> Router {
    Router::new()
        .route(
            "/metrics",
            get(|State(c): State<Cache>| async move {
                ([(header::CONTENT_TYPE, "text/plain; version=0.0.4; charset=utf-8")], c.lock().unwrap().clone())
            }),
        )
        // Alive means the process answers; staleness is the freshness gauge's job.
        .route("/healthz", get(|| async { "ok" }))
        .with_state(cache)
}

/// One pass: sample, then cache and push. A failed pass keeps the previous text and logs; the
/// freshness gauge then stops advancing.
pub async fn run_once(cfg: &Config, http: &reqwest::Client, cache: &Cache, seen: &mut Seen) -> Result<Snapshot> {
    let started = Instant::now();
    let mut stripe = Stripe::new(http.clone(), cfg, cfg.key.read()?);
    let now = unix_now();
    let mut snap = sample(&mut stripe, now).await?;
    snap.zero_fill(seen);
    let text = snap.render(now);
    *cache.lock().unwrap() = text.clone();
    tracing::info!(
        elapsed_ms = started.elapsed().as_millis() as u64,
        requests = snap.requests,
        prices = snap.active_by_price.len(),
        currencies = snap.mrr.len(),
        "sampled stripe"
    );
    if let Some(url) = &cfg.push_url {
        // The text is already cached; a push that fails is retried by the next pass.
        if let Err(e) = push(http, url, text).await {
            tracing::error!(error = %e, "push failed");
        }
    }
    Ok(snap)
}

async fn push(http: &reqwest::Client, url: &str, text: String) -> Result<()> {
    http.post(url)
        .body(text)
        .send()
        .await
        .map_err(|e| e.without_url())
        .context("send")?
        .error_for_status()
        .map_err(|e| e.without_url())
        .context("status")?;
    Ok(())
}

/// Samples now and then every interval until shutdown.
pub async fn sampler(cfg: Config, http: reqwest::Client, cache: Cache, mut stop: watch::Receiver<bool>) {
    let mut seen = Seen::default();
    let mut tick = tokio::time::interval(cfg.interval);
    tick.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
    loop {
        tokio::select! {
            _ = stop.changed() => return,
            _ = tick.tick() => {}
        }
        tokio::select! {
            _ = stop.changed() => return,
            r = run_once(&cfg, &http, &cache, &mut seen) => {
                if let Err(e) = r {
                    tracing::error!(error = format!("{e:#}"), "sample failed, keeping the last one");
                }
            }
        }
    }
}

pub async fn serve(cfg: Config) -> Result<()> {
    let http = Stripe::http_client(&cfg)?;
    let cache: Cache = Cache::default();
    let (stop_tx, stop_rx) = watch::channel(false);
    let sampler = tokio::spawn(sampler(cfg.clone(), http, cache.clone(), stop_rx));
    let listener = tokio::net::TcpListener::bind(cfg.listen).await.context("bind")?;
    tracing::info!(listen = %cfg.listen, interval_s = cfg.interval.as_secs(), push = cfg.push_url.is_some(), "started");
    axum::serve(listener, router(cache))
        .with_graceful_shutdown(async move {
            shutdown_signal().await;
            let _ = stop_tx.send(true);
        })
        .await
        .context("serve")?;
    let _ = tokio::time::timeout(Duration::from_secs(5), sampler).await;
    tracing::info!("stopped");
    Ok(())
}

async fn shutdown_signal() {
    use tokio::signal::unix::{SignalKind, signal};
    let mut term = signal(SignalKind::terminate()).expect("SIGTERM handler");
    let mut int = signal(SignalKind::interrupt()).expect("SIGINT handler");
    tokio::select! { _ = term.recv() => {}, _ = int.recv() => {} }
    tracing::info!("shutting down");
}
