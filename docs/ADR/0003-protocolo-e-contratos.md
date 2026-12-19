# ADR 0003 — Protocolo e Contratos

- **Status:** Aceito (Fase 0)
- **Data:** 2026-12-19
- **Versão do contrato:** `v1` (prefixo `/api/v1`)
- **Relacionado:** ADR 0002, ADR 0004

## Princípios

- Contrato versionado; mudanças incompatíveis geram `v2`.
- JSON em UTF-8 para controle; binário para voz.
- Campos desconhecidos são ignorados por clientes/servidor (forward-compatible) quando seguro.
- Horários em RFC 3339 UTC.
- IDs opacos (UUID v4) para recursos/sessões.
- Sem segredos em URLs (exceto rota de WS com token via query por limitação de browser-less WS clients; token é curto e escopo limitado — ver segurança).

## 1. Transporte de controle (REST + WS)

- Base: `https://<host>:8443/api/v1`
- WebSocket: `wss://<host>:8443/api/v1/ws?token=<session_token>`
- Content-Type: `application/json`
- Auth: `Authorization: Bearer <session_token>` (REST). WS usa `token` de query (ou header quando suportado pelo cliente).

### 1.1 Tipos comuns

```json
// ErrorResponse
{
  "error": {
    "code": "ROOM_FULL",
    "message": "A sala atingiu o limite de participantes.",
    "details": {},
    "request_id": "uuid"
  }
}
```

Códigos de erro padrão:

| HTTP | code | Quando |
|---:|---|---|
| 400 | `INVALID_REQUEST` | JSON inválido/campos ausentes/formato |
| 401 | `UNAUTHORIZED` | credencial/token ausente ou inválido |
| 403 | `FORBIDDEN` | escopo insuficiente / não é host |
| 404 | `NOT_FOUND` | recurso não existe |
| 409 | `CONFLICT` | estado inválido (já aprovado, nome em uso na sala) |
| 410 | `GONE` | convite/pedido expirado |
| 429 | `RATE_LIMITED` | excesso de tentativas |
| 503 | `NOT_READY` | servidor sem DB/sala não pronta |
| 200/4xx | `ROOM_FULL` | limite de 10 atingido (usar 409) |
| 401 | `INVALID_CREDENTIALS` | senha da sala/host inválida |
| 403 | `JOIN_DENIED` | host negou entrada |
| 403 | `JOIN_NOT_APPROVED` | participante ainda pendente |

### 1.2 Endpoints REST

#### `GET /healthz`
- Auth: não.
- 200:
```json
{ "status": "ok" }
```

#### `GET /readyz`
- Auth: não.
- 200: `{ "status": "ready" }`
- 503: `ErrorResponse` (`NOT_READY`).

#### `POST /api/v1/auth/host`
Autentica o host/admin da sala.

Request:
```json
{
  "room_name": "sala",
  "host_password": "string",
  "display_name": "Alice",
  "client_version": "0.1.0"
}
```
Regras: `display_name` 1..32 chars, sem controle; `room_name` deve corresponder à sala configurada.

Response 200:
```json
{
  "session_token": "jwt-or-opaque",
  "session_id": "uuid",
  "role": "host",
  "expires_at": "2026-12-19T12:00:00Z",
  "room": { "name": "sala", "max_participants": 10 }
}
```
Erros: 401 `INVALID_CREDENTIALS`, 429.

#### `POST /api/v1/room/join`
Solicita entrada na sala (convidado).

Request:
```json
{
  "room_name": "sala",
  "room_password": "string",
  "display_name": "Bob",
  "invite_code": "optional-string",
  "client_version": "0.1.0"
}
```
Regras: `invite_code` opcional. Se válido, join é pré-aprovado pelo host (auto-approve).

Response 200 (pendente):
```json
{
  "join_request_id": "uuid",
  "session_token": "jwt-or-opaque",
  "session_id": "uuid",
  "role": "pending",
  "status": "pending",
  "expires_at": "2026-12-19T12:05:00Z"
}
```
Response 200 (pré-aprovado por convite):
```json
{
  "join_request_id": "uuid",
  "session_token": "jwt-or-opaque",
  "session_id": "uuid",
  "role": "participant",
  "status": "approved",
  "expires_at": "2026-12-19T13:00:00Z",
  "voice": {
    "udp_port": 8444,
    "token": "voice-ephemeral-token",
    "token_expires_at": "2026-12-19T13:00:00Z",
    "codec": "opus",
    "sample_rate_hz": 48000,
    "channels": 1,
    "frame_ms": 20
  }
}
```
Erros: 401 `INVALID_CREDENTIALS`, 404/410 convite inválido/expirado, 409 `ROOM_FULL` ou `NAME_IN_USE`, 429.

