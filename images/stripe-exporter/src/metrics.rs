//! The metrics, and their Prometheus text. Amounts are in major units of the label's currency.
//! No customer data is in any label: currency codes and Stripe price ids only.

use std::{collections::BTreeMap, collections::BTreeSet, fmt::Write};

#[derive(Clone, Debug, Default)]
pub struct Snapshot {
    pub mrr: BTreeMap<String, f64>,
    pub active_by_price: BTreeMap<String, u64>,
    pub created_today: u64,
    pub canceled_today: u64,
    pub gross: BTreeMap<String, f64>,
    pub refunds: BTreeMap<String, f64>,
    pub fees: BTreeMap<String, f64>,
    pub disputes: BTreeMap<String, f64>,
    pub requests: u32,
}

/// Label values seen since start. A currency or price that drops out of a sample is reported as 0
/// from then on, not as a vanished series, so a dashboard sees the fall.
#[derive(Debug, Default)]
pub struct Seen {
    currencies: BTreeSet<String>,
    prices: BTreeSet<String>,
}

impl Snapshot {
    pub fn zero_fill(&mut self, seen: &mut Seen) {
        for m in [&self.mrr, &self.gross, &self.refunds, &self.fees, &self.disputes] {
            seen.currencies.extend(m.keys().cloned());
        }
        seen.prices.extend(self.active_by_price.keys().cloned());
        for m in [&mut self.mrr, &mut self.gross, &mut self.refunds, &mut self.fees, &mut self.disputes] {
            for c in &seen.currencies {
                m.entry(c.clone()).or_insert(0.0);
            }
        }
        for p in &seen.prices {
            self.active_by_price.entry(p.clone()).or_insert(0);
        }
    }

    /// `last_success` is Unix seconds: the one freshness gauge a staleness alert reads.
    pub fn render(&self, last_success: i64) -> String {
        let mut o = String::new();
        family(
            &mut o,
            "stripe_mrr",
            "Monthly recurring revenue of active subscriptions, per currency, major units (trialing excluded, discounts applied, no FX).",
            self.mrr.iter().map(|(c, v)| (("currency", c.as_str()), *v)),
        );
        family(
            &mut o,
            "stripe_subscriptions_active",
            "Active subscriptions with an item at this price.",
            self.active_by_price.iter().map(|(p, v)| (("price", p.as_str()), *v as f64)),
        );
        scalar(
            &mut o,
            "stripe_subscriptions_created_today",
            "Subscriptions created since 00:00 UTC (incomplete checkouts excluded).",
            self.created_today as f64,
        );
        scalar(
            &mut o,
            "stripe_subscriptions_canceled_today",
            "Subscriptions ended since 00:00 UTC.",
            self.canceled_today as f64,
        );
        family(
            &mut o,
            "stripe_gross_volume_today",
            "Gross charges since 00:00 UTC, per currency, major units.",
            self.gross.iter().map(|(c, v)| (("currency", c.as_str()), *v)),
        );
        family(
            &mut o,
            "stripe_refunds_today",
            "Refunds since 00:00 UTC, per currency, major units.",
            self.refunds.iter().map(|(c, v)| (("currency", c.as_str()), *v)),
        );
        family(
            &mut o,
            "stripe_fees_today",
            "Stripe fees since 00:00 UTC, per currency, major units.",
            self.fees.iter().map(|(c, v)| (("currency", c.as_str()), *v)),
        );
        family(
            &mut o,
            "stripe_disputes_today",
            "Disputed amounts since 00:00 UTC, per currency, major units.",
            self.disputes.iter().map(|(c, v)| (("currency", c.as_str()), *v)),
        );
        scalar(
            &mut o,
            "stripe_last_success_timestamp_seconds",
            "Unix time of the last complete sample of Stripe.",
            last_success as f64,
        );
        o
    }
}

fn header(o: &mut String, name: &str, help: &str) {
    let _ = writeln!(o, "# HELP {name} {help}\n# TYPE {name} gauge");
}

fn scalar(o: &mut String, name: &str, help: &str, v: f64) {
    header(o, name, help);
    let _ = writeln!(o, "{name} {v}");
}

fn family<'a>(o: &mut String, name: &str, help: &str, rows: impl Iterator<Item = ((&'a str, &'a str), f64)>) {
    header(o, name, help);
    for ((k, label), v) in rows {
        let label = label.replace('\\', "\\\\").replace('"', "\\\"").replace('\n', "\\n");
        let _ = writeln!(o, "{name}{{{k}=\"{label}\"}} {v}");
    }
}
