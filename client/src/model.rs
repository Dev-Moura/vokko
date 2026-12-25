use std::path::PathBuf;

use serde::{Deserialize, Serialize};

pub const CLIENT_VERSION: &str = "0.1.0";

#[derive(Clone, Debug)]
pub struct ClientConfig {
    pub server_url: String,
    pub ca_cert_file: Option<PathBuf>,
    pub danger_accept_invalid_certs: bool,
    pub timeout_seconds: u64,
}

impl ClientConfig {
    pub fn new(server_url: impl Into<String>) -> Self {
        let ca_cert_file = std::env::var_os("VOKKO_CA_CERT_FILE")
            .map(PathBuf::from)
            .filter(|path| !path.as_os_str().is_empty());
        let danger_accept_invalid_certs = std::env::var("VOKKO_DANGER_ACCEPT_INVALID_CERTS")
            .map(|value| matches!(value.to_ascii_lowercase().as_str(), "1" | "true" | "yes"))
            .unwrap_or(false);
        Self {
            server_url: server_url.into(),
            ca_cert_file,
            danger_accept_invalid_certs,
            timeout_seconds: 10,
        }
    }
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct RoomInfo {
    pub name: String,
    pub max_participants: i32,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct VoiceInfo {
    pub udp_port: i32,
    pub token: String,
    pub token_expires_at: String,
    pub codec: String,
    pub sample_rate_hz: i32,
    pub channels: i32,
    pub frame_ms: i32,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct HostAuthResponse {
    pub session_token: String,
    pub session_id: String,
    pub role: String,
    pub expires_at: String,
    pub room: RoomInfo,
    pub voice: Option<VoiceInfo>,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct JoinResponse {
    pub join_request_id: String,
    pub session_token: String,
    pub session_id: String,
    pub role: String,
    pub status: String,
    pub expires_at: String,
    pub voice: Option<VoiceInfo>,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct PendingJoinRequest {
    pub join_request_id: String,
    pub display_name: String,
    pub requested_at: String,
    pub status: String,
    pub invite_used: bool,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct JoinRequestList {
    pub requests: Vec<PendingJoinRequest>,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct InviteResponse {
    pub invite: Invite,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct Invite {
    pub invite_id: String,
    pub invite_code: String,
    pub expires_at: String,
    pub max_uses: i32,
    pub uses: i32,
    pub note: Option<String>,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct RoomState {
    pub room: RoomStateInfo,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct RoomStateInfo {
    pub name: String,
    pub max_participants: i32,
    pub participant_count: Option<i32>,
    pub participants: Vec<Participant>,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct Participant {
    pub session_id: String,
    pub display_name: String,
    pub role: String,
    pub muted: bool,
    pub joined_at: String,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct EventEnvelope {
    pub v: i32,
    #[serde(rename = "type")]
    pub event_type: String,
    pub event_id: String,
    pub ts: String,
    pub payload: serde_json::Value,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct JoinApprovedPayload {
    pub join_request_id: String,
    pub status: String,
    pub voice: Option<VoiceInfo>,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct ApiErrorBody {
    pub code: String,
    pub message: String,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct ApiErrorEnvelope {
    pub error: ApiErrorBody,
}

#[cfg(test)]
mod tests {
    use super::ClientConfig;

    #[test]
    fn client_config_reads_ca_env() {
        std::env::set_var("VOKKO_CA_CERT_FILE", "/tmp/vokko-test-ca.pem");
        std::env::set_var("VOKKO_DANGER_ACCEPT_INVALID_CERTS", "1");
        let config = ClientConfig::new("localhost:8443");
        std::env::remove_var("VOKKO_CA_CERT_FILE");
        std::env::remove_var("VOKKO_DANGER_ACCEPT_INVALID_CERTS");

        assert_eq!(config.server_url, "localhost:8443");
        assert_eq!(config.ca_cert_file, Some("/tmp/vokko-test-ca.pem".into()));
        assert!(config.danger_accept_invalid_certs);
    }
}
