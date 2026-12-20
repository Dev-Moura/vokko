use std::cell::RefCell;
use std::rc::Rc;
use std::sync::{Arc, OnceLock};

use gtk4::glib;
use gtk4::prelude::*;
use gtk4::{
    Application, ApplicationWindow, Box as GtkBox, Button, CheckButton, Entry, Label, Orientation,
    PasswordEntry,
};
use tokio::runtime::Runtime;
use tokio::sync::{mpsc, watch};
#[cfg(feature = "audio")]
use vokko_client::audio::{AudioEngine, AudioEvent};
#[cfg(feature = "voice")]
use vokko_client::voice::{VoiceSession, VoiceSessionConfig};
#[cfg(feature = "voice")]
use vokko_client::voice_proto::Packet;
use vokko_client::{
    ApiClient, ClientConfig, ClientError, EventEnvelope, HostAuthResponse, JoinApprovedPayload,
    JoinResponse, RoomState, VoiceInfo, WsClient,
};

static RUNTIME: OnceLock<Runtime> = OnceLock::new();

fn runtime() -> &'static Runtime {
    RUNTIME.get().expect("runtime Tokio não inicializado")
}

fn main() {
    RUNTIME
        .set(Runtime::new().expect("falha ao criar runtime Tokio"))
        .expect("runtime Tokio já inicializado");
    let app = Application::builder()
        .application_id("com.vokko.client")
        .build();
    app.connect_activate(build_ui);
    app.run();
}

struct ConnectResult {
    ws: WsClient,
    cfg: ClientConfig,
    session_id: String,
    token: String,
    voice: Option<VoiceInfo>,
    status: String,
    pending: bool,
}

enum UiEvent {
    Status(String),
    ConnectFailed,
    Connected(Box<ConnectResult>),
    Ws(EventEnvelope),
    #[cfg(feature = "voice")]
    VoiceConnected {
        session: Arc<VoiceSession>,
        voice: VoiceInfo,
        #[cfg(feature = "audio")]
        packets: mpsc::UnboundedReceiver<Packet>,
        #[cfg(feature = "audio")]
        audio_events: mpsc::UnboundedSender<AudioEvent>,
    },
    #[cfg(feature = "voice")]
    VoiceClosed,
    #[cfg(feature = "audio")]
    Audio(AudioEvent),
}

struct Session {
    ws_stop: Option<watch::Sender<bool>>,
    voice_stop: Option<watch::Sender<bool>>,
    cfg: ClientConfig,
    session_id: String,
    token: String,
    voice_info: Option<VoiceInfo>,
    #[cfg(feature = "voice")]
    voice: Option<Arc<VoiceSession>>,
    #[cfg(feature = "audio")]
    audio: Option<AudioEngine>,
}