#### `GET /api/v1/room`
Estado atual da sala (para cliente autorizado).

Auth: Bearer (`host` ou `participant`; `pending` recebe visão limitada).
Response 200:
```json
{
  "room": {
    "name": "sala",
    "max_participants": 10,
    "participant_count": 2,
    "participants": [
      {
        "session_id": "uuid",
        "display_name": "Alice",
        "role": "host",
        "muted": false,
        "joined_at": "2026-12-19T11:00:00Z"
      }
    ]
  }
}
```
Nota: `pending` recebe apenas `{room:{name,max_participants,participant_count}}` sem lista detalhada.

#### `GET /api/v1/room/requests`
Lista pedidos pendentes.
Auth: Bearer `host`.
Response 200:
```json
{
  "requests": [
    {
      "join_request_id": "uuid",
      "display_name": "Bob",
      "requested_at": "2026-12-19T11:01:00Z",
      "status": "pending",
      "invite_used": false
    }
  ]
}
```

#### `POST /api/v1/room/requests/{join_request_id}/approve`
Auth: Bearer `host`.
Response 200:
```json
{
  "join_request_id": "uuid",
  "status": "approved",
  "participant_session_id": "uuid"
}
```
Efeitos colaterais: promove sessão do convidado para `participant`, emite `join.approved` no WS do convidado com credencial de voz, emite `room.state`/`participant.joined`.
Erros: 404, 409 (não pendente), 409 `ROOM_FULL`.

#### `POST /api/v1/room/requests/{join_request_id}/deny`
Auth: Bearer `host`.
Request (opcional): `{ "reason": "string" }` (reason não exibida publicamente; apenas log/auditoria; max 120 chars).
Response 200: `{ "join_request_id": "uuid", "status": "denied" }`
Efeito: emite `join.denied` ao convidado; invalida sessão pendente.

#### `POST /api/v1/room/invites`
Cria convite (pré-aprovação do host).
Auth: Bearer `host`.
Request:
```json
{
  "expires_in_seconds": 900,
  "max_uses": 1,
  "note": "opcional"
}
```
Defaults: `expires_in_seconds=900`, `max_uses=1`. Limites: 60..3600, max_uses 1..10.
Response 201:
```json
{
  "invite": {
    "invite_id": "uuid",
    "invite_code": "INV-XXXXXXXX",
    "expires_at": "2026-12-19T11:15:00Z",
    "max_uses": 1,
    "uses": 0
  }
}
```

#### `POST /api/v1/room/leave`
Auth: Bearer `host` ou `participant`.
Response 204. Efeito: remove da sala, emite `participant.left`, revoga credencial de voz.

#### `POST /api/v1/room/kick`
Auth: Bearer `host`.
Request: `{ "session_id": "uuid" }`
Response 204. Não permite kick do próprio host. Emite `participant.kicked` ao alvo e `participant.left` à sala.

## 2. Eventos WebSocket

Conexão: `wss://<host>:8443/api/v1/ws?token=<session_token>`

### Envelope

```json
{
  "v": 1,
  "type": "room.state",
  "event_id": "uuid",
  "ts": "2026-12-19T11:00:00Z",
  "payload": {}
}
```

### Regras
- Cliente deve tratar tipos desconhecidos ignorando o evento.
- Servidor envia `ping` lógico por WS (opcional) ou usa ping/pong de frame WS a cada 15s; cliente responde pong.
- Mensagens do cliente -> servidor (MVP mínimo):

| type | payload | quem |
|---|---|---|
| `client.hello` | `{ "client_version": "0.1.0", "capabilities": ["audio","rnnoise"] }` | todos |
| `client.mute` | `{ "muted": true }` | host/participant |
| `client.pong` | `{ "nonce": "string" }` | todos |

### Eventos servidor -> cliente

#### `welcome`
```json
{ "v":1,"type":"welcome","event_id":"uuid","ts":"...","payload":{
  "session_id":"uuid","role":"participant","room_name":"sala"
}}
```

