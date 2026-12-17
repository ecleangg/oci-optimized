//! One sample of Stripe: what the business metrics are computed from.
//!
//! MRR counts `active` subscriptions only (trialing, past_due, paused and unpaid are out). Each item is
//! price x quantity; a subscription-level coupon comes off the invoice (percent, or amount_off in the
//! subscription's currency, ended discounts skipped); the invoice is then normalised to a month. Tax is
//! not in a price and not counted. Currencies stay apart: no FX.

use std::collections::HashMap;

use anyhow::Result;
use serde_json::Value;

use crate::{client::Stripe, metrics::Snapshot};

const DAY: i64 = 86_400;

#[derive(Clone, Debug, Default)]
pub struct Coupon {
    pub percent_off: Option<f64>,
    pub amount_off: Option<i64>,
    pub currency: Option<String>,
}

/// Minor units per major unit for a currency, as Stripe defines them.
pub fn minor_per_major(currency: &str) -> f64 {
    match currency {
        "bif" | "clp" | "djf" | "gnf" | "jpy" | "kmf" | "krw" | "mga" | "pyg" | "rwf" | "vnd" | "vuv" | "xaf"
        | "xof" | "xpf" => 1.0,
        "bhd" | "jod" | "kwd" | "omr" | "tnd" => 1000.0,
        _ => 100.0,
    }
}

/// How many billing periods of this interval make one month.
fn per_month(interval: &str, count: f64) -> Option<f64> {
    let count = count.max(1.0);
    Some(match interval {
        "month" => 1.0 / count,
        "year" => 1.0 / (12.0 * count),
        "week" => 52.0 / 12.0 / count,
        "day" => 365.0 / 12.0 / count,
        _ => return None,
    })
}

fn unit_amount(price: &Value) -> Option<f64> {
    price["unit_amount"].as_f64().or_else(|| price["unit_amount_decimal"].as_str().and_then(|s| s.parse().ok()))
}

/// What a subscription is worth per month in minor units of `currency`, or None when it is not
/// counted. `unpriced` counts the items skipped for lack of a flat unit amount (tiered, metered).
pub fn monthly_minor(sub: &Value, coupons: &[Coupon], unpriced: &mut u32) -> Option<(String, f64)> {
    if sub["status"].as_str() != Some("active") {
        return None;
    }
    let items = sub["items"]["data"].as_array()?;
    let mut invoice = 0.0;
    let mut currency = sub["currency"].as_str().map(str::to_owned);
    let mut factor = None;
    for item in items {
        let price = &item["price"];
        let rec = &price["recurring"];
        let (Some(unit), Some(f)) = (
            unit_amount(price).filter(|_| rec["usage_type"].as_str() != Some("metered")),
            per_month(rec["interval"].as_str().unwrap_or(""), rec["interval_count"].as_f64().unwrap_or(1.0)),
        ) else {
            *unpriced += 1;
            continue;
        };
        invoice += unit * item["quantity"].as_f64().unwrap_or(1.0);
        factor.get_or_insert(f);
        if currency.is_none() {
            currency = price["currency"].as_str().map(str::to_owned);
        }
    }
    let (currency, factor) = (currency?, factor?);
    for c in coupons {
        if let Some(p) = c.percent_off {
            invoice *= 1.0 - p / 100.0;
        } else if let Some(a) = c.amount_off.filter(|_| c.currency.as_deref() == Some(currency.as_str())) {
            invoice -= a as f64;
        }
    }
    Some((currency, invoice.max(0.0) * factor))
}

fn parse_coupon(c: &Value) -> Coupon {
    Coupon {
        percent_off: c["percent_off"].as_f64(),
        amount_off: c["amount_off"].as_i64(),
        currency: c["currency"].as_str().map(str::to_owned),
    }
}

/// The coupons that apply to a subscription now: from `discounts` (expanded) or the older `discount`.
/// A coupon given as an id is read once and cached.
async fn coupons_of(
    stripe: &mut Stripe,
    cache: &mut HashMap<String, Coupon>,
    sub: &Value,
    now: i64,
) -> Result<Vec<Coupon>> {
    let mut discounts: Vec<&Value> = sub["discounts"].as_array().map(|a| a.iter().collect()).unwrap_or_default();
    if discounts.is_empty() && sub["discount"].is_object() {
        discounts.push(&sub["discount"]);
    }
    let mut out = Vec::new();
    for d in discounts {
        // An unexpanded discount id carries nothing to read.
        if !d.is_object() || d["end"].as_i64().is_some_and(|e| e <= now) {
            continue;
        }
        let c = if d["coupon"].is_object() { &d["coupon"] } else { &d["source"]["coupon"] };
        if c.is_object() {
            out.push(parse_coupon(c));
        } else if let Some(id) = c.as_str() {
            if !cache.contains_key(id) {
                let fetched = parse_coupon(&stripe.get(&format!("/v1/coupons/{id}"), &[]).await?);
                cache.insert(id.to_owned(), fetched);
            }
            out.push(cache[id].clone());
        }
    }
    Ok(out)
}

