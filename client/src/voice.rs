use std::sync::atomic::{AtomicBool, AtomicU32, AtomicU64, Ordering};
use std::sync::Arc;
use std::time::Duration;

use dtls::config::{Config as DtlsConfig, ExtendedMasterSecretType};
use dtls::conn::DTLSConn;
use dtls::Error as DtlsError;
use tokio::net::UdpSocket;
use tokio::sync::mpsc;
use uuid::Uuid;
use webrtc_util::conn::Conn;

use crate::error::{parse_server_url, ClientError, Result};
use crate::model::{ClientConfig, VoiceInfo};
use crate::voice_proto::{
    marshal, marshal_auth, parse, parse_auth_ok, Packet, MAX_PACKET, PKT_AUDIO, PKT_KEEPALIVE,
    VERSION,
};

#[derive(Clone, Debug)]
pub struct VoiceSessionConfig {
    pub server_url: String,
    pub session_id: String,
    pub voice: VoiceInfo,
    pub tls: ClientConfig,
}

pub struct VoiceSession {
    conn: Arc<DTLSConn>,
    session_id: Uuid,
    seq: AtomicU32,
    ts: AtomicU64,
    muted: AtomicBool,
    noise_suppression: AtomicBool,
    closed: AtomicBool,
}

impl VoiceSession {
    pub async fn connect(cfg: VoiceSessionConfig) -> Result<Arc<Self>> {
        let base = parse_server_url(&cfg.server_url)?;
        let host = base
            .host_str()
            .ok_or_else(|| ClientError::Config("host ausente".into()))?;
        let port = cfg.voice.udp_port as u16;
        let addr = format!("{}:{}", host, port);
        let udp = UdpSocket::bind("0.0.0.0:0").await?;
        udp.connect(&addr).await?;
        let conn_arc: Arc<dyn Conn + Send + Sync> = Arc::new(udp);

        let mut dtls_cfg = DtlsConfig {
            insecure_skip_verify: cfg.tls.danger_accept_invalid_certs,
            extended_master_secret: ExtendedMasterSecretType::Require,
            server_name: host.to_string(),
            ..Default::default()
        };
        dtls_cfg
            .roots_cas
            .extend(webpki_roots::TLS_SERVER_ROOTS.iter().cloned());
        if let Some(path) = &cfg.tls.ca_cert_file {
            let pem = std::fs::read(path)?;
            let mut reader = std::io::Cursor::new(pem);
            let certs =
                rustls_pemfile::certs(&mut reader).collect::<std::result::Result<Vec<_>, _>>()?;
            for cert in certs {
                dtls_cfg
                    .roots_cas
                    .add(cert)
                    .map_err(|e| ClientError::Tls(e.to_string()))?;
            }
        }

        let dtls = DTLSConn::new(conn_arc, dtls_cfg, true, None)
            .await
            .map_err(|e| ClientError::Voice(format!("handshake DTLS: {e}")))?;
        let dtls = Arc::new(dtls);

        let session_id = Uuid::parse_str(&cfg.session_id)
            .map_err(|e| ClientError::Config(format!("session_id inválido: {e}")))?;
        let auth = marshal_auth(&cfg.voice.token, &cfg.session_id)
            .map_err(|e| ClientError::Voice(format!("marshal auth: {e}")))?;
        dtls.write(&auth, Some(Duration::from_secs(5)))
            .await
            .map_err(|e| ClientError::Voice(format!("envio AUTH: {e}")))?;

        let mut buf = vec![0u8; MAX_PACKET];
        let n = dtls
            .read(&mut buf, Some(Duration::from_secs(5)))
            .await
            .map_err(|e| ClientError::Voice(format!("resposta AUTH: {e}")))?;
        parse_auth_ok(&buf[..n])
            .map_err(|e| ClientError::Voice(format!("autenticação de voz: {e}")))?;

        Ok(Arc::new(Self {
            conn: dtls,
            session_id,
            seq: AtomicU32::new(0),
            ts: AtomicU64::new(0),
            muted: AtomicBool::new(false),
            noise_suppression: AtomicBool::new(true),
            closed: AtomicBool::new(false),
        }))
    }

    pub fn set_muted(&self, muted: bool) {
        self.muted.store(muted, Ordering::Relaxed);
    }
    pub fn muted(&self) -> bool {
        self.muted.load(Ordering::Relaxed)
    }
    pub fn set_noise_suppression(&self, enabled: bool) {
        self.noise_suppression.store(enabled, Ordering::Relaxed);
    }
    pub fn noise_suppression(&self) -> bool {
        self.noise_suppression.load(Ordering::Relaxed)
    }
    pub fn is_closed(&self) -> bool {
        self.closed.load(Ordering::Relaxed)
    }
    pub fn id(&self) -> Uuid {
        self.session_id
    }

    pub async fn send_audio(&self, opus_payload: Vec<u8>) -> Result<()> {
        if self.muted() || self.closed.load(Ordering::Relaxed) {
            return Ok(());
        }
        let pkt = Packet {
            version: VERSION,
            kind: PKT_AUDIO,
            flags: 0,
            sequence: self.seq.fetch_add(1, Ordering::Relaxed),
            sender_id: self.session_id,
            timestamp: self.ts.fetch_add(960, Ordering::Relaxed),
            payload: opus_payload,
        };
        let bytes = marshal(&pkt);
        self.conn
            .write(&bytes, Some(Duration::from_secs(1)))
            .await
            .map_err(|e| ClientError::Voice(format!("envio áudio: {e}")))?;
        Ok(())
    }

    pub async fn send_keepalive(&self) -> Result<()> {
        if self.closed.load(Ordering::Relaxed) {
            return Ok(());
        }
        let pkt = Packet {
            version: VERSION,
            kind: PKT_KEEPALIVE,
            flags: 0,
            sequence: 0,
            sender_id: self.session_id,
            timestamp: 0,
            payload: vec![],
        };
        let bytes = marshal(&pkt);
        self.conn
            .write(&bytes, Some(Duration::from_secs(1)))
            .await
            .map_err(|e| ClientError::Voice(format!("keepalive: {e}")))?;
        Ok(())
    }

    pub async fn recv_loop(self: Arc<Self>, tx: mpsc::UnboundedSender<Packet>) {
        let mut buf = vec![0u8; MAX_PACKET];
        loop {
            if self.closed.load(Ordering::Relaxed) {
                break;
            }
            match self
                .conn
                .read(&mut buf, Some(Duration::from_secs(30)))
                .await
            {
                Ok(n) => {
                    if let Ok(pkt) = parse(&buf[..n]) {
                        if pkt.kind == PKT_AUDIO && !pkt.payload.is_empty() {
                            let _ = tx.send(pkt);
                        }
                    }
                }
                Err(DtlsError::ErrDeadlineExceeded) => continue,
                Err(_) => break,
            }
        }
    }

    pub async fn close(&self) -> Result<()> {
        self.closed.store(true, Ordering::Relaxed);
        self.conn
            .close()
            .await
            .map_err(|e| ClientError::Voice(format!("fechar DTLS: {e}")))?;
        Ok(())
    }

    pub fn spawn_keepalive(self: Arc<Self>) {
        tokio::spawn(async move {
            let mut interval = tokio::time::interval(Duration::from_secs(15));
            loop {
                interval.tick().await;
                if self.closed.load(Ordering::Relaxed) {
                    break;
                }
                if self.send_keepalive().await.is_err() {
                    break;
                }
            }
        });
    }
}