fn build_ui(app: &Application) {
    let window = ApplicationWindow::builder()
        .application(app)
        .title("Vokko")
        .default_width(620)
        .default_height(700)
        .build();

    let root = GtkBox::new(Orientation::Vertical, 12);
    root.set_margin_top(24);
    root.set_margin_bottom(24);
    root.set_margin_start(24);
    root.set_margin_end(24);

    let title = Label::new(Some("Vokko"));
    title.add_css_class("title-1");
    let subtitle = Label::new(Some("Conecte-se à sua sala de voz self-hosted"));
    subtitle.add_css_class("dim-label");

    let server = Entry::builder()
        .placeholder_text("Servidor (host:8443)")
        .text("localhost:8443")
        .build();
    let room = Entry::builder()
        .placeholder_text("Nome da sala")
        .text("sala")
        .build();
    let name = Entry::builder().placeholder_text("Seu nome").build();
    let password = PasswordEntry::builder().show_peek_icon(true).build();
    password.set_placeholder_text(Some("Senha da sala"));
    let host_mode = CheckButton::with_label("Entrar como host (usa senha do host)");
    let invite = Entry::builder()
        .placeholder_text("Convite (opcional)")
        .build();

    let status = Label::new(Some("Pronto para conectar."));
    status.set_xalign(0.0);
    status.set_wrap(true);
    let connect = Button::with_label("Conectar");

    let mute = CheckButton::with_label("Microfone silenciado");
    mute.set_sensitive(false);
    let noise_suppression = CheckButton::with_label("RNNoise (supressão de ruído)");
    noise_suppression.set_active(true);
    noise_suppression.set_sensitive(false);
    let voice_status = Label::new(Some("Voz: desconectada"));
    voice_status.set_xalign(0.0);
    let speaking = Label::new(Some("Falando: não"));
    speaking.set_xalign(0.0);
    let participants = Label::new(Some("Participantes: nenhum"));
    participants.set_xalign(0.0);
    participants.set_wrap(true);
    let leave = Button::with_label("Sair");

    let session: Rc<RefCell<Option<Session>>> = Rc::new(RefCell::new(None));
    let participant_names: Rc<RefCell<Vec<String>>> = Rc::new(RefCell::new(Vec::new()));
    let (ui_tx, mut ui_rx) = mpsc::unbounded_channel::<UiEvent>();

    let status_event = status.clone();
    let connect_event = connect.clone();
    let voice_status_event = voice_status.clone();
    let speaking_event = speaking.clone();
    let participants_event = participants.clone();
    let mute_event = mute.clone();
    let noise_event = noise_suppression.clone();
    let session_event = session.clone();
    let names_event = participant_names.clone();
    let ui_tx_event = ui_tx.clone();
    glib::spawn_future_local(async move {
        while let Some(event) = ui_rx.recv().await {
            match event {
                UiEvent::Status(text) => status_event.set_label(&text),
                UiEvent::ConnectFailed => {
                    connect_event.set_sensitive(true);
                    mute_event.set_sensitive(false);
                    noise_event.set_sensitive(false);
                    voice_status_event.set_label("Voz: desconectada");
                }
                UiEvent::Connected(result) => {
                    stop_session(&session_event);
                    names_event.borrow_mut().clear();
                    render_participants(&participants_event, &names_event);
                    let voice_stop = if result.pending {
                        None
                    } else {
                        result.voice.clone().map(|voice| {
                            spawn_voice(
                                result.cfg.clone(),
                                result.session_id.clone(),
                                result.token.clone(),
                                voice,
                                ui_tx_event.clone(),
                            )
                        })
                    };
                    let mut current = session_event.borrow_mut();
                    *current = Some(Session {
                        ws_stop: Some(spawn_ws_loop(result.ws, ui_tx_event.clone())),
                        voice_stop,
                        cfg: result.cfg,
                        session_id: result.session_id,
                        token: result.token,
                        voice_info: result.voice,
                        #[cfg(feature = "voice")]
                        voice: None,
                        #[cfg(feature = "audio")]
                        audio: None,
                    });
                    connect_event.set_sensitive(true);
                    status_event.set_label(&result.status);
                }
                UiEvent::Ws(event) => handle_ws_event(
                    event,
                    &session_event,
                    &names_event,
                    &participants_event,
                    &status_event,
                    &ui_tx_event,
                ),
                #[cfg(feature = "voice")]
                UiEvent::VoiceConnected {
                    session: voice_session,
                    voice,
                    #[cfg(feature = "audio")]
                    packets,
                    #[cfg(feature = "audio")]
                    audio_events,
                } => {
                    #[cfg(feature = "audio")]
                    let engine = {
                        let _guard = runtime().enter();
                        AudioEngine::start(voice_session.clone(), &voice, packets, audio_events)
                    };
                    #[cfg(feature = "audio")]
                    match engine {
                        Ok(engine) => {
                            if let Some(current) = session_event.borrow_mut().as_mut() {
                                current.voice = Some(voice_session.clone());
                                current.audio = Some(engine);
                                current.voice_info = Some(voice.clone());
                            }
                            voice_status_event.set_label("Voz: conectada");
                            mute_event.set_sensitive(true);
                            noise_event.set_sensitive(true);
                        }
                        Err(err) => {
                            if let Some(current) = session_event.borrow_mut().as_mut() {
                                current.voice = Some(voice_session);
                                current.voice_info = Some(voice.clone());
                            }
                            status_event.set_label(&format!("Erro de áudio: {err}"));
                        }
                    }
                    #[cfg(not(feature = "audio"))]
                    {
                        if let Some(current) = session_event.borrow_mut().as_mut() {
                            current.voice = Some(voice_session);
                            current.voice_info = Some(voice.clone());
                        }
                        voice_status_event.set_label("Voz DTLS conectada (áudio desabilitado)");
                    }
                }
                #[cfg(feature = "voice")]
                UiEvent::VoiceClosed => {
                    voice_status_event.set_label("Voz: desconectada");
                    speaking_event.set_label("Falando: não");
                    mute_event.set_sensitive(false);
                    noise_event.set_sensitive(false);
                }
                #[cfg(feature = "audio")]
                UiEvent::Audio(event) => match event {
                    AudioEvent::Speaking(is_speaking) => {
                        speaking_event.set_label(if is_speaking {
                            "Falando: sim"
                        } else {
                            "Falando: não"
                        });
                    }
                    AudioEvent::Error(message) => {
                        status_event.set_label(&format!("Erro de áudio: {message}"));
                    }
                },
            }
        }
    });

    let session_connect = session.clone();
    let status_connect = status.clone();
    let connect_button = connect.clone();
    let mute_connect = mute.clone();
    let noise_connect = noise_suppression.clone();
    let ui_tx_connect = ui_tx.clone();
    let server_ui = server.clone();
    let room_ui = room.clone();
    let name_ui = name.clone();
    let password_ui = password.clone();
    let invite_ui = invite.clone();
    let host_mode_ui = host_mode.clone();
    connect.connect_clicked(move |_| {
        let server = server_ui.text().to_string();
        let room = room_ui.text().to_string();
        let name = name_ui.text().to_string();
        let password = password_ui.text().to_string();
        let invite = invite_ui.text().to_string();
        let is_host = host_mode_ui.is_active();
        if server.trim().is_empty() || room.trim().is_empty() || name.trim().is_empty() {
            status_connect.set_label("Informe servidor, sala e nome.");
            return;
        }

        stop_session(&session_connect);
        status_connect.set_label("Conectando...");
        connect_button.set_sensitive(false);
        mute_connect.set_sensitive(false);
        noise_connect.set_sensitive(false);
        let status_ui = status_connect.clone();
        let connect_ui = connect_button.clone();
        let ui_tx = ui_tx_connect.clone();
        runtime().spawn(async move {
            let result: Result<ConnectResult, ClientError> = async {
                let cfg = ClientConfig::new(server.trim());
                let api = ApiClient::new(&cfg)?;
                let (session_id, token, voice, status, pending) = if is_host {
                    let response = api.authenticate_host(&room, &password, &name).await?;
                    let HostAuthResponse {
                        session_id,
                        session_token,
                        room,
                        voice,
                        ..
                    } = response;
                    (
                        session_id,
                        session_token,
                        voice,
                        format!("Host conectado na sala '{}'.", room.name),
                        false,
                    )
                } else {
                    let response = api.join(&room, &password, &name, &invite).await?;
                    let JoinResponse {
                        session_id,
                        session_token,
                        status,
                        voice,
                        ..
                    } = response;
                    let pending = status != "approved";
                    let status = if pending {
                        "Pedido enviado. Aguardando aprovação do host.".to_string()
                    } else {
                        "Conectado à sala.".to_string()
                    };
                    (session_id, session_token, voice, status, pending)
                };
                let ws = WsClient::connect(&cfg, &token).await?;
                Ok(ConnectResult {
                    ws,
                    cfg,
                    session_id,
                    token,
                    voice,
                    status,
                    pending,
                })
            }
            .await;
            match result {
                Ok(connected) => {
                    let _ = ui_tx.send(UiEvent::Connected(Box::new(connected)));
                }
                Err(err) => {
                    let _ = ui_tx.send(UiEvent::Status(format!("Erro: {err}")));
                    let _ = ui_tx.send(UiEvent::ConnectFailed);
                    let _ = status_ui;
                    let _ = connect_ui;
                }
            }
        });
    });

    let mute_session = session.clone();
    let mute_status = status.clone();
    mute.connect_toggled(move |button| {
        let muted = button.is_active();
        let current = mute_session.borrow();
        let Some(current) = current.as_ref() else {
            return;
        };
        #[cfg(feature = "voice")]
        if let Some(voice) = current.voice.as_ref() {
            voice.set_muted(muted);
            mute_status.set_label(if muted {
                "Microfone silenciado."
            } else {
                "Microfone ativo."
            });
        }
        #[cfg(not(feature = "voice"))]
        let _ = (muted, &mute_status);
    });

    let noise_session = session.clone();
    let noise_status = status.clone();
    noise_suppression.connect_toggled(move |button| {
        let enabled = button.is_active();
        let current = noise_session.borrow();
        let Some(current) = current.as_ref() else {
            return;
        };
        #[cfg(feature = "voice")]
        if let Some(voice) = current.voice.as_ref() {
            voice.set_noise_suppression(enabled);
            noise_status.set_label(if enabled {
                "RNNoise ativado."
            } else {
                "RNNoise desativado."
            });
        }
        #[cfg(not(feature = "voice"))]
        let _ = (enabled, &noise_status);
    });

    let session_leave = session.clone();
    let status_leave = status.clone();
    let voice_status_leave = voice_status.clone();
    let speaking_leave = speaking.clone();
    let participants_leave = participants.clone();
    let names_leave = participant_names.clone();
    let connect_leave = connect.clone();
    let mute_leave = mute.clone();
    let noise_leave = noise_suppression.clone();
    leave.connect_clicked(move |_| {
        stop_session(&session_leave);
        names_leave.borrow_mut().clear();
        render_participants(&participants_leave, &names_leave);
        status_leave.set_label("Você saiu da sala.");
        voice_status_leave.set_label("Voz: desconectada");
        speaking_leave.set_label("Falando: não");
        connect_leave.set_sensitive(true);
        mute_leave.set_sensitive(false);
        noise_leave.set_sensitive(false);
    });

    root.append(&title);
    root.append(&subtitle);
    root.append(&server);
    root.append(&room);
    root.append(&name);
    root.append(&password);
    root.append(&host_mode);
    root.append(&invite);
    root.append(&connect);
    root.append(&leave);
    root.append(&status);
    root.append(&voice_status);
    root.append(&speaking);
    root.append(&mute);
    root.append(&noise_suppression);
    root.append(&participants);

    window.set_child(Some(&root));
    window.present();
}