pub async fn sample(stripe: &mut Stripe, now: i64) -> Result<Snapshot> {
    let midnight = now - now.rem_euclid(DAY);
    let mut snap = Snapshot::default();

    // Active subscriptions: MRR, and the count by price (one per item).
    let subs =
        stripe.list("/v1/subscriptions", &[("status", "active".into()), ("expand[]", "data.discounts".into())]).await?;
    let mut cache = HashMap::new();
    let mut unpriced = 0;
    for sub in &subs {
        let coupons = coupons_of(stripe, &mut cache, sub, now).await?;
        if let Some((currency, minor)) = monthly_minor(sub, &coupons, &mut unpriced) {
            *snap.mrr.entry(currency.clone()).or_default() += minor / minor_per_major(&currency);
        }
        for item in sub["items"]["data"].as_array().into_iter().flatten() {
            if let Some(id) = item["price"]["id"].as_str() {
                *snap.active_by_price.entry(id.to_owned()).or_default() += 1;
            }
        }
    }
    if unpriced > 0 {
        tracing::warn!(items = unpriced, "subscription items without a flat unit amount are not in MRR");
    }

    // New today: created since 00:00 UTC, whatever became of them, bar checkouts that never completed.
    let created =
        stripe.list("/v1/subscriptions", &[("status", "all".into()), ("created[gte]", midnight.to_string())]).await?;
    snap.created_today =
        created.iter().filter(|s| !matches!(s["status"].as_str(), Some("incomplete" | "incomplete_expired"))).count()
            as u64;

    // Churned today: a subscription that ended (cancelled at once, or its period ran out).
    snap.canceled_today = stripe
        .list("/v1/events", &[("type", "customer.subscription.deleted".into()), ("created[gte]", midnight.to_string())])
        .await?
        .len() as u64;

    // Money today, in the balance's own currency per transaction.
    for t in stripe.list("/v1/balance_transactions", &[("created[gte]", midnight.to_string())]).await? {
        let Some(currency) = t["currency"].as_str() else { continue };
        let to_major = |minor: f64| minor / minor_per_major(currency);
        let amount = t["amount"].as_f64().unwrap_or(0.0);
        let bucket = match t["reporting_category"].as_str().or(t["type"].as_str()) {
            Some("charge" | "payment") => Some(&mut snap.gross),
            Some("refund" | "payment_refund") => Some(&mut snap.refunds),
            Some("dispute") => Some(&mut snap.disputes),
            _ => None,
        };
        if let Some(b) = bucket {
            *b.entry(currency.to_owned()).or_default() += to_major(amount.abs());
        }
        // Stripe's own fees: on the transaction, or a transaction of their own (billing, Radar).
        let fee = t["fee"].as_f64().unwrap_or(0.0)
            + if t["reporting_category"].as_str() == Some("fee") { amount.abs() } else { 0.0 };
        if fee != 0.0 {
            *snap.fees.entry(currency.to_owned()).or_default() += to_major(fee);
        }
    }
    snap.requests = stripe.requests;
    Ok(snap)
}

#[cfg(test)]
mod tests {
    use serde_json::json;

    use super::*;

    fn sub(status: &str, interval: &str, count: u32, unit: u64, qty: u64) -> Value {
        json!({"status": status, "currency": "usd", "items": {"data": [
            {"quantity": qty, "price": {"id": "price_a", "unit_amount": unit, "currency": "usd",
                "recurring": {"interval": interval, "interval_count": count, "usage_type": "licensed"}}}]}})
    }

    fn mrr(s: &Value, c: &[Coupon]) -> Option<f64> {
        monthly_minor(s, c, &mut 0).map(|(_, m)| m)
    }

    #[test]
    fn normalises_intervals_to_a_month() {
        assert_eq!(mrr(&sub("active", "month", 1, 1000, 1), &[]), Some(1000.0));
        assert_eq!(mrr(&sub("active", "year", 1, 12000, 1), &[]), Some(1000.0));
        assert_eq!(mrr(&sub("active", "month", 3, 3000, 1), &[]), Some(1000.0));
        let weekly = mrr(&sub("active", "week", 1, 1200, 1), &[]).unwrap();
        assert!((weekly - 5200.0).abs() < 1e-9);
    }

    #[test]
    fn quantity_multiplies_and_trialing_is_out() {
        assert_eq!(mrr(&sub("active", "month", 1, 500, 4), &[]), Some(2000.0));
        assert_eq!(mrr(&sub("trialing", "month", 1, 500, 1), &[]), None);
        assert_eq!(mrr(&sub("past_due", "month", 1, 500, 1), &[]), None);
    }

    #[test]
    fn coupons_come_off_the_invoice() {
        let pct = Coupon { percent_off: Some(25.0), ..Default::default() };
        assert_eq!(mrr(&sub("active", "month", 1, 1000, 1), std::slice::from_ref(&pct)), Some(750.0));
        // A yearly amount_off comes off the yearly invoice, then the month is taken.
        let off = Coupon { amount_off: Some(2400), currency: Some("usd".into()), ..Default::default() };
        assert_eq!(mrr(&sub("active", "year", 1, 14400, 1), std::slice::from_ref(&off)), Some(1000.0));
        // In another currency it is ignored; it never goes below zero.
        let eur = Coupon { amount_off: Some(500), currency: Some("eur".into()), ..Default::default() };
        assert_eq!(mrr(&sub("active", "month", 1, 1000, 1), &[eur]), Some(1000.0));
        let all = Coupon { amount_off: Some(9999), currency: Some("usd".into()), ..Default::default() };
        assert_eq!(mrr(&sub("active", "month", 1, 1000, 1), &[all]), Some(0.0));
    }

    #[test]
    fn metered_and_tiered_items_are_counted_apart() {
        let mut s = sub("active", "month", 1, 1000, 1);
        s["items"]["data"][0]["price"]["unit_amount"] = Value::Null;
        let mut unpriced = 0;
        assert_eq!(monthly_minor(&s, &[], &mut unpriced), None);
        assert_eq!(unpriced, 1);
    }

    #[test]
    fn zero_decimal_and_three_decimal_currencies() {
        assert_eq!(minor_per_major("jpy"), 1.0);
        assert_eq!(minor_per_major("usd"), 100.0);
        assert_eq!(minor_per_major("kwd"), 1000.0);
    }
}
