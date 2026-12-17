//! stripe-exporter: samples Stripe on an interval and serves the result as Prometheus text.
//! Scrapes and pushes read the cache; only the sampler talks to Stripe.

pub mod client;
pub mod config;
pub mod metrics;
pub mod sample;
pub mod server;
