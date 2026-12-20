use serde::{Deserialize, Serialize};
use uuid::Uuid;

pub const VERSION: u8 = 0x01;
pub const PKT_AUDIO: u8 = 0x01;
pub const PKT_KEEPALIVE: u8 = 0x02;
pub const PKT_AUTH: u8 = 0x03;
pub const PKT_AUTH_OK: u8 = 0x04;
pub const PKT_AUTH_ERR: u8 = 0x05;
pub const HEADER_SIZE: usize = 34;
pub const MAX_PACKET: usize = 1500;
pub const MAX_AUTH: usize = 512;

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Packet {
    pub version: u8,
    pub kind: u8,
    pub flags: u16,
    pub sequence: u32,
    pub sender_id: Uuid,
    pub timestamp: u64,
    pub payload: Vec<u8>,
}

#[derive(Debug, thiserror::Error)]
pub enum ProtoError {
    #[error("pacote curto")]
    Short,
    #[error("versão inválida")]
    Version,
    #[error("tamanho inválido")]
    Length,
    #[error("tipo de pacote inválido")]
    PacketType,
    #[error("json inválido: {0}")]
    Json(#[from] serde_json::Error),
    #[error("autenticação rejeitada: {0}")]
    AuthRejected(String),
    #[error("campos de auth ausentes")]
    MissingAuth,
}

pub fn parse(buf: &[u8]) -> Result<Packet, ProtoError> {
    if buf.len() < HEADER_SIZE {
        return Err(ProtoError::Short);
    }
    if buf.len() > MAX_PACKET {
        return Err(ProtoError::Length);
    }
    let n = u16::from_be_bytes([buf[32], buf[33]]) as usize;
    if HEADER_SIZE + n != buf.len() {
        return Err(ProtoError::Length);
    }
    let version = buf[0];
    if version != VERSION {
        return Err(ProtoError::Version);
    }
    if !matches!(
        buf[1],
        PKT_AUDIO | PKT_KEEPALIVE | PKT_AUTH | PKT_AUTH_OK | PKT_AUTH_ERR
    ) {
        return Err(ProtoError::PacketType);
    }
    let mut id_bytes = [0u8; 16];
    id_bytes.copy_from_slice(&buf[8..24]);
    Ok(Packet {
        version,
        kind: buf[1],
        flags: u16::from_be_bytes([buf[2], buf[3]]),
        sequence: u32::from_be_bytes(buf[4..8].try_into().unwrap()),
        sender_id: Uuid::from_bytes(id_bytes),
        timestamp: u64::from_be_bytes(buf[24..32].try_into().unwrap()),
        payload: buf[34..].to_vec(),
    })
}

pub fn marshal(p: &Packet) -> Vec<u8> {
    let mut out = Vec::with_capacity(HEADER_SIZE + p.payload.len());
    out.push(p.version);
    out.push(p.kind);
    out.extend_from_slice(&p.flags.to_be_bytes());
    out.extend_from_slice(&p.sequence.to_be_bytes());
    out.extend_from_slice(p.sender_id.as_bytes());
    out.extend_from_slice(&p.timestamp.to_be_bytes());
    out.extend_from_slice(&(p.payload.len() as u16).to_be_bytes());
    out.extend_from_slice(&p.payload);
    out
}

#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct AuthPayload {
    pub token: String,
    pub session_id: String,
}

#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct AuthErrorPayload {
    pub code: String,
    pub message: String,
}

pub fn marshal_auth(token: &str, session_id: &str) -> Result<Vec<u8>, ProtoError> {
    let payload = serde_json::to_vec(&AuthPayload {
        token: token.to_string(),
        session_id: session_id.to_string(),
    })?;
    Ok(marshal(&Packet {
        version: VERSION,
        kind: PKT_AUTH,
        flags: 0,
        sequence: 0,
        sender_id: Uuid::nil(),
        timestamp: 0,
        payload,
    }))
}

pub fn parse_auth_payload(payload: &[u8]) -> Result<AuthPayload, ProtoError> {
    if payload.len() > MAX_AUTH {
        return Err(ProtoError::Length);
    }
    let auth: AuthPayload = serde_json::from_slice(payload)?;
    if auth.token.is_empty() || auth.session_id.is_empty() {
        return Err(ProtoError::MissingAuth);
    }
    Ok(auth)
}

pub fn parse_auth_ok(buf: &[u8]) -> Result<(), ProtoError> {
    let p = parse(buf)?;
    if p.kind == PKT_AUTH_OK {
        return Ok(());
    }
    if p.kind == PKT_AUTH_ERR {
        let err: AuthErrorPayload = serde_json::from_slice(&p.payload)?;
        return Err(ProtoError::AuthRejected(format!(
            "{}: {}",
            err.code, err.message
        )));
    }
    Err(ProtoError::PacketType)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn roundtrip_audio() {
        let p = Packet {
            version: VERSION,
            kind: PKT_AUDIO,
            flags: 1,
            sequence: 42,
            sender_id: Uuid::new_v4(),
            timestamp: 99,
            payload: vec![1, 2, 3, 4],
        };
        let b = marshal(&p);
        let got = parse(&b).unwrap();
        assert_eq!(got, p);
    }

    #[test]
    fn rejects_short() {
        assert!(matches!(parse(&[0u8; 10]), Err(ProtoError::Short)));
    }

    #[test]
    fn auth_payload_shape() {
        let b = marshal_auth("tok", "sid").unwrap();
        let p = parse(&b).unwrap();
        assert_eq!(p.kind, PKT_AUTH);
        let a = parse_auth_payload(&p.payload).unwrap();
        assert_eq!(a.token, "tok");
        assert_eq!(a.session_id, "sid");
    }

    #[test]
    fn auth_payload_requires_fields() {
        let payload = serde_json::to_vec(&AuthPayload {
            token: String::new(),
            session_id: "sid".into(),
        })
        .unwrap();
        assert!(matches!(
            parse_auth_payload(&payload),
            Err(ProtoError::MissingAuth)
        ));
    }

    #[test]
    fn auth_error_is_reported() {
        let payload = serde_json::to_vec(&AuthErrorPayload {
            code: "voice_unauthorized".into(),
            message: "token inválido".into(),
        })
        .unwrap();
        let b = marshal(&Packet {
            version: VERSION,
            kind: PKT_AUTH_ERR,
            flags: 0,
            sequence: 0,
            sender_id: Uuid::nil(),
            timestamp: 0,
            payload,
        });
        let err = parse_auth_ok(&b).unwrap_err().to_string();
        assert!(err.contains("voice_unauthorized"));
        assert!(err.contains("token inválido"));
    }

    #[test]
    fn rejects_unknown_packet_type() {
        let mut b = marshal(&Packet {
            version: VERSION,
            kind: PKT_AUDIO,
            flags: 0,
            sequence: 0,
            sender_id: Uuid::nil(),
            timestamp: 0,
            payload: vec![],
        });
        b[1] = 0xff;
        assert!(matches!(parse(&b), Err(ProtoError::PacketType)));
    }
}
