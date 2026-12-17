//! A paginating, rate-limit-aware reader for Stripe's list endpoints.

use std::time::Duration;

use anyhow::{Context, Result, anyhow, bail};
use serde_json::Value;

use crate::config::Config;

/// Safety stop for a runaway cursor: 10 000 pages of 100.
const MAX_PAGES: usize = 10_000;
const MAX_RETRY_AFTER: Duration = Duration::from_secs(60);

pub struct Stripe {
    http: reqwest::Client,
    base: String,
    key: String,
    pace: Duration,
    max_attempts: u32,
    backoff: Duration,
    pub requests: u32,
}

impl Stripe {
    pub fn http_client(cfg: &Config) -> Result<reqwest::Client> {
        reqwest::Client::builder()
            .user_agent(concat!("stripe-exporter/", env!("CARGO_PKG_VERSION")))
            .connect_timeout(Duration::from_secs(10))
            .timeout(cfg.request_timeout)
            .build()
            .context("build the HTTP client")
    }

    pub fn new(http: reqwest::Client, cfg: &Config, key: String) -> Self {
        Self {
            http,
            base: cfg.api_base.trim_end_matches('/').to_owned(),
            key,
            pace: cfg.pace,
            max_attempts: cfg.max_attempts,
            backoff: cfg.backoff,
            requests: 0,
        }
    }

    /// One GET, retried on 429, 5xx and transport errors with exponential backoff (Retry-After wins).
    pub async fn get(&mut self, path: &str, query: &[(&str, String)]) -> Result<Value> {
        let url = format!("{}{}", self.base, path);
        let mut attempt = 0;
        loop {
            attempt += 1;
            tokio::time::sleep(self.pace).await;
            self.requests += 1;
            let sent = self.http.get(&url).bearer_auth(&self.key).query(query).send().await;
            let (retry_after, failure) = match sent {
                Ok(resp) => {
                    let status = resp.status();
                    let retry_after = resp
                        .headers()
                        .get("retry-after")
                        .and_then(|v| v.to_str().ok())
                        .and_then(|v| v.parse::<u64>().ok())
                        .map(Duration::from_secs);
                    if status.is_success() {
                        return resp.json().await.context("decode the Stripe response");
                    }
                    // Type and code only: the message can echo ids from the request.
                    let body: Value = resp.json().await.unwrap_or(Value::Null);
                    let err = &body["error"];
                    let what = format!(
                        "stripe {path}: HTTP {} {} {}",
                        status.as_u16(),
                        err["type"].as_str().unwrap_or("-"),
                        err["code"].as_str().unwrap_or("-"),
                    );
                    if status.as_u16() != 429 && !status.is_server_error() {
                        bail!(what);
                    }
                    (retry_after, anyhow!(what))
                }
                // Without the URL: it carries the query.
                Err(e) => (None, anyhow!("stripe {path}: {}", e.without_url())),
            };
            if attempt >= self.max_attempts {
                return Err(failure.context(format!("gave up after {attempt} attempts")));
            }
            let wait =
                retry_after.map(|d| d.min(MAX_RETRY_AFTER)).unwrap_or_else(|| self.backoff * 2u32.pow(attempt - 1));
            tracing::warn!(error = %failure, attempt, wait_ms = wait.as_millis() as u64, "stripe request failed, retrying");
            tokio::time::sleep(wait).await;
        }
    }

    /// Every object of a list endpoint, following `starting_after` while `has_more`.
    pub async fn list(&mut self, path: &str, params: &[(&str, String)]) -> Result<Vec<Value>> {
        let mut out = Vec::new();
        let mut after: Option<String> = None;
        for _ in 0..MAX_PAGES {
            let mut q: Vec<(&str, String)> = params.to_vec();
            q.push(("limit", "100".into()));
            if let Some(a) = &after {
                q.push(("starting_after", a.clone()));
            }
            let page = self.get(path, &q).await?;
            let data = page["data"].as_array().with_context(|| format!("{path}: no data array"))?;
            out.extend(data.iter().cloned());
            if page["has_more"].as_bool() != Some(true) {
                return Ok(out);
            }
            let last = data
                .last()
                .and_then(|o| o["id"].as_str())
                .with_context(|| format!("{path}: has_more without a last id"))?;
            after = Some(last.to_owned());
        }
        bail!("{path}: more than {MAX_PAGES} pages")
    }
}