#### `room.state` (snapshot completo; enviado ao entrar e após mudanças relevantes)
```json
{ "v":1,"type":"room.state","event_id":"uuid","ts":"...","payload":{
  "room":{"name":"sala","max_participants":10},
  "participants":[
    {"session_id":"uuid","display_name":"Alice","role":"host","muted":false}
  ],
  "pending_count": 1
}}
```
`pending_count` só é enviado ao host.

#### `join.pending`
Para o convidado que aguarda.
```json
{ "v":1,"type":"join.pending","event_id":"uuid","ts":"...","payload":{
  "join_request_id":"uuid","status":"pending"
}}
```

#### `join.requested` (somente host)
```json
{ "v":1,"type":"join.requested","event_id":"uuid","ts":"...","payload":{
  "join_request_id":"uuid","display_name":"Bob","requested_at":"..."
}}
```

#### `join.approved` (ao convidado)
```json
{ "v":1,"type":"join.approved","event_id":"uuid","ts":"...","payload":{
  "join_request_id":"uuid","session_id":"uuid","role":"participant",
  "voice":{
    "udp_port":8444,
    "token":"voice-ephemeral-token",
    "token_expires_at":"...",
    "codec":"opus","sample_rate_hz":48000,"channels":1,"frame_ms":20
  }
}}
```

#### `join.denied` (ao convidado)
```json
{ "v":1,"type":"join.denied","event_id":"uuid","ts":"...","payload":{
  "join_request_id":"uuid","status":"denied"
}}
```

#### `participant.joined` / `participant.left`
```json
{ "v":1,"type":"participant.joined","event_id":"uuid","ts":"...","payload":{
  "participant":{"session_id":"uuid","display_name":"Bob","role":"participant","muted":false}
}}
```

#### `participant.updated`
```json
{ "v":1,"type":"participant.updated","event_id":"uuid","ts":"...","payload":{
  "session_id":"uuid","muted":true
}}
```

#### `participant.kicked` (ao alvo)
```json
{ "v":1,"type":"participant.kicked","event_id":"uuid","ts":"...","payload":{
  "reason":"removed_by_host"
}}
```

#### `error`
```json
{ "v":1,"type":"error","event_id":"uuid","ts":"...","payload":{
  "code":"UNAUTHORIZED","message":"Token expirado."
}}
```

## 3. Protocolo de voz (UDP/DTLS, binário)

### 3.1 Transporte
- UDP porta `8444` (default).
- **DTLS 1.2 obrigatório** (decisão: DTLS escolhido por encaixe direto em datagramas e maturidade; QUIC datagrams descartado no MVP por complexidade de integração no prazo).
- O cliente valida o certificado do servidor (CA configurada ou fingerprint pin configurado pelo operador/usuário — mecanismo de confiança configurável; ver incógnita no ADR 0001).
- Após handshake DTLS, todos os pacotes de voz são enviados dentro do canal DTLS.

### 3.2 Autenticação do canal de voz
- O primeiro pacote após DTLS deve ser `VOICE_AUTH` com token efêmero recebido no `join.approved`/resposta de join aprovado.
- Servidor associa o endereço/sessão DTLS ao `session_id` autorizado.
- Token de voz expira; reautenticação exige novo token via controle (rejoin/refresh — refresh fora do MVP, usar rejoin).

### 3.3 Formato de pacote (dentro do DTLS)

Todos os campos multi-byte em big-endian.

```text
Offset  Tam  Campo
0       1    version        = 0x01
1       1    packet_type    = 0x01 AUDIO | 0x02 KEEPALIVE | 0x03 AUTH | 0x04 AUTH_OK | 0x05 AUTH_ERR
2       2    flags          uint16 (bit0=muted, bit1=rnnoise_enabled, bit2=vad_active; demais 0)
4       4    sequence       uint32 (por remetente, monotônico, wrap permitido)
8       16   sender_id      UUID bytes (session_id; zero em AUTH do cliente antes de bind, se preferir)
24      8    timestamp_us   uint64 (monotônico local do remetente, microssegundos)
32      2    payload_len    uint16
34      N    payload        (ver por tipo)
```

Tamanho do header: 34 bytes.

