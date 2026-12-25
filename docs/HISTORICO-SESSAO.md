# Histórico da Sessão — Vokko

> Documento de continuidade para novas sessões. Resume o estado atual do repositório, entregas concluídas, alterações pendentes e próximos passos sem precisar reler todo o projeto.
> Última atualização: `2026-12-24` · Branch atual: `docs/historico-pos-pr13` · Base `main`: `7063737`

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
  - `#13` `7063737` — `chore/p0-14-smoke-hardening` (redação de logs, Docker/smoke P0-14, empacotamento P0-16, rate limit P0-15 com janela deslizante/Retry-After/`/metrics`)

> **PRs abertos**: nenhum no momento.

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

## 3. Estado das entregas recentes (P0-14 a P0-17)

- **P0-14 (concluído)**: Docker (`server/Dockerfile`, `client/Dockerfile`, `docker-compose.yml`) e `scripts/smoke-test.sh` (9/9 E2E REST) com healthcheck do PostgreSQL, `migrate` one-shot e variáveis obrigatórias. E2E GUI/áudio/DTLS real ainda pendente.
- **P0-15 (concluído)**: rate limit por IP com janela deslizante (60 req/min), `429 RATE_LIMITED` + `Retry-After`, endpoint `/metrics` Prometheus em texto e testes unitários (`server/internal/httpapi`).
- **P0-16 (parcial)**: scripts `.deb` (`packaging/debian/*`) e abordagem MSI (`packaging/msi_approach.md`) presentes; falta gerar/validar pacotes finais.
- **P0-17 (parcial)**: `scripts/update-history.sh` corrigido (caminho dinâmico/parsing) e `core.hooksPath=scripts/` configurado localmente; falta hook `post-commit` versionado para atualização automática.

### Cliente de voz (base já integrada em PRs #11/#12)
- `client/src/{voice_proto,voice,audio}.rs`: protocolo UDP/DTLS, sessão de voz e pipeline de áudio (`cpal` + Opus 48 kHz/20 ms + `nnnoiseless`) com mute/supressão e controles na UI GTK4.
- Validações registradas na sessão de implementação: `cargo fmt --all -- --check`, `cargo test --features "gui voice audio" --lib` (8 passed), `cargo clippy --features "gui voice audio" --bin vokko-client -- -D warnings` e `cargo build --features "gui voice audio" --bin vokko-client` OK.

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

1. **P0-17**: versionar hook `post-commit` em `scripts/` para disparar `scripts/update-history.sh` após commit (validar com `core.hooksPath=scripts/`).
2. **P0-16**: gerar e validar artefatos `.deb` (Ubuntu) e MSI (Windows), conferindo dependências runtime e instalação/remoção.
3. **E2E real GUI/áudio/DTLS**: validar 2 clientes GTK4 + servidor (captura/reprodução, DTLS/UDP, aprovação/estado, mute/leave) em ambiente com áudio/dispositivo.
4. Manter `Herasmos /diff` ao final de cada entrega/commit para registrar resumo técnico no histórico externo.

## Últimas alterações

### Commit 34b61a83 — 2026-12-24 17:45:43
**Autor**: Michael.Ubuntu
**Mensagem**: :package: adiciona empacotamento deb/msi e atualiza documentação
**Arquivos modificados**: 12 arquivos

