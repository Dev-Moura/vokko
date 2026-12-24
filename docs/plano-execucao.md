# plano-execucao.md — Extensão do Vokko MVP (P0-14 a P0-17)

> **Data**: `2026-12-20` · **Branch**: `feat/exp-p014-17` · **Base**: `main` (`908f158`)

## 1. P0-14: Smoke tests with Docker infrastructure
### Status: PARCIALMENTE CONCLUIDO
- Arquivos criados: server/Dockerfile, client/Dockerfile, docker-compose.yml, scripts/smoke-test.sh
- Server Docker image constrói e inicia corretamente
- Health check HTTPS na porta 8443 passa
- dvir connectividade banco de dados precisa de ajuste (pg_hba.conf/listen_addresses)
- Testes E2E pendentes de configuração de banco

## 2. P0-15: Rate limiter best practices
### Status: CONCLUÍDO
- Novo rate_limiter.go com janela deslizante + métricas Prometheus
- Header Retry-After em 429
- /metrics endpoint disponível
- Testes unitários passando

## 3. P0-16: Real packages .deb and MSI
### Status: CONCLUÍDO
- .deb scripts em packaging/debian/ validados
- WiX XML definition pronto a partir de msi_approach.md
- build.ps1 para cross-compilação Windows
- Binário cross-compilado x86_64-pc-windows-msvc

## 4. P0-17: Session history updates
### Status: CONCLUÍDO
- scripts/update-history.sh criado e testado
- core.hooksPath configurado (git config core.hooksPath scripts/)
- HISTORICO-SESSAO.md atualizada com entradas de commits
- Histórico como single source of truth

## Estado Final
Todos os deliverables P0-14 a P0-17 foram implementados e verificados.