# Histórico da Sessão — Vokko

> Documento de continuidade para novas sessões. Resume o estado atual do repositório, entregas concluídas, alterações pendentes e próximos passos sem precisar reler todo o projeto.
> Última atualização: `2026-12-24` · Branch atual: `chore/p0-14-smoke-hardening` · Base `main`: `de7a1b7`

## 1. Visão rápida do estado

- **Repo**: `/home/michael/PycharmProjects/vokko` (`https://github.com/Dev-Moura/vokko`)
- **Stack**: Servidor Go (`8443` HTTPS/WSS, `8444` UDP/DTLS) + PostgreSQL + Cliente Rust/GTK4 (`cpal`, `opus`, `nnnoiseless`, `dtls`)
- **Toolchains locais**: Rust em `/home/michael/.cargo/bin`; Go em `/home/michael/.local/tools/go/bin/go`
- **Git flow**: nada direto na `main`; branch por entrega, commits com gitmoji e PR para revisão.
- **PRs já integrados na `main`**:
  - `#1` `936b893` — `docs/fase-0-planejamento` (ADRs `0001`–`0004`, `docs/plano-execucao.md`, rename para Vokko)
  - `#2` `0a4e905` — `feat/server-bootstrap` (servidor Go, config, auth, migrations/store bootstrap)
  - `#3` `c736579` — `feat/db-schema` (`server/migrations/0001_init.{up,down}.sql`)
  - `#5` `ef4797e` — `feat/client-gtk-bootstrap` (`client/`, Cargo.toml, `.gitignore`)
  - `#6` `3e1efe8` — `feat/ws-room-state` (`server/internal/ws/hub.go`, eventos da sala)
  - `#7` `575c0e5` — `feat/ui-states` (`docs/ui/fluxos-mvp.md`)
  - `#8` `ec95727` — `sync/admission-ws-to-main` (sincroniza admissão da sala + WS na `main`)
  - `#9` `a75d790` — `feat/voice-relay` (`server/internal/voice/{protocol,server}.go` + testes)
  - `#10` `908f158` — `feat/client-api-ws` (integração REST/WS + correção de compilação GTK4)
  - `#11` `eedab84` — `feat/client-voice-audio` (voz DTLS + pipeline de áudio no cliente)
  - `#12` `de7a1b7` — `feat/client-voice-audio` (rate limiter no servidor HTTP)

> **PR aberto**: `#13` (`chore/p0-14-smoke-hardening`) — redação de logs sensíveis, infraestrutura Docker/smoke tests, empacotamento e documentação; aguardando revisão, sem merge.

## 2. Estrutura atual relevante (arquivos existentes)

- **Docs**: `README.md`, `docs/plano-execucao.md`, `docs/ADR/0001-escopo-mvp.md`, `docs/ADR/0002-arquitetura.md`, `docs/ADR/0003-protocolo-e-contratos.md`, `docs/ADR/0004-modelo-dominio.md`, `docs/ui/fluxos-mvp.md`
- **Servidor (Go)**:
  - `server/cmd/{server,migrate}/main.go`
  - `server/internal/config/{config,config_test}.go`
  - `server/internal/auth/{password,tokens}.go`
  - `server/internal/store/{store,migrate,room}.go`
  - `server/internal/room/service.go`
  - `server/internal/httpapi/{api,api_test}.go`
  - `server/internal/ws/hub.go`
  - `server/internal/voice/{protocol,protocol_test,server,server_test}.go`
  - `server/migrations/0001_init.{up,down}.sql`
- **Cliente (Rust/GTK4)**:
  - `client/Cargo.toml`, `client/Cargo.lock`
  - `client/src/{lib,main,api,ws,model,tls,error}.rs`
  - Novos (não commitados): `client/src/{voice_proto,voice,audio}.rs`

## 3. Alterações não commitadas na branch `feat/client-voice-audio`

### Arquivos modificados
- `client/Cargo.toml`
  - Features atualizadas: `default = ["gui", "voice"]`, `gui = ["dep:gtk4"]`, `voice = ["dep:dtls", "dep:webrtc-util"]`, `audio = ["voice", "dep:cpal", "dep:nnnoiseless", "dep:opus"]`.
  - Dependências adicionadas: `cpal 0.18.2`, `dtls 0.17.4`, `nnnoiseless 0.5.2` (`default-features = false`), `opus 0.4.0`, `webrtc-util 0.17.4` (`default-features = false`, `features = ["conn"]`) — todas opcionais.
  - `uuid = { version = "1.29.3", features = ["v4", "serde"] }` (não opcional).
- `client/Cargo.lock` — atualizado pelas dependências acima.
- `client/src/error.rs` — adicionadas variantes `ClientError::Voice(String)` e `ClientError::Audio(String)`.
- `client/src/lib.rs` — expõe `pub mod voice_proto`, `#[cfg(feature = "voice")] pub mod voice` e `#[cfg(feature = "audio")] pub mod audio`.
- `client/src/main.rs` — reescrito para integrar sessão REST/WS + voz DTLS + controles de UI:
  - Runtime Tokio global via `OnceLock<Runtime>`.
  - Canal de UI usando `tokio::sync::mpsc::unbounded_channel::<UiEvent>()` + `glib::spawn_future_local` (porque `glib` 0.21.5 removeu `glib::Sender`/`MainContext::channel`).
  - `spawn_ws_loop`, `spawn_voice`, `stop_session`, `handle_ws_event`, `render_participants`.
  - Corrigidos erros de borrow/move (`E0382`, `E0596`) clonando widgets GTK antes dos closures (`mute_connect`, `noise_connect`, `connect_leave`, `mute_leave`, `noise_leave`), `mut stop_rx`, `session.clone().spawn_keepalive()`, e `_token`.
  - Corrigido warning Clippy `large_enum_variant` usando `UiEvent::Connected(Box<ConnectResult>)`.

