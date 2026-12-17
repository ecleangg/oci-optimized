# stripe-exporter

Our own small Rust service (source in this directory; there is no upstream). It samples Stripe every few minutes and keeps the result as Prometheus text. Live Grafana panels read Stripe directly; this is the history, so it ends up in `victoriametrics-business` (5 years).

## How it runs

- Reads Stripe only in its own loop (`INTERVAL_SECS`, default 600, minimum 60). `/metrics` serves the cache, so scrapes never reach Stripe. The cache is empty until the first complete sample; a failed pass keeps the last text and logs an error.
- Pushes the text after every good sample to `PUSH_URL` when set (`POST`, Prometheus text: victoriametrics-business `/api/v1/import/prometheus`). vmagent writes only to the short-retention store, so the history goes there directly.
- Limits: one request at a time, 50 ms apart (about 20 reads/s against Stripe's 100/s live limit), 30 s timeout, up to 5 attempts on 429, 5xx and transport errors with exponential backoff (`Retry-After` honoured, capped at 60 s). Lists page with `limit=100` and `starting_after`.
- SIGTERM and SIGINT stop the loop and drain the HTTP server. Logs are JSON on stdout (`RUST_LOG`, default `info`). Nothing personal is logged or labelled: a Stripe error is logged as status, type and code only.
- Static musl binary on `scratch`, uid 65532, frame pointers kept for the eBPF profiler, current-thread runtime.

| Variable | Default | |
| --- | --- | --- |
| `STRIPE_API_KEY_FILE` | | Path of the restricted key, read again at each sample. `STRIPE_API_KEY` works too (smoke test). |
| `INTERVAL_SECS` | `600` | |
| `LISTEN` | `0.0.0.0:9190` | `/metrics`, `/healthz` |
| `PUSH_URL` | unset | |
| `STRIPE_API_BASE` | `https://api.stripe.com` | Tests and the smoke test. |

## Metrics

All gauges. Amounts are in major units of the `currency` label (no FX). "Today" is since 00:00 UTC: it resets at midnight, so a dashboard reads the day's value with `max_over_time(...[1d])` at the day's end.

| Metric | Labels | |
| --- | --- | --- |
| `stripe_mrr` | `currency` | Monthly recurring revenue of `active` subscriptions. |
| `stripe_subscriptions_active` | `price` | Active subscriptions with an item at that price (one per item). |
| `stripe_subscriptions_created_today` | | Created today, trialing included, incomplete checkouts not. |
| `stripe_subscriptions_canceled_today` | | `customer.subscription.deleted` events today. |
| `stripe_gross_volume_today` | `currency` | Balance transactions of reporting category `charge`. |
| `stripe_refunds_today` | `currency` | `refund`. |
| `stripe_disputes_today` | `currency` | `dispute` (reversals not netted). |
| `stripe_fees_today` | `currency` | The `fee` of every balance transaction, plus Stripe fee transactions (`fee`). |
| `stripe_last_success_timestamp_seconds` | | Freshness, for a staleness alert. |

A currency or price seen once stays in the output as 0, so a drop shows.

**MRR definition.** Only `status = active` (trialing, past_due, paused, unpaid, incomplete are out). Per item: `unit_amount` x `quantity`; the subscription's discounts come off the invoice (`percent_off`, or `amount_off` when its currency is the subscription's; ended discounts skipped; a coupon given as an id is read once from `/v1/coupons/{id}`); the invoice is then normalised to a month (`year` / 12, `month` / `interval_count`, `week` x 52/12, `day` x 365/12). Items without a flat `unit_amount` (tiered, metered) are left out and logged as a count. Tax is not included. This matches billing in api-rs, which counts the net price charged and leaves trials out of the gauge, but reads Stripe's current state rather than the last paid invoice.

## Stripe key

A restricted key with read-only access to: Subscriptions, Events, Balance transaction sources (balance transactions), Coupons. Nothing else; no write permission.

## Tests

`cargo test` runs the unit tests and the integration tests against `tests/common` (a fake Stripe over the fixtures in `tests/fixtures`, with real `starting_after` paging, 429s and error bodies). The Dockerfile runs them in the build. `cargo run --example fake_stripe` serves the same stub on `:12111` to run the exporter against.
