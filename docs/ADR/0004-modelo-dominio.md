# ADR 0004 — Modelo de Domínio

- **Status:** Aceito (Fase 0)
- **Data:** 2026-12-19
- **Relacionado:** ADR 0001, ADR 0002, ADR 0003

## Visão geral

O domínio é pequeno e intencionalmente enxuto: uma **sala única** auto-hospedada, com **host** (admin) e **convidados** que precisam de aprovação para participar. O estado operacional em tempo real vive em memória no servidor; o PostgreSQL persiste dados necessários para auditoria mínima, convites e controle de sessões.

## Entidades

### 1. Room (configuração/runtime)

Representa a sala única do servidor. Configurada por ambiente/arquivo; não é multi-tenant.

| Campo | Tipo | Descrição |
|---|---|---|
| `name` | string | Nome da sala (identificador humano) |
| `password_hash` | string (Argon2id) | Hash da senha da sala (derivado de config) |
| `host_password_hash` | string (Argon2id) | Hash da senha do host |
| `max_participants` | int | Default 10 |
| `created_at` | timestamp | Início do processo/runtime |

Notas:
- Não há CRUD de salas no MVP.
- Senhas em texto só existem na origem de configuração; em runtime armazenar apenas hash.

### 2. ParticipantSession

Sessão autenticada de um cliente conectado.

| Campo | Tipo | Descrição |
|---|---|---|
| `session_id` | UUID | Identificador da sessão |
| `room_name` | string | Sala associada |
| `display_name` | string | Nome exibido (1..32) |
| `role` | enum | `host` \| `pending` \| `participant` |
| `status` | enum | `active` \| `pending_approval` \| `denied` \| `left` \| `kicked` \| `expired` |
| `client_version` | string | Versão reportada |
| `created_at` | timestamp | Criação |
| `expires_at` | timestamp | Expiração |
| `revoked_at` | timestamp? | Revogação |
| `last_seen_at` | timestamp | Última atividade |

Persistência: tabela `sessions` (auditoria/controle de revogação). Estado ativo também em memória.

### 3. JoinRequest

Pedido de entrada de um convidado.

| Campo | Tipo | Descrição |
|---|---|---|
| `join_request_id` | UUID | Identificador |
| `session_id` | UUID | Sessão pendente associada |
| `room_name` | string | Sala |
| `display_name` | string | Nome solicitado |
| `status` | enum | `pending` \| `approved` \| `denied` \| `cancelled` \| `expired` |
| `invite_id` | UUID? | Convite usado (se houver) |
| `requested_at` | timestamp | Criação |
| `decided_at` | timestamp? | Aprovação/negação |
| `decided_by_session_id` | UUID? | Host que decidiu |

Persistência: tabela `join_requests`.

### 4. Invite

Convite emitido pelo host (pré-aprovação).

| Campo | Tipo | Descrição |
|---|---|---|
| `invite_id` | UUID | Identificador interno |
| `code_hash` | string | Hash do código do convite (código em claro só retornado na criação) |
| `room_name` | string | Sala |
| `created_by_session_id` | UUID | Host criador |
| `created_at` | timestamp | Criação |
| `expires_at` | timestamp | Expiração |
| `max_uses` | int | Limite de usos |
| `uses_count` | int | Usos realizados |
| `revoked_at` | timestamp? | Revogação opcional |
| `note` | string? | Nota operacional |

Persistência: tabela `invites`. O código em claro (`INV-XXXXXXXX`) não é armazenado; apenas hash.

### 5. VoiceCredential

Credencial efêmera para autenticar o canal UDP/DTLS de voz.

| Campo | Tipo | Descrição |
|---|---|---|
| `voice_token_hash` | string | Hash do token |
| `session_id` | UUID | Sessão dona |
| `expires_at` | timestamp | Expiração |
| `bound_addr` | string? | Endereço UDP vinculado após AUTH |

Persistência: preferencialmente em memória (efêmero). Pode ser refletido em DB apenas se necessário para restart resiliente (MVP: memória é suficiente; perda em restart exige reconexão).

### 6. AuditEvent

Registro mínimo de auditoria.

| Campo | Tipo | Descrição |
|---|---|---|
| `audit_event_id` | UUID | ID |
| `ts` | timestamp | Momento |
| `event_type` | string | ex.: `host.login`, `join.requested`, `join.approved`, `join.denied`, `invite.created`, `participant.left`, `participant.kicked` |
| `actor_session_id` | UUID? | Quem executou |
| `target_session_id` | UUID? | Alvo |
| `metadata` | jsonb | Dados não sensíveis (sem senhas/tokens) |

Persistência: tabela `audit_events`.

## Estados

### JoinRequest.status

```text
                 +-----------+
                 |  pending  |
                 +-----+-----+
        +--------------+--------------+----------------+
        |              |              |                |
        v              v              v                v
   +---------+   +----------+   +-----------+   +-----------+
   |approved |   | denied   |   | cancelled |   | expired   |
   +---------+   +----------+   +-----------+   +-----------+
```

- `pending -> approved`: host aprovou ou convite válido pré-aprovou.
- `pending -> denied`: host negou.
- `pending -> cancelled`: convidado desconectou/cancelou.
- `pending -> expired`: TTL (5 min) esgotado.

### ParticipantSession.status/role

