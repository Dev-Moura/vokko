use serde::de::DeserializeOwned;
use serde::Serialize;
use url::Url;

use crate::error::{api_url, parse_server_url, ClientError, Result};
use crate::model::ClientConfig;
use crate::model::{
    ApiErrorEnvelope, HostAuthResponse, InviteResponse, JoinRequestList, JoinResponse, RoomState,
    CLIENT_VERSION,
};
use crate::tls::build_http_client;

#[derive(Clone)]
pub struct ApiClient {
    http: reqwest::Client,
    base: Url,
}

impl ApiClient {
    pub fn new(config: &ClientConfig) -> Result<Self> {
        Ok(Self {
            http: build_http_client(config)?,
            base: parse_server_url(&config.server_url)?,
        })
    }

    pub async fn authenticate_host(
        &self,
        room_name: &str,
        host_password: &str,
        display_name: &str,
    ) -> Result<HostAuthResponse> {
        self.post(
            "auth/host",
            None,
            &serde_json::json!({
                "room_name": room_name,
                "host_password": host_password,
                "display_name": display_name,
                "client_version": CLIENT_VERSION,
            }),
        )
        .await
    }

    pub async fn join(
        &self,
        room_name: &str,
        room_password: &str,
        display_name: &str,
        invite_code: &str,
    ) -> Result<JoinResponse> {
        self.post(
            "room/join",
            None,
            &serde_json::json!({
                "room_name": room_name,
                "room_password": room_password,
                "display_name": display_name,
                "invite_code": invite_code,
                "client_version": CLIENT_VERSION,
            }),
        )
        .await
    }

    pub async fn list_requests(&self, token: &str) -> Result<JoinRequestList> {
        self.get("room/requests", Some(token)).await
    }

    pub async fn approve(&self, token: &str, request_id: &str) -> Result<serde_json::Value> {
        self.post(
            &format!("room/requests/{}/approve", url_path(request_id)),
            Some(token),
            &serde_json::json!({}),
        )
        .await
    }

    pub async fn deny(&self, token: &str, request_id: &str) -> Result<serde_json::Value> {
        self.post(
            &format!("room/requests/{}/deny", url_path(request_id)),
            Some(token),
            &serde_json::json!({}),
        )
        .await
    }

    pub async fn create_invite(
        &self,
        token: &str,
        max_uses: i32,
        expires_in_seconds: i32,
    ) -> Result<InviteResponse> {
        self.post(
            "room/invites",
            Some(token),
            &serde_json::json!({"max_uses": max_uses, "expires_in_seconds": expires_in_seconds}),
        )
        .await
    }

    pub async fn room_state(&self, token: &str) -> Result<RoomState> {
        self.get("room", Some(token)).await
    }

    async fn get<T: DeserializeOwned>(&self, path: &str, token: Option<&str>) -> Result<T> {
        let url = api_url(&self.base, path)?;
        let mut req = self.http.get(url);
        if let Some(token) = token {
            req = req.bearer_auth(token);
        }
        send(req).await
    }

    async fn post<T: DeserializeOwned, B: Serialize>(
        &self,
        path: &str,
        token: Option<&str>,
        body: &B,
    ) -> Result<T> {
        let url = api_url(&self.base, path)?;
        let mut req = self.http.post(url).json(body);
        if let Some(token) = token {
            req = req.bearer_auth(token);
        }
        send(req).await
    }
}

async fn send<T: DeserializeOwned>(req: reqwest::RequestBuilder) -> Result<T> {
    let resp = req.send().await?;
    let status = resp.status().as_u16();
    let body = resp.text().await?;
    if !(200..300).contains(&status) {
        let envelope: ApiErrorEnvelope = serde_json::from_str(&body)?;
        return Err(ClientError::Api {
            status,
            code: envelope.error.code,
            message: envelope.error.message,
        });
    }
    serde_json::from_str(&body).map_err(ClientError::Json)
}

fn url_path(value: &str) -> String {
    value
        .bytes()
        .map(|b| match b {
            b'A'..=b'Z' | b'a'..=b'z' | b'0'..=b'9' | b'-' | b'_' | b'.' | b'~' => {
                (b as char).to_string()
            }
            _ => format!("%{:02X}", b),
        })
        .collect()
}