fn spawn_ws_loop(mut ws: WsClient, ui_tx: mpsc::UnboundedSender<UiEvent>) -> watch::Sender<bool> {
    let (stop_tx, mut stop_rx) = watch::channel(false);
    runtime().spawn(async move {
        loop {
            tokio::select! {
                _ = stop_rx.changed() => break,
                event = ws.next_event() => match event {
                    Ok(Some(event)) => {
                        let _ = ui_tx.send(UiEvent::Ws(event));
                    }
                    Ok(None) => {
                        let _ = ui_tx.send(UiEvent::Status("WebSocket desconectado.".into()));
                        break;
                    }
                    Err(err) => {
                        let _ = ui_tx.send(UiEvent::Status(format!("WebSocket: {err}")));
                        break;
                    }
                },
            }
        }
    });
    stop_tx
}

#[cfg(feature = "voice")]
fn spawn_voice(
    cfg: ClientConfig,
    session_id: String,
    _token: String,
    voice: VoiceInfo,
    ui_tx: mpsc::UnboundedSender<UiEvent>,
) -> watch::Sender<bool> {
    let (stop_tx, stop_rx) = watch::channel(false);
    runtime().spawn(async move {
        let connect_cfg = VoiceSessionConfig {
            server_url: cfg.server_url.clone(),
            session_id: session_id.clone(),
            voice: voice.clone(),
            tls: cfg,
        };
        match VoiceSession::connect(connect_cfg).await {
            Ok(session) => {
                session.clone().spawn_keepalive();
                let close_session = session.clone();
                let mut close_stop = stop_rx.clone();
                runtime().spawn(async move {
                    let _ = close_stop.changed().await;
                    let _ = close_session.close().await;
                });
                let (packet_tx, packet_rx) = mpsc::unbounded_channel::<Packet>();
                let recv_session = session.clone();
                let recv_ui = ui_tx.clone();
                runtime().spawn(async move {
                    recv_session.recv_loop(packet_tx).await;
                    let _ = recv_ui.send(UiEvent::VoiceClosed);
                });
                #[cfg(feature = "audio")]
                let (audio_tx, mut audio_rx) = mpsc::unbounded_channel::<AudioEvent>();
                #[cfg(feature = "audio")]
                let audio_ui = ui_tx.clone();
                #[cfg(feature = "audio")]
                runtime().spawn(async move {
                    while let Some(event) = audio_rx.recv().await {
                        let _ = audio_ui.send(UiEvent::Audio(event));
                    }
                });
                #[cfg(feature = "audio")]
                let _ = ui_tx.send(UiEvent::VoiceConnected {
                    session,
                    voice,
                    packets: packet_rx,
                    audio_events: audio_tx,
                });
                #[cfg(not(feature = "audio"))]
                {
                    drop(packet_rx);
                    let _ = ui_tx.send(UiEvent::VoiceConnected { session, voice });
                }
            }
            Err(err) => {
                let _ = ui_tx.send(UiEvent::Status(format!("Falha na voz: {err}")));
                let _ = ui_tx.send(UiEvent::VoiceClosed);
            }
        }
    });
    stop_tx
}