Tipos de payload:
- `AUDIO (0x01)`: payload = frame Opus bruto (um frame de 20 ms). `payload_len` típico 20–120 bytes.
- `KEEPALIVE (0x02)`: `payload_len=0`.
- `AUTH (0x03)`: payload = JSON UTF-8 `{"token":"<voice_token>","session_id":"<uuid>"}` (enviado apenas dentro do DTLS). Max 512 bytes.
- `AUTH_OK (0x04)`: payload vazio.
- `AUTH_ERR (0x05)`: payload JSON `{"code":"UNAUTHORIZED","message":"..."}`.

Regras:
- Pacotes com `version` desconhecida são descartados.
- Pacotes maiores que 1500 bytes são descartados.
- Servidor só faz relay de `AUDIO`/`KEEPALIVE` de sessões autenticadas e participantes aprovados.
- Servidor reescreve/valida `sender_id` para evitar spoofing (fonte de verdade = sessão DTLS autenticada).
- Clientes descartam pacotes de si mesmos e de sessões desconhecidas.
- Sem retransmissão (voz em tempo real). Perda de pacote é aceitável.

### 3.4 Parâmetros de áudio (default)

| Parâmetro | Valor |
|---|---|
| Codec | Opus |
| Sample rate | 48000 Hz |
| Canais | 1 (mono) |
| Frame | 20 ms (960 samples) |
| Bitrate | 24000 bps (faixa 16000–32000) |
| Application | VOIP |
| Complexity | 8 (cliente; ajustável) |
| DTX | desligado no MVP (simplifica presença de áudio) |
| FEC inband | desligado no MVP |
| RNNoise | antes do encode, toggle do usuário (default on) |

## 4. Autenticação e autorização

### Modelo
- **Sala única** configurada no servidor: `room_name` + `room_password`.
- **Host**: autentica com `host_password` (separada da senha da sala). Papel `host`.
- **Convidado**: conhece `room_name` + `room_password`; cria pedido pendente; só vira `participant` após aprovação do host ou via convite válido.
- **Convite**: token emitido pelo host, de uso limitado e expirável; representa pré-aprovação.

### Tokens de sessão (controle)
- Opacos ou JWT assinados pelo servidor (HS256 com segredo local de config). Decisão de formato: **JWT assinado HS256** no MVP (stateless para validação; revogação por lista em memória/DB para logout/kick).
- Claims mínimas: `sub` (session_id), `role` (`host|pending|participant`), `room`, `name`, `exp`, `iat`, `jti`.
- TTL: host/participant 8h; pending 5 min.

### Token de voz
- Opaco, aleatório (>= 128 bits), armazenado no servidor com associação a `session_id`, expiração igual à sessão.
- Enviado apenas dentro do DTLS.

### Matriz de autorização

| Ação | host | participant | pending |
|---|:---:|:---:|:---:|
| Ver estado da sala completo | sim | sim | não (limitado) |
| Listar pedidos pendentes | sim | não | não |
| Aprovar/negar pedido | sim | não | não |
| Criar convite | sim | não | não |
| Enviar/receber voz | sim | sim | não |
| Mute próprio | sim | sim | não |
| Kick | sim | não | não |
| Leave | sim | sim | sim (cancela pedido) |

## 5. Versionamento e compatibilidade

- URL: `/api/v1`.
- WS envelope: campo `v` (inteiro, atual `1`).
- Pacote de voz: `version` byte (`0x01`).
- Cliente envia `client_version` (SemVer) no login/join/hello; servidor pode logar/alertar, mas não bloqueia por versão no MVP (a menos que incompatível de protocolo).
- Mudanças aditivas (novos campos/eventos) são compatíveis em `v1`.

## 6. Limites e proteção

- `display_name`: 1..32 caracteres Unicode (trim), sem quebras de linha.
- `note` convite: 0..120 chars.
- Rate limit login/join: 10 tentativas/min por IP (default; configurável).
- Máx. 10 participantes ativos (host + aprovados). Pedidos pendentes não contam como participantes de voz, mas têm limite (ex.: 20 pendentes) para evitar abuso.
- Tamanho máximo WS message: 16 KB.
- Tamanho máximo pacote voz: 1500 bytes.

## 7. Incógnitas / notas

- Refresh de token de voz/sessão não está no MVP; sessão longa pode exigir reconexão (8h é aceitável).
- Mecanismo de pinning de certificado no cliente Rust (UX) será detalhado na implementação; contrato prevê campo de configuração de CA/fingerprint no cliente.
- DTX/FEC podem ser habilitados pós-MVP conforme testes de rede.
