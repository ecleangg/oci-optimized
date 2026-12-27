use std::{env, net::SocketAddr, path::PathBuf, time::Duration};

use anyhow::{Context, Result, bail};

/// Where the restricted key comes from. The file is read again at every sample, so a rotated secret
/// needs no restart.
#[derive(Clone, Debug)]
pub enum KeySource {
    File(PathBuf),
    Inline(String),
}

impl KeySource {
    pub fn read(&self) -> Result<String> {
        let raw = match self {
            Self::File(p) => std::fs::read_to_string(p).with_context(|| format!("read key file {}", p.display()))?,
            Self::Inline(k) => k.clone(),
        };
        let key = raw.trim().to_owned();
        if key.is_empty() {
            bail!("the Stripe key is empty");
        }
        Ok(key)
    }
}

#[derive(Clone, Debug)]
pub struct Config {
    pub key: KeySource,
    pub api_base: String,
    pub listen: SocketAddr,
    pub interval: Duration,
    /// POST target for the text after each good sample (for example VictoriaMetrics' `/api/v1/import/prometheus`).
    pub push_url: Option<String>,
    /// Gap before every Stripe request; 50 ms is about 20 reads/s against the 100/s live limit.
    pub pace: Duration,
    pub request_timeout: Duration,
    pub max_attempts: u32,
    pub backoff: Duration,
}

impl Config {
    pub fn from_env() -> Result<Self> {
        let key = match (env::var("STRIPE_API_KEY_FILE"), env::var("STRIPE_API_KEY")) {
            (Ok(f), _) if !f.is_empty() => KeySource::File(f.into()),
            (_, Ok(k)) if !k.is_empty() => KeySource::Inline(k),
            _ => bail!("set STRIPE_API_KEY_FILE (or STRIPE_API_KEY)"),
        };
        let interval = match env::var("INTERVAL_SECS") {
            Ok(v) => Duration::from_secs(v.parse().context("INTERVAL_SECS")?),
            Err(_) => Duration::from_secs(600),
        };
        if interval < Duration::from_secs(60) {
            bail!("INTERVAL_SECS must be at least 60");
        }
        Ok(Self {
            key,
            api_base: env::var("STRIPE_API_BASE").unwrap_or_else(|_| "https://api.stripe.com".into()),
            listen: env::var("LISTEN").unwrap_or_else(|_| "0.0.0.0:9190".into()).parse().context("LISTEN")?,
            interval,
            push_url: env::var("PUSH_URL").ok().filter(|u| !u.is_empty()),
            pace: Duration::from_millis(50),
            request_timeout: Duration::from_secs(30),
            max_attempts: 5,
            backoff: Duration::from_secs(1),
        })
    }
}
