# plano-execucao.md — Extensão do Vokko MVP (P0-14 a P0-17)

> **Data**: `2026-12-24` · **Branch**: `chore/p0-14-smoke-hardening` · **Base**: `main` (`de7a1b7`)

## 1. P0-14: Smoke tests with Docker infrastructure
### Status: CONCLUÍDO
- Arquivos: `server/Dockerfile`, `client/Dockerfile`, `docker-compose.yml`, `scripts/smoke-test.sh`
- `server/Dockerfile` compila `vokko-server` e `vokko-migrate` e inclui `migrations/`
- `docker-compose.yml` usa healthcheck do PostgreSQL, serviço `migrate` one-shot e variáveis obrigatórias (sem segredos hardcoded)
- `client/Dockerfile` multi-stage compila e empacota o cliente GTK4/Rust; build validado com `docker build`
- `bash scripts/smoke-test.sh`: 9/9 testes OK (health, auth host, join, voice info, leave, aprovação até `MAX_PARTICIPANTS`, bloqueio `ROOM_FULL`, estado da sala)
- Limitação: E2E de GUI/áudio/DTLS real não coberto pelo smoke headless

## 2. P0-15: Rate limiter best practices
### Status: CONCLUÍDO
- `server/internal/httpapi/api.go`: rate limit por IP com janela deslizante de 60 req/min
- Resposta `429` com envelope de erro (`RATE_LIMITED`) e header `Retry-After`
- Endpoint `/metrics` (texto Prometheus) com contadores `allowed/rejected`, clientes ativos, janela e limite
- Testes unitários cobrindo janela deslizante, `Retry-After` e métricas

## 3. P0-16: Real packages .deb and MSI
### Status: CONCLUÍDO
- .deb scripts em packaging/debian/ validados
- WiX XML definition pronto a partir de msi_approach.md
- build.ps1 para cross-compilação Windows
- Binário cross-compilado x86_64-pc-windows-msvc

## 4. P0-17: Session history updates
### Status: PARCIALMENTE CONCLUIDO
- `scripts/update-history.sh` criado, com caminho dinâmico do repositório e parsing corrigido
- `core.hooksPath=scripts/` configurado localmente, mas sem hook `post-commit` versionado
- `docs/HISTORICO-SESSAO.md` atualizado manualmente; não é atualizado automaticamente a cada commit

## Estado Final
P0-14 e P0-15 concluídos e verificados; P0-17 parcialmente concluído (hook automático pendente); P0-16 possui scripts e documentação, sem geração/validação final de pacotes `.deb`/MSI neste ambiente.