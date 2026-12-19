# Plano de Execução — MVP Sala de Voz

- **Período:** 2 semanas (10 dias úteis)
- **Data base:** 2026-12-19
- **Premissa:** 1 desenvolvedor orquestrado por subagentes; MVP primeiro, stretch somente após MVP estável.
- **Regra Git:** nada direto na `main`. Cada entrega relevante = branch + commit com gitmoji + PR para review. Sem commit/push sem autorização explícita do fluxo aprovado.

## Estratégia de entrega

- **Vertical slices** curtas: controle + admissão antes de voz ponta-a-ponta; voz ponta-a-ponta antes de polimento/empacotamento.
- **Critério de corte:** se atrasar, cortar VAD/PTT refinado e qualquer item stretch; preservar fluxo host->aprovação->voz.
- **Definition of Done (geral):** build passa, testes relevantes passam, sem segredos, docs atualizadas, smoke manual registrado no PR.

## Convenção de branches / PRs

| Tipo | Branch | Commit gitmoji (exemplo) | PR |
|---|---|---|---|
| Docs/ADR | `docs/fase-0-planejamento` | `:memo: adiciona ADRs e plano do MVP` | PR para `main` |
| Bootstrap servidor | `feat/server-bootstrap` | `:tada: bootstrap do servidor Go` | PR |
| DB/migrations | `feat/db-schema` | `:card_file_box: adiciona schema inicial` | PR |
| Auth/admissão | `feat/room-admission` | `:sparkles: implementa fluxo de admissão da sala` | PR |
| Voz servidor | `feat/voice-relay` | `:sparkles: adiciona relay de voz DTLS/UDP` | PR |
| Cliente base | `feat/client-gtk-bootstrap` | `:tada: bootstrap do cliente Rust GTK4` | PR |
| Áudio cliente | `feat/client-audio` | `:sparkles: implementa captura Opus e reprodução` | PR |
| UI admissão | `feat/client-admission-ui` | `:sparkles: adiciona UI de admissão e sala` | PR |
| Empacotamento | `chore/packaging` | `:package: adiciona empacotamento deb e msi` | PR |
| Hardening/testes | `fix/hardening` | `:lock: hardening e testes` | PR |

## Milestones

### Semana 1 — Fundamentos e fluxo de controle
- Dia 1-2: ADRs/docs, bootstrap Go, config, health/readiness.
- Dia 2-3: schema PostgreSQL + migrações + repositórios.
- Dia 3-5: auth host, join request, WS, aprovação/negação, convites, limite 10.
- Dia 5: cliente GTK4 bootstrap (conexão + tela de login/join + estado WS).
**Saída:** host aprova convidado pelo fluxo real (sem voz ainda ou voz parcial), contratos validados.

### Semana 2 — Voz, empacote e hardening
- Dia 6-7: voz no servidor (DTLS/UDP, AUTH, relay) + voz no cliente (capture/encode/send/receive/decode/play).
- Dia 8: RNNoise toggle, mute, estados de UI, erros/reconexão.
- Dia 9: testes, hardening de segurança, revisão, docs de deploy.
- Dia 10: empacotamento `.deb` + MSI, smoke final, checklist de release.
**Saída:** MVP self-hosted + clientes Linux/Windows empacotados.

## Backlog priorizado

### P0 — MVP (bloqueadores)

| ID | Item | Dependência | Critério de aceite |
|---|---|---|---|
| P0-01 | ADRs + plano + README | nenhuma | Arquivos presentes, coerentes, sem segredos |
| P0-02 | Bootstrap servidor Go (config, TLS, `/healthz`, `/readyz`) | P0-01 | Servidor inicia localmente com config de exemplo; health responde |
| P0-03 | PostgreSQL schema + migrações | P0-02 | Migrações sobem/descem; tabelas sessions/join_requests/invites/audit_events |
| P0-04 | Auth host + sessão JWT | P0-03 | Host autentica com credenciais válidas; inválidas retornam erro |
| P0-05 | Join request + pending + WS | P0-04 | Convidado cria pedido; host recebe evento; estado pending visível |
| P0-06 | Approve/deny + limite 10 + nome único | P0-05 | Aprovação promove; negação bloqueia; 11º recusado; nome duplicado recusado |
| P0-07 | Convites (criar/usar/expirar/uso único) | P0-05 | Convite válido permite entrada pré-aprovada; expirado/uso excedido falha |
| P0-08 | Relay de voz DTLS/UDP no servidor | P0-04 | Dois clientes autenticados trocam pacotes relayados (teste integrado) |
| P0-09 | Cliente GTK4 bootstrap (Linux) | P0-01 | App abre, configura servidor, navega telas básicas |
| P0-10 | Cliente controle (REST+WS) | P0-05,P0-09 | Host/convidado realizam fluxo de admissão pelo cliente |
| P0-11 | Áudio cliente (cpal+Opus+DTLS) | P0-08,P0-09 | Dois clientes trocam áudio audível em LAN |
| P0-12 | RNNoise toggle + mute + indicador | P0-11 | Toggle on/off afeta pipeline; mute impede envio; UI reflete estado |
| P0-13 | Hardening segurança básico | P0-06,P0-07,P0-08 | Rate limit, validação, sem segredos/logs sensíveis, tokens revogados |
| P0-14 | Testes críticos + smoke manual | P0-06,P0-08,P0-11 | Testes passam; checklist manual registrado |
| P0-15 | Empacotamento `.deb` (Ubuntu) | P0-11 | Pacote instala e executa cliente no Ubuntu alvo |
| P0-16 | Empacotamento MSI (Windows) | P0-11 | MSI instala e executa cliente no Windows alvo |
| P0-17 | Docs de deploy/operação | P0-15,P0-16 | README/runbook com portas, TLS, config, limitações |

