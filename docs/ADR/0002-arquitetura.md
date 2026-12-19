# ADR 0002 — Arquitetura

- **Status:** Aceito (Fase 0)
- **Data:** 2026-12-19
- **Relacionado:** ADR 0001, ADR 0003, ADR 0004

## Decisão

Adotar arquitetura cliente-servidor self-hosted com:

- **Servidor:** Go (binário único) + PostgreSQL.
- **Cliente:** Rust + GTK4, com `cpal` (áudio I/O), `opus` (codec) e `nnnoiseless`/binding RNNoise (supressão de ruído).
- **Controle:** HTTPS + WebSocket (TLS) para autenticação, sinalização e estado da sala.
- **Voz:** UDP + DTLS 1.2 para transporte de mídia Opus criptografada em trânsito.
- **Empacotamento:** `.deb` (Ubuntu) e **MSI** (Windows). GTK4 em **Linux e Windows**.
- **Screen share:** fora do MVP (stretch).

## Topologia

```text
[Cliente GTK4/Rust] --HTTPS/WSS (TLS, TCP :8443)--> [Servidor Go binário único] ---> [PostgreSQL :5432]
[Cliente GTK4/Rust] --UDP/DTLS (voz, UDP :8444)---> [Servidor Go binário único]
        ^                                                     |
        |------------------- relay Opus -----------------------|
```

- Um único servidor hospeda uma única sala lógica.
- O servidor mantém o estado em tempo real da sala em memória (fonte de verdade operacional) e usa PostgreSQL para persistência durável (configuração de runtime não secreta, convites, sessões/auditoria mínima).
- O servidor **encaminha (relay)** pacotes de voz Opus entre participantes autorizados; não decodifica, não mixa, não transcodifica.

## Componentes

### Servidor (Go)
- `cmd/server`: bootstrap, config, TLS, lifecycle.
- `internal/config`: carga/validação de env/arquivo.
- `internal/httpapi`: REST `/api/v1` (login host, join request, approve/deny, invite, health).
- `internal/ws`: hub de eventos, presença, broadcast de estado.
- `internal/room`: máquina de estado da sala (única), regras de admissão, limite de 10.
- `internal/auth`: tokens de sessão (assinados), escopos (`host`, `pending`, `participant`), validação.
- `internal/voice`: listener UDP/DTLS, autenticação de pacote por sessão, relay por sala.
- `internal/store` (PostgreSQL): repositórios para convites/sessões/registro de auditoria.
- `migrations/`: SQL versionado.

### Cliente (Rust + GTK4)
- `ui/` (GTK4): telas de conexão, espera, sala, painel host, controles de áudio.
- `net/control/`: cliente HTTPS + WSS, reconexão com backoff.
- `net/voice/`: transporte UDP/DTLS, envio/recebimento de pacotes.
- `audio/capture/`: `cpal` input, pipeline RNNoise (toggle), VAD/PTT opcional, encode Opus.
- `audio/playback/`: jitter buffer simples, decode Opus, mixagem local, `cpal` output.
- `state/`: store de estado da UI (participantes, sessão, status de conexão).
- `packaging/`: metadados `.deb` e MSI (WiX Toolset).

### Banco de dados (PostgreSQL)
- Uso mínimo e pragmático (não é source of truth do áudio):
  - `sessions` (sessões emitidas, escopo, expiração, revogação).
  - `join_requests` (histórico/estado de pedidos).
  - `invites` (tokens de convite, expiração, uso).
  - `audit_events` (eventos relevantes: login, approve, deny, kick/leave).

## Fluxos principais

1. **Host entra:** `POST /api/v1/auth/host` -> recebe token `host` -> abre WSS -> cria/assume controle da sala.
2. **Convidado pede entrada:** `POST /api/v1/room/join` -> recebe token `pending` + `join_request_id` -> abre WSS -> aguarda.
3. **Host aprova/nega:** `POST /api/v1/room/requests/{id}/approve|deny` -> servidor emite evento WS; em aprovação gera token `participant` + credencial de voz.
4. **Convite:** host cria `POST /api/v1/room/invites` -> recebe código; convidado usa código no join -> pré-aprovado (entrada direta, ainda sujeita a limite/senha da sala).
5. **Voz:** cliente autorizado estabelece DTLS no UDP :8444, faz handshake lógico (token de voz), envia quadros Opus; servidor relay para os demais.

## Defaults técnicos concretos

