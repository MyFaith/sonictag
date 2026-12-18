use std::net::SocketAddr;

use sonictag_server::create_app;

#[tokio::main]
async fn main() -> anyhow::Result<()> {
    let port: u16 = std::env::var("PORT")
        .ok()
        .and_then(|p| p.parse().ok())
        .unwrap_or(3840);
    let host = std::env::var("HOST").unwrap_or_else(|_| "0.0.0.0".to_string());

    let (app, state) = create_app(None, false)?;
    state.automation.start();

    let addr: SocketAddr = format!("{}:{}", host, port).parse()?;
    let listener = tokio::net::TcpListener::bind(addr).await?;
    println!("SonicTag server listening at http://127.0.0.1:{}", port);

    let automation = state.automation.clone();
    axum::serve(listener, app)
        .with_graceful_shutdown(async move {
            let _ = tokio::signal::ctrl_c().await;
            automation.stop();
        })
        .await?;

    Ok(())
}
