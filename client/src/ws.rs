use futures_util::{SinkExt, StreamExt};
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::{connect_async_tls_with_config, Connector};

use crate::error::{ws_url, Result};
use crate::model::{ClientConfig, EventEnvelope};
use crate::tls::build_ws_connector;

pub struct WsClient {
    inner: tokio_tungstenite::WebSocketStream<
        tokio_tungstenite::MaybeTlsStream<tokio::net::TcpStream>,
    >,
}

impl WsClient {
    pub async fn connect(config: &ClientConfig, token: &str) -> Result<Self> {
        let base = crate::error::parse_server_url(&config.server_url)?;
        let url = ws_url(&base, token)?;
        let connector: Connector = if url.scheme() == "ws" {
            Connector::Plain
        } else {
            build_ws_connector(config)?
        };
        let (inner, _) =
            connect_async_tls_with_config(url.as_str(), None, false, Some(connector)).await?;
        Ok(Self { inner })
    }

    pub async fn next_event(&mut self) -> Result<Option<EventEnvelope>> {
        loop {
            match self.inner.next().await {
                Some(Ok(Message::Text(text))) => {
                    let event = serde_json::from_str(&text)?;
                    return Ok(Some(event));
                }
                Some(Ok(Message::Close(_))) | None => return Ok(None),
                Some(Ok(_)) => continue,
                Some(Err(err)) => return Err(err.into()),
            }
        }
    }

    pub async fn send_text(&mut self, text: &str) -> Result<()> {
        self.inner.send(Message::Text(text.into())).await?;
        Ok(())
    }

    pub async fn close(mut self) -> Result<()> {
        self.inner.close(None).await?;
        Ok(())
    }
}