### P1 — Se couber
- PTT opcional, VAD simples, reconnect automático, pinning de cert no cliente, logs de diagnóstico.

### P2 — Stretch (somente após MVP estável)
- P2-01 Compartilhamento de tela (Linux) — captura/transmissão/visualização.
- P2-02 Compartilhamento de tela (Windows).
- P2-03 Adaptação simples de bitrate.

## Distribuição por subagente

| Subagente | Responsabilidade principal | Entregas | PR(s) |
|---|---|---|---|
| `architect` | Contratos/ADRs, decisões, coordenação, gates | ADRs, plano, revisão de aderência | `docs/fase-0-planejamento` |
| `database-architect` | Schema, migrações, índices, constraints | `migrations/`, modelo lógico | `feat/db-schema` |
| `backend-engineer` | API REST/WS, auth, sala, relay DTLS/UDP, config | `server/` | `feat/server-bootstrap`, `feat/room-admission`, `feat/voice-relay` |
| `frontend-engineer` | Cliente GTK4, áudio cpal/Opus/RNNoise, integração | `client/` | `feat/client-gtk-bootstrap`, `feat/client-admission-ui`, `feat/client-audio` |
| `ui-ux-designer` | Fluxos, estados, tokens Adwaita, microcopy pt-BR, acessibilidade | `docs/ui/` | `docs/ui-spec` |
| `security-engineer` | Threat model, authz, rate limit, TLS/DTLS, logs/segredos, review | checklist + `fix/hardening` | review + PR hardening |
| `qa-engineer` | Matriz de testes, smoke Linux/Windows, evidências | `docs/qa/` | evidências nos PRs / `test/mvp-smoke` |
| `code-reviewer` | Gate por PR (corretude, segurança, contrato, testes) | aprovação/mudanças | em todos os PRs |

## Sequenciamento

```text
P0-01 (ADRs)
  -> P0-02 (server bootstrap) -> P0-03 (DB) -> P0-04 (auth) -> P0-05 (join/ws) -> P0-06 (approve/limit)
                                                       |                 -> P0-07 (invites)
                                                       -> P0-08 (voice relay)
  -> P0-09 (client bootstrap) -> P0-10 (client control) -> P0-11 (client audio) -> P0-12 (RNNoise/mute)
P0-06/P0-08/P0-11 -> P0-13 (hardening) -> P0-14 (QA) -> P0-15/P0-16 (packaging) -> P0-17 (docs)
P2-* somente após P0-17 validado
```

## Riscos e mitigação

| Risco | Impacto | Mitigação |
|---|---|---|
| GTK4 no Windows difícil de empacotar | Alto | Spike de MSI cedo (semana 2); fallback zip portátil só com aprovação |
| Interop DTLS/áudio Go-Rust | Alto | Fixar libs no início do P0-08; teste loopback antes da UI |
| NAT/UDP bloqueado | Médio | Documentar portas; exigir UDP acessível; sem ICE no MVP |
| Atraso no áudio | Alto | Cortar P1/stretch; relay simples sem jitter avançado |
| MSI não assinado | Baixo | Gerar MSI não assinado; documentar SmartScreen |

## Checklist de encerramento do MVP

- [ ] ADRs 0001-0004 mergeados.
- [ ] Servidor sobe com config de exemplo e TLS.
- [ ] Host autentica e aprova convidado.
- [ ] Convidado entra com convite.
- [ ] 2+ clientes trocam voz.
- [ ] 11º participante bloqueado.
- [ ] RNNoise toggle funciona.
- [ ] `.deb` gerado e smoke testado em Ubuntu.
- [ ] MSI gerado e smoke testado em Windows.
- [ ] README honesto e sem segredos.
- [ ] Testes críticos executados e reportados.