#[cfg(not(feature = "voice"))]
fn spawn_voice(
    _cfg: ClientConfig,
    _session_id: String,
    _token: String,
    _voice: VoiceInfo,
    ui_tx: mpsc::UnboundedSender<UiEvent>,
) -> watch::Sender<bool> {
    let _ = ui_tx.send(UiEvent::Status(
        "Este build não inclui suporte a voz.".into(),
    ));
    let (stop_tx, _) = watch::channel(false);
    stop_tx
}

fn stop_session(session: &Rc<RefCell<Option<Session>>>) {
    if let Some(mut current) = session.borrow_mut().take() {
        if let Some(stop) = current.ws_stop.take() {
            let _ = stop.send(true);
        }
        if let Some(stop) = current.voice_stop.take() {
            let _ = stop.send(true);
        }
        #[cfg(feature = "audio")]
        if let Some(audio) = current.audio.take() {
            audio.stop();
        }
    }
}

fn handle_ws_event(
    event: EventEnvelope,
    session: &Rc<RefCell<Option<Session>>>,
    names: &Rc<RefCell<Vec<String>>>,
    participants_label: &Label,
    status: &Label,
    ui_tx: &mpsc::UnboundedSender<UiEvent>,
) {
    match event.event_type.as_str() {
        "join.approved" => {
            status.set_label("Pedido aprovado. Conectando à voz...");
            let payload: Result<JoinApprovedPayload, _> = serde_json::from_value(event.payload);
            if let Ok(payload) = payload {
                let voice = payload.voice.or_else(|| {
                    session
                        .borrow()
                        .as_ref()
                        .and_then(|current| current.voice_info.clone())
                });
                let data = session.borrow().as_ref().map(|current| {
                    (
                        current.cfg.clone(),
                        current.session_id.clone(),
                        current.token.clone(),
                    )
                });
                if let (Some(voice), Some((cfg, session_id, token))) = (voice, data) {
                    let stop = spawn_voice(cfg, session_id, token, voice, ui_tx.clone());
                    if let Some(current) = session.borrow_mut().as_mut() {
                        current.voice_stop = Some(stop);
                    }
                }
            }
        }
        "join.denied" => status.set_label("Pedido negado pelo host."),
        "join.requested" => status.set_label("Novo pedido de entrada recebido."),
        "participant.joined" => {
            if let Some(name) = event.payload.get("display_name").and_then(|v| v.as_str()) {
                names.borrow_mut().push(name.to_string());
                render_participants(participants_label, names);
            }
        }
        "room.state" => {
            if let Ok(state) = serde_json::from_value::<RoomState>(event.payload) {
                *names.borrow_mut() = state
                    .room
                    .participants
                    .into_iter()
                    .map(|participant| participant.display_name)
                    .collect();
                render_participants(participants_label, names);
            }
        }
        _ => {}
    }
}

fn render_participants(label: &Label, names: &Rc<RefCell<Vec<String>>>) {
    let names = names.borrow();
    if names.is_empty() {
        label.set_label("Participantes: nenhum");
        return;
    }
    label.set_label(&format!("Participantes: {}", names.join(", ")));
}
