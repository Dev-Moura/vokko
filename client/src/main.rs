use gtk4::prelude::*;
use gtk4::{
    Application, ApplicationWindow, Box as GtkBox, Button, Entry, Label, Orientation, PasswordEntry,
};

fn main() {
    let app = Application::builder()
        .application_id("com.vokko.client")
        .build();
    app.connect_activate(build_ui);
    app.run();
}

fn build_ui(app: &Application) {
    let window = ApplicationWindow::builder()
        .application(app)
        .title("Vokko")
        .default_width(520)
        .default_height(420)
        .build();

    let root = GtkBox::new(Orientation::Vertical, 12);
    root.set_margin_top(24);
    root.set_margin_bottom(24);
    root.set_margin_start(24);
    root.set_margin_end(24);

    let title = Label::new(Some("Vokko"));
    title.add_css_class("title-1");
    let subtitle = Label::new(Some("Sala de voz self-hosted (MVP em desenvolvimento)"));
    subtitle.add_css_class("dim-label");

    let server = Entry::builder()
        .placeholder_text("Servidor (https://host:8443)")
        .build();
    let room = Entry::builder().placeholder_text("Nome da sala").build();
    let name = Entry::builder().placeholder_text("Seu nome").build();
    let password = PasswordEntry::builder()
        .placeholder_text("Senha da sala/host")
        .show_peek_icon(true)
        .build();

    let status = Label::new(Some("Pronto para conectar."));
    status.set_xalign(0.0);

    let connect = Button::with_label("Conectar (placeholder)");
    let status_clone = status.clone();
    connect.connect_clicked(move |_| {
        status_clone
            .set_text("UI bootstrap criada. Integração de rede/voz entra nos próximos PRs.");
    });

    root.append(&title);
    root.append(&subtitle);
    root.append(&server);
    root.append(&room);
    root.append(&name);
    root.append(&password);
    root.append(&connect);
    root.append(&status);

    window.set_child(Some(&root));
    window.present();
}
