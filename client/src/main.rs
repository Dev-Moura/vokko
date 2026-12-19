use std::cell::RefCell;
use std::rc::Rc;

use gtk4::prelude::*;
use gtk4::{
    Application, ApplicationWindow, Box as GtkBox, Button, CheckButton, Entry, Label, Orientation,
    PasswordEntry,
};
use vokko_client::{ApiClient, ClientConfig, ClientError, WsClient};

fn main() {
    let app = Application::builder()
        .application_id("com.vokko.client")
        .build();
    app.connect_activate(build_ui);
    app.run();
}

struct Session {
    ws: Option<WsClient>,
}

fn build_ui(app: &Application) {
    let window = ApplicationWindow::builder()
        .application(app)
        .title("Vokko")
        .default_width(560)
        .default_height(520)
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

    let session: Rc<RefCell<Option<Session>>> = Rc::new(RefCell::new(None));
    let status_clone = status.clone();
    let connect_clone = connect.clone();
    let session_clone = session.clone();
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

        status_clone.set_label("Conectando...");
        connect_clone.set_sensitive(false);
        let status_ui = status_clone.clone();
        let connect_ui = connect_clone.clone();
        let session_ui = session_clone.clone();

        gtk4::glib::spawn_future_local(async move {
            let result: Result<(Option<WsClient>, String), ClientError> = async {
                let cfg = ClientConfig::new(server.trim());
                let api = ApiClient::new(&cfg)?;
                if is_host {
                    let res = api.authenticate_host(&room, &password, &name).await?;
                    let token = res.session_token;
                    let ws = WsClient::connect(&cfg, &token).await.ok();
                    Ok((ws, format!("Host conectado na sala '{}'.", res.room.name)))
                } else {
                    let res = api.join(&room, &password, &name, &invite).await?;
                    let token = res.session_token;
                    let msg = if res.status == "approved" {
                        "Conectado à sala.".to_string()
                    } else {
                        "Pedido enviado. Aguardando aprovação do host.".to_string()
                    };
                    let ws = WsClient::connect(&cfg, &token).await.ok();
                    Ok((ws, msg))
                }
            }
            .await;

            match result {
                Ok((ws, msg)) => {
                    *session_ui.borrow_mut() = Some(Session { ws });
                    status_ui.set_label(&msg);
                }
                Err(err) => status_ui.set_label(&format!("Erro: {}", err)),
            }
            connect_ui.set_sensitive(true);
        });
    });

    let session_leave = session.clone();
    let status_leave = status.clone();
    let leave = Button::with_label("Sair");
    leave.connect_clicked(move |_| {
        if let Some(mut current) = session_leave.borrow_mut().take() {
            if let Some(ws) = current.ws.take() {
                gtk4::glib::spawn_future_local(async move {
                    let _ = ws.close().await;
                });
            }
            status_leave.set_label("Você saiu da sala.");
        }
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

    window.set_child(Some(&root));
    window.present();
}
