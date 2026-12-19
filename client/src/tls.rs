use std::fs;
use std::sync::Arc;

use reqwest::Certificate;
use rustls::client::danger::{HandshakeSignatureValid, ServerCertVerified, ServerCertVerifier};
use rustls::pki_types::{CertificateDer, ServerName, UnixTime};
use rustls::{ClientConfig, DigitallySignedStruct, RootCertStore, SignatureScheme};

use crate::error::{ClientError, Result};
use crate::model::ClientConfig as Config;

pub fn build_http_client(config: &Config) -> Result<reqwest::Client> {
    let base = parse_base(config)?;
    let mut builder = reqwest::Client::builder()
        .user_agent(format!("vokko-client/{}", crate::model::CLIENT_VERSION))
        .timeout(std::time::Duration::from_secs(config.timeout_seconds));

    if let Some(path) = &config.ca_cert_file {
        let pem = fs::read(path)?;
        let certs =
            Certificate::from_pem_bundle(&pem).map_err(|e| ClientError::Tls(e.to_string()))?;
        if certs.is_empty() {
            return Err(ClientError::Tls("CA PEM sem certificados".into()));
        }
        for cert in certs {
            builder = builder.add_root_certificate(cert);
        }
    }
    if config.danger_accept_invalid_certs {
        builder = builder.danger_accept_invalid_certs(true);
    }
    let _ = base;
    builder.build().map_err(ClientError::Http)
}

pub fn build_ws_connector(config: &Config) -> Result<tokio_tungstenite::Connector> {
    let mut roots = RootCertStore::empty();
    roots.extend(webpki_roots::TLS_SERVER_ROOTS.iter().cloned());
    if let Some(path) = &config.ca_cert_file {
        let pem = fs::read(path)?;
        let mut reader = std::io::Cursor::new(pem);
        let certs =
            rustls_pemfile::certs(&mut reader).collect::<std::result::Result<Vec<_>, _>>()?;
        if certs.is_empty() {
            return Err(ClientError::Tls("CA PEM sem certificados".into()));
        }
        for cert in certs {
            roots
                .add(cert)
                .map_err(|e| ClientError::Tls(e.to_string()))?;
        }
    }
    let provider = rustls::crypto::aws_lc_rs::default_provider();
    let schemes = provider
        .signature_verification_algorithms
        .supported_schemes();
    let mut client = ClientConfig::builder_with_provider(Arc::new(provider))
        .with_safe_default_protocol_versions()
        .map_err(|e| ClientError::Tls(e.to_string()))?
        .with_root_certificates(roots)
        .with_no_client_auth();
    if config.danger_accept_invalid_certs {
        client
            .dangerous()
            .set_certificate_verifier(Arc::new(NoCertificateVerification { schemes }));
    }
    Ok(tokio_tungstenite::Connector::Rustls(Arc::new(client)))
}

fn parse_base(config: &Config) -> Result<url::Url> {
    crate::error::parse_server_url(&config.server_url)
}

#[derive(Debug)]
struct NoCertificateVerification {
    schemes: Vec<SignatureScheme>,
}

impl ServerCertVerifier for NoCertificateVerification {
    fn verify_server_cert(
        &self,
        _end_entity: &CertificateDer<'_>,
        _intermediates: &[CertificateDer<'_>],
        _server_name: &ServerName<'_>,
        _ocsp_response: &[u8],
        _now: UnixTime,
    ) -> std::result::Result<ServerCertVerified, rustls::Error> {
        Ok(ServerCertVerified::assertion())
    }

    fn verify_tls12_signature(
        &self,
        _message: &[u8],
        _cert: &CertificateDer<'_>,
        _dss: &DigitallySignedStruct,
    ) -> std::result::Result<HandshakeSignatureValid, rustls::Error> {
        Ok(HandshakeSignatureValid::assertion())
    }

    fn verify_tls13_signature(
        &self,
        _message: &[u8],
        _cert: &CertificateDer<'_>,
        _dss: &DigitallySignedStruct,
    ) -> std::result::Result<HandshakeSignatureValid, rustls::Error> {
        Ok(HandshakeSignatureValid::assertion())
    }

    fn supported_verify_schemes(&self) -> Vec<SignatureScheme> {
        self.schemes.clone()
    }
}