```text
[host login] ------------------------------> active (role=host)
[join request] -> pending_approval (role=pending) -> active (role=participant)  [approved]
                                                  -> denied                       [denied]
                                                  -> cancelled/expired           [timeout/disconnect]
active (role=participant) -> left   [leave/disconnect]
active (role=participant) -> kicked [host kick]
active (*)                -> expired [token TTL]
```

Invariantes:
- Só existe 1 sessão `host` ativa por vez no MVP (assunção operacional; se host reconectar, nova sessão host invalida a anterior — a definir na implementação, marcado como detalhe).
- Máximo 10 sessões ativas com capacidade de voz (`host` + `participant`) simultâneas.
- Sessão `pending` não recebe credencial de voz.
- Sessão `kicked`/`denied`/`expired` tem tokens revogados.

## Fluxos

### Fluxo A — Host entra

1. Cliente envia `POST /auth/host` com `room_name`, `host_password`, `display_name`.
2. Servidor valida credenciais e limite.
3. Servidor cria `ParticipantSession(role=host, status=active)`, emite JWT.
4. Cliente abre WS e recebe `welcome` + `room.state`.
5. Auditoria: `host.login`.

### Fluxo B — Convidado pede entrada (sem convite)

1. Cliente envia `POST /room/join` com `room_name`, `room_password`, `display_name`.
2. Servidor valida senha da sala e nome disponível.
3. Servidor cria sessão `pending` + `JoinRequest(pending)`.
4. Cliente abre WS com token pending; recebe `join.pending`.
5. Host recebe `join.requested`.
6. Host aprova (`POST /requests/{id}/approve`) ou nega (`deny`).
7. Aprovação: sessão vira `participant/active`, servidor emite credencial de voz no WS (`join.approved`), atualiza sala.
8. Negação: servidor emite `join.denied`, revoga sessão pending.
9. Auditoria: `join.requested`, `join.approved|join.denied`.

### Fluxo C — Convidado entra com convite

1. Host cria convite (`POST /room/invites`) -> recebe `invite_code`.
2. Convidado envia `POST /room/join` com `room_name`, `room_password`, `invite_code`.
3. Servidor valida senha da sala + convite (hash, expiração, usos, não revogado).
4. Se válido e há vaga: cria sessão já `participant/active`, marca uso do convite, cria `JoinRequest(approved, invite_id=...)`.
5. Resposta já inclui credencial de voz; cliente abre WS e entra na sala.
6. Auditoria: `invite.created`, `join.approved` (com `invite_used=true`).

### Fluxo D — Voz (pós-aprovação)

1. Cliente recebe `voice.token` + porta UDP.
2. Cliente abre DTLS para `server:8444`.
3. Cliente envia pacote `AUTH` com token.
4. Servidor valida token/sessão/estado e responde `AUTH_OK`.
5. Cliente envia pacotes `AUDIO` Opus (20 ms). Servidor faz relay para outros participantes ativos.
6. Ao sair/kick/expirar: servidor invalida credencial de voz e ignora pacotes.

### Fluxo E — Saída / desconexão

1. Cliente chama `POST /room/leave` ou WS fecha.
2. Servidor marca sessão `left`, remove da sala ativa, revoga credencial de voz.
3. Emite `participant.left`.
4. Se host sair: MVP adota a regra "manter participantes aprovados; novos joins aguardam host" (ver incógnita abaixo).

## Modelo de dados PostgreSQL (mínimo)

Tabelas planejadas (campos detalhados na migração; aqui é o contrato lógico):

- `sessions`
  - `session_id uuid pk`, `room_name text`, `display_name text`, `role text`, `status text`, `client_version text`, `created_at timestamptz`, `expires_at timestamptz`, `revoked_at timestamptz null`, `last_seen_at timestamptz`
- `join_requests`
  - `join_request_id uuid pk`, `session_id uuid fk`, `room_name text`, `display_name text`, `status text`, `invite_id uuid null`, `requested_at timestamptz`, `decided_at timestamptz null`, `decided_by_session_id uuid null`
- `invites`
  - `invite_id uuid pk`, `code_hash text unique`, `room_name text`, `created_by_session_id uuid`, `created_at timestamptz`, `expires_at timestamptz`, `max_uses int`, `uses_count int`, `revoked_at timestamptz null`, `note text null`
- `audit_events`
  - `audit_event_id uuid pk`, `ts timestamptz`, `event_type text`, `actor_session_id uuid null`, `target_session_id uuid null`, `metadata jsonb`

Índices mínimos:
- `sessions(status, expires_at)`
- `join_requests(status, requested_at)`
- `invites(code_hash)` unique
- `invites(expires_at)`
- `audit_events(ts desc)`

## Regras de negócio

- RN-01: máximo 10 participantes com voz ativa (host + participant).
- RN-02: nome de exibição deve ser único entre sessões ativas na sala (case-insensitive, trim).
- RN-03: senha da sala e senha do host são distintas.
- RN-04: convite não dispensa senha da sala (reduz risco de vazamento de link); convite dispensa aprovação manual.
- RN-05: toda aprovação/negação é registrada em auditoria.
- RN-06: tokens/segredos nunca são persistidos em claro.
- RN-07: pendências expiram automaticamente.
- RN-08: kick revoga sessão e credencial de voz imediatamente.

## Incógnitas de domínio

- Política exata quando host desconecta (manter sala vs. encerrar). MVP adota "manter participantes aprovados; novos joins aguardam host".
- Se `display_name` pode ser reutilizado após saída (assumir: sim, após leave/kick/expiração).
- Persistência de "sala" como entidade no DB é desnecessária no MVP (sala vem de config).
