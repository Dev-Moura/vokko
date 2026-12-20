pub mod api;
pub mod error;
pub mod model;
pub mod tls;
pub mod ws;

pub use api::ApiClient;
pub use error::{api_url, parse_server_url, ws_url, ClientError, Result};
pub use model::*;
pub use ws::WsClient;

pub mod voice_proto;

#[cfg(feature = "audio")]
pub mod audio;

#[cfg(feature = "voice")]
pub mod voice;