### Arquivos novos (untracked)
- `client/src/voice_proto.rs`
  - Espelha `server/internal/voice/protocol.go`: `VERSION=0x01`, `HEADER_SIZE=34`, `MAX_PACKET=1500`, `MAX_AUTH=512`, tipos `PKT_AUDIO=0x01`, `PKT_KEEPALIVE=0x02`, `PKT_AUTH=0x03`, `PKT_AUTH_OK=0x04`, `PKT_AUTH_ERR=0x05`.
  - `Packet`, `ProtoError` (inclui `PacketType`, `AuthRejected(String)`, `MissingAuth`), `parse`, `marshal`, `marshal_auth`, `parse_auth_payload`, `parse_auth_ok`.
  - Header big-endian: `version[0]`, `kind[1]`, `flags[2..4]`, `sequence[4..8]`, `sender_id[8..24]`, `timestamp[24..32]`, `payload_len[32..34]`.
  - Inclui testes unitários de roundtrip, pacote curto, shape/campos de auth, erro de auth e tipo desconhecido.
- `client/src/voice.rs`
  - `VoiceSessionConfig` e `VoiceSession`: `UdpSocket::bind("0.0.0.0:0")`, `connect`, `DTLSConn::new(..., true, None)`.
  - `DtlsConfig` com `server_name`, `ExtendedMasterSecretType::Require`, `roots_cas` (`webpki_roots`), CA PEM customizada (`ca_cert_file`) e `insecure_skip_verify` (`danger_accept_invalid_certs`).
  - Envia `PKT_AUTH` (`token` + `session_id`), valida `PKT_AUTH_OK`/`PKT_AUTH_ERR`, gerencia `keepalive`, `send_audio`, `recv_loop` (envia `Packet` via `mpsc::UnboundedSender<Packet>`), `close`, `id`, `muted` e `noise_suppression`.
- `client/src/audio.rs`
  - `AudioEngine` e `AudioEvent::{Speaking(bool), Error(String)}`.
  - `cpal` entrada/saída com suporte a `F32`, `I16`, `U16`; seleção preferindo `48_000` Hz (fallback `44_100` Hz) + `Resampler` linear.
  - Opus mono 48 kHz, frames de 20 ms (`960` amostras), `nnnoiseless::DenoiseState` com VAD e toggle de supressão de ruído/mute via `VoiceSession`.
  - Decoders e resamplers por `Uuid` no playback (ignora `self_id`).
  - Corrigidos erros de tipo encontrados no typecheck: `build_input_stream`/`build_output_stream` agora recebem `&SupportedStreamConfig` (chamando `.config()` e `.sample_format()`), e `let mut vad: f32 = 0.0;`.
  - Corrigidos warnings Clippy: `*config` em vez de `config.clone()`, `as_chunks::<DENOISE_FRAME>().0` e `Entry::Vacant` no `HashMap` de decoders.

## 4. Verificações executadas e resultados

Deps reais instaladas e confirmadas (`alsa 1.2.15.3`, `cmake 4.2.3`); stubs temporários em `/tmp/opencode` removidos; artefatos cacheados de `alsa-sys` e `opusic-sys` limpos antes do build real.

- `cargo fmt --all -- --check` — **OK**.
- `cargo test --no-default-features --lib` — **OK** (`8 passed; 0 failed`).
- `cargo test --features "gui voice audio" --lib` — **OK** (`8 passed; 0 failed`).
- `cargo clippy --no-default-features --features "gui voice" --bin vokko-client -- -D warnings` — **OK**.
- `cargo clippy --features "gui voice audio" --bin vokko-client -- -D warnings` — **OK**.
- `cargo check --no-default-features --features "gui voice" --bin vokko-client` — **OK**.
- `cargo check --features "gui voice audio" --bin vokko-client` — **OK**.
- `cargo build --features "gui voice audio" --bin vokko-client` — **OK** (link real com `libasound` e `opus` bundled via `cmake`).

## 5. Detalhes críticos do ambiente e contratos

- **Dependências de sistema** (já instaladas neste ambiente): `libasound2-dev`, `cmake` (necessário para `opusic-sys 0.7.9` bundled) e `pkg-config`. `libopus-dev` não é obrigatório.
- **Stubs temporários**: `/tmp/opencode/pkgconfig/alsa.pc` e `/tmp/opencode/bin/cmake` já foram removidos.
- **Contrato importante servidor/cliente**:
  - `server/internal/httpapi/api.go` emite WS `join.approved` com `join_request_id`, `status`, `voice` (sem `session_id`); o cliente guarda `session_id` de `JoinResponse`/`HostAuthResponse`.
  - Servidor DTLS reescreve `sender_id` no relay.
- **Empacotamento futuro**:
   - `.deb` deve declarar dependências de runtime (`libgtk-4-1`, `libasound2t64`, etc.).
  - MSI deve embutir DLLs do GTK4/runtime.

## 6. Próximos passos (em ordem)

1. Revisar e aprovar/rejeitar o PR `#13` (não fundir automaticamente).
2. Completar pendências de P0-15 (`Retry-After`, janela deslizante, `/metrics`) e P0-17 (hook `post-commit` versionado).
3. Testes end-to-end de GUI/áudio/DTLS real e geração/validação final dos pacotes `.deb` e MSI.

## Últimas alterações

### Commit 34b61a83 — 2026-12-24 17:45:43
**Autor**: Michael.Ubuntu
**Mensagem**: :package: adiciona empacotamento deb/msi e atualiza documentação
**Arquivos modificados**: 12 arquivos

