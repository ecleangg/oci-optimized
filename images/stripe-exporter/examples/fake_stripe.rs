//! `cargo run --example fake_stripe [addr]`: the test stub on a fixed address, to run the exporter against.
#[path = "../tests/common/mod.rs"]
mod common;

#[tokio::main]
async fn main() {
    let addr = std::env::args().nth(1).unwrap_or_else(|| "0.0.0.0:12111".into());
    let app = common::router(common::stub());
    let l = tokio::net::TcpListener::bind(&addr).await.unwrap();
    println!("fake stripe on {addr}");
    axum::serve(l, app).await.unwrap();
}
