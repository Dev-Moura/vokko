use url::Url;

#[derive(Debug, thiserror::Error)]
pub enum ClientError {
    #[error("configuração inválida: {0}")]
    Config(String),
    #[error("URL inválida: {0}")]
    Url(#[from] url::ParseError),
    #[error("requisição HTTP falhou: {0}")]
    Http(#[from] reqwest::Error),
    #[error("JSON inválido: {0}")]
    Json(#[from] serde_json::Error),
    #[error("TLS inválido: {0}")]
    Tls(String),
    #[error("WebSocket falhou: {0}")]
    WebSocket(#[from] tokio_tungstenite::tungstenite::Error),
    #[error("voz: {0}")]
    Voice(String),
    #[error("áudio: {0}")]
    Audio(String),
    #[error("API {status}: {code} - {message}")]
    Api {
        status: u16,
        code: String,
        message: String,
    },
    #[error("io: {0}")]
    Io(#[from] std::io::Error),
}

pub type Result<T> = std::result::Result<T, ClientError>;

pub fn parse_server_url(raw: &str) -> Result<Url> {
    let normalized = raw.trim().trim_end_matches('/');
    let with_scheme = if normalized.starts_with("http://") || normalized.starts_with("https://") {
        normalized.to_string()
    } else {
        format!("https://{}", normalized)
    };
    let mut url = Url::parse(&with_scheme)?;
    if url.host_str().is_none() {
        return Err(ClientError::Config("host do servidor ausente".into()));
    }
    if url.path() != "/" {
        return Err(ClientError::Config(
            "URL do servidor não deve conter caminho; use apenas host e porta".into(),
        ));
    }
    url.set_query(None);
    url.set_fragment(None);
    Ok(url)
}

pub fn api_url(base: &Url, path: &str) -> Result<Url> {
    let base = format!("{}api/v1/", base.as_str());
    Ok(Url::parse(&format!(
        "{}{}",
        base,
        path.trim_start_matches('/')
    ))?)
}

pub fn ws_url(base: &Url, token: &str) -> Result<Url> {
    let mut url = base.clone();
    url.set_scheme(match url.scheme() {
        "http" => "ws",
        _ => "wss",
    })
    .map_err(|_| ClientError::Config("falha ao converter URL para WS".into()))?;
    let mut url = api_url(&Url::parse(url.as_ref())?, "ws")?;
    url.set_query(Some(&format!("token={}", urlencode(token))));
    Ok(url)
}

fn urlencode(value: &str) -> String {
    let mut out = String::new();
    for byte in value.bytes() {
        match byte {
            b'A'..=b'Z' | b'a'..=b'z' | b'0'..=b'9' | b'-' | b'_' | b'.' | b'~' => {
                out.push(byte as char)
            }
            _ => out.push_str(&format!("%{:02X}", byte)),
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parse_server_url_defaults_https() {
        let url = parse_server_url("vokko.example:8443").unwrap();
        assert_eq!(url.scheme(), "https");
        assert_eq!(url.port(), Some(8443));
    }

    #[test]
    fn api_and_ws_urls() {
        let base = parse_server_url("https://vokko.example:8443/").unwrap();
        assert_eq!(
            api_url(&base, "auth/host").unwrap().as_str(),
            "https://vokko.example:8443/api/v1/auth/host"
        );
        let ws = ws_url(&base, "a+b/c=").unwrap();
        assert_eq!(ws.scheme(), "wss");
        assert_eq!(ws.path(), "/api/v1/ws");
        assert_eq!(ws.query(), Some("token=a%2Bb%2Fc%3D"));
    }
}