| Item | Default |
|---|---|
| Porta controle (HTTPS/WSS) | TCP `8443` |
| Porta voz (DTLS/UDP) | UDP `8444` |
| Bind | `0.0.0.0` (configurável) |
| Máx. participantes | `10` (inclui host) |
| Codec | Opus, mono, 48 kHz, 20 ms (960 samples/frame) |
| Bitrate Opus | `24 kbps` (configurável 16–32 kbps), modo VOIP, FEC desativado no MVP (incógnita de rede) |
| Tamanho alvo de payload Opus | ~60 bytes/frame (varia) |
| RNNoise | ligado por padrão no cliente; toggle no UI |
| VAD/PTT | PTT opcional; VAD simples opcional (threshold configurável); padrão = transmissão contínua com RNNoise |
| Jitter buffer cliente | adaptativo simples 40–100 ms (alvo inicial 60 ms) |
| TLS controle | TLS 1.2+ (preferir 1.3), cert PEM configurável |
| Voz em trânsito | DTLS 1.2 sobre UDP, certificado do servidor; canal autenticado por token de voz efêmero |
| Timeout sessão pendente | 5 minutos |
| Timeout convite | 15 minutos (uso único por padrão) |
| Ping/keepalive WS | 15 s |
| Keepalive voz | 5 s sem áudio |
| DB | PostgreSQL 16+ (compatível 14+) |

## Trade-offs

### Positivos
- **Go no servidor:** binário único estático, boa concorrência para WS/UDP, ecossistema maduro para TLS/DTLS.
- **Rust no cliente:** desempenho/segurança de memória para áudio em tempo real; bom ecossistema (`cpal`, `opus`, `nnnoiseless`).
- **GTK4 em Linux e Windows:** uma base de UI (decisão confirmada), alinhada ao pedido; evita duas UIs nativas.
- **Relay sem mixagem:** implementação muito mais simples e previsível em 2 semanas; CPU baixa no servidor para 10 usuários.
- **PostgreSQL:** robusto para sessões/convites/auditoria; migrações claras.
- **DTLS para voz:** criptografia em trânsito padrão para datagramas, sem reinventar crypto.

### Custos / riscos
- **GTK4 no Windows:** empacotamento/runtime mais trabalhoso que WinUI/WPF; mitigado com MSI que inclui runtime necessário.
- **Relay (sem mixagem):** cada cliente recebe até 9 fluxos; para 10 pessoas é aceitável, mas aumenta banda/CPU do cliente. Aceitável no MVP.
- **DTLS + UDP sem ICE/STUN/TURN:** falha em NAT simétrico/restritivo. Risco aceito (documentado).
- **Sem E2E de mídia:** servidor termina DTLS (pode ver áudio). Coerente com self-hosted e prazo.
- **PostgreSQL adiciona dependência operacional:** mitigado com docker-compose de dev e documentação; o binário do servidor continua único.

## Alternativas consideradas

- **WebRTC completo:** resolveria NAT/mídia, mas aumenta complexidade e dependências; arriscado para 2 semanas com cliente GTK nativo.
- **QUIC datagrams:** moderno, mas integração Go/Rust e autenticação de datagrama exigiriam mais tempo; DTLS é mais direto para "voz criptografada em trânsito".
- **Mixagem no servidor:** reduz banda do cliente, mas exige decode/mix/encode por participante e sincronização; fora do prazo.
- **SQLite:** simplificaria deploy, mas a decisão confirmada é PostgreSQL.

## Segurança (resumo arquitetural)

- TLS obrigatório no controle; DTLS obrigatório na voz.
- Senhas nunca em log; hash seguro no armazenamento (Argon2id para segredos persistidos; comparação em tempo constante).
- Tokens de sessão curtos, escopados e revogáveis.
- Rate limit básico em endpoints de login/join.
- Validação de entrada em todos os contratos.
- Princípio do menor privilégio para o processo/DB.

## Observabilidade mínima

- Logs estruturados (JSON) no servidor com `request_id`/`session_id` (sem segredos).
- `/healthz` (liveness) e `/readyz` (DB + sockets).
- Contadores básicos em log/memória: conexões ativas, joins negados, pacotes de voz descartados.

## Decisões em aberto (não bloqueiam Fase 0)

- Biblioteca DTLS específica em Go/Rust (a validar na implementação; ex.: `pion/dtls` em Go, crate `dtls`/`openssl`/`webrtc-dtls` em Rust) — escolher a mais estável para o target.
- Estratégia exata de confiança do cert autoassinado no cliente (pin por fingerprint no primeiro uso vs. arquivo CA configurado). Padrão recomendado: aceitar CA/cert configurado; pinning opcional.
