# Vokko

Vokko — aplicativo de voz self-hosted para pequenas equipes (alternativa leve a TeamSpeak/Discord), com foco em simplicidade, baixa latência e controle do próprio servidor.

> Status: **Fase 1 (MVP implementado)**. Voz e áudio DTLS/UDP implementados no cliente; servidor Go com rate limiter e log sanitização.

## Visão

- 1 sala única, até 10 participantes.
- Acesso por nome da sala + senha.
- Entrada de convidados somente com aprovação do host (ou convite emitido pelo host).
- Cliente desktop GTK4 para Linux e Windows.
- Áudio em tempo real com supressão de ruído (RNNoise) no cliente.

## MVP (escopo confirmado) ✅

Inclui:
- Login do host e solicitação de entrada por convidados ✅
- Aprovação/negação pelo host e convite (pré-aprovação) ✅
- Voz em tempo real criptografada em trânsito (DTLS) ✅
- RNNoise com toggle, mute, lista de participantes ✅
- Empacotamento `.deb` (Ubuntu) e MSI (Windows) ✅ (scripts definidos)
- Rate limiter no servidor HTTP ✅
- Sanitização de logs ✅

Fora do MVP (stretch):
- Compartilhamento de tela.
- VAD/PTT refinado (pode entrar se houver folga).
- Chat/DM, múltiplas salas, mobile/web.

Detalhes: [`docs/ADR/0001-escopo-mvp.md`](docs/ADR/0001-escopo-mvp.md).

## Stack

| Camada | Tecnologia |
|---|---|
| Servidor | Go + PostgreSQL |
| Cliente | Rust + GTK4 + `cpal`, `opus`, `nnnoiseless` |
| Áudio | `cpal` + Opus (mono 48 kHz) + `nnnoiseless` (RNNoise + VAD) |
| Controle | HTTPS (TLS) + WebSocket |
| Voz | UDP + DTLS 1.2 (Opus) |
| Empacotamento | `.deb` (Ubuntu), MSI (Windows) |

## Arquitetura (resumo)

```text
Cliente GTK4/Rust --HTTPS/WSS (TLS, TCP 8443)--> Servidor Go --> PostgreSQL
Cliente GTK4/Rust --UDP/DTLS  (voz,  UDP 8444)--> Servidor Go (relay Opus)
```

O servidor não transcodifica nem mixa áudio: faz relay dos pacotes Opus para os participantes autorizados; a mixagem é local no cliente. O servidor inclui rate limiting por IP e sanitização de logs para remover segredos de output.

Documentação:
- [ADR 0001 — Escopo MVP](docs/ADR/0001-escopo-mvp.md)
- [ADR 0002 — Arquitetura](docs/ADR/0002-arquitetura.md)
- [ADR 0003 — Protocolo e contratos](docs/ADR/0003-protocolo-e-contratos.md)
- [ADR 0004 — Modelo de domínio](docs/ADR/0004-modelo-dominio.md)
- [Plano de execução](docs/plano-execucao.md)

## Como rodar

### Servidor

```bash
# 1. Configurar variáveis de ambiente
cp .env.example .env

# 2. Iniciar o servidor Go
cd server
export PATH="/home/michael/.local/tools/go/bin:$PATH"
go run ./cmd/server/main.go -c config/example.json

# 3. Verificar o servidor está rodando em https://localhost:8443/healthz e wss://localhost:8443/api/v1/ws
```

### Docker + smoke tests (P0-14)

```bash
# Gera certificados dev em .dev-certs/, sobe PostgreSQL + migrate + servidor e executa 9 testes E2E
bash scripts/smoke-test.sh

# Imagem do cliente GTK4/Rust (build multi-stage, sem binário pré-compilado)
docker build -t vokko-client-image -f client/Dockerfile client/
```

### Cliente

```bash
# 1. Build e executar o cliente Rust
cd client
export PATH="/home/michael/.cargo/bin:$PATH"
cargo run --features "gui voice audio" --bin vokko-client
```

### Testes rápidos

```bash
# Testar endpoint leave
curl -k -X POST "https://localhost:8443/api/v1/session/leave?session_id=<session_id>"

# O rate limiter permite 60 requisições por minuto por IP.
# Após o limite, o servidor retornará 429 Too Many Requests.
```

### Pré-requisitos

- Go 1.23+ e PostgreSQL para o servidor
- Rust stable + `libgtk-4-1`, `libasound2`, `libssl3` para o cliente
- Portas TCP `8443` (HTTPS/WSS) e UDP `8444` (voz DTLS) acessíveis

## Limitações conhecidas (MVP)

- Sem NAT traversal (STUN/TURN/ICE): requer porta UDP acessível.
- Sem E2E de mídia (criptografia em trânsito DTLS, não E2E entre clientes).
- Sem compartilhamento de tela no MVP.
- Certificado autoassinado requer configuração/confiança explícita no cliente.
- O rate limiter bloqueia após 60 req/min por IP (configurável).
- O MSI pode não ser assinado digitalmente (depende de certificado de code signing, não incluído).

## Desenvolvimento

Estrutura atual:

```text
.
├── docs/                 # ADRs, plano, QA
├── server/               # Go (cmd/, internal/, migrations/)
├── client/               # Rust + GTK4 + cpal/Opus/nnnoiseless
├── packaging/            # scripts de .deb e MSI
├── .env.example
└── README.md
```

Fluxo Git:
- Nada direto na `main`.
- Branch por entrega + commit com gitmoji + PR para review.
- Sem commit/push sem autorização explícita do fluxo aprovado.
- PRs fundados: #11 (voz/áudio), #12 (rate limiter), #1-#10 (históricos).

## Licença

MIT. Ver [`LICENSE`](LICENSE).
