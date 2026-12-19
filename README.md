# Vokko

Vokko — aplicativo de voz self-hosted para pequenas equipes (alternativa leve a TeamSpeak/Discord), com foco em simplicidade, baixa latência e controle do próprio servidor.

> Status: **Fase 0 (planejamento/contratos)**. MVP em implementação incremental (prazo alvo: 2 semanas).

## Visão

- 1 sala única, até 10 participantes.
- Acesso por nome da sala + senha.
- Entrada de convidados somente com aprovação do host (ou convite emitido pelo host).
- Cliente desktop GTK4 para Linux e Windows.
- Áudio em tempo real com supressão de ruído (RNNoise) no cliente.

## MVP (escopo confirmado)

Inclui:
- Login do host e solicitação de entrada por convidados.
- Aprovação/negação pelo host e convite (pré-aprovação).
- Voz em tempo real criptografada em trânsito (DTLS).
- RNNoise com toggle, mute, lista de participantes.
- Empacotamento `.deb` (Ubuntu) e MSI (Windows).

Fora do MVP (stretch):
- Compartilhamento de tela.
- VAD/PTT refinado (pode entrar se houver folga).
- Chat/DM, múltiplas salas, mobile/web.

Detalhes: [`docs/ADR/0001-escopo-mvp.md`](docs/ADR/0001-escopo-mvp.md).

## Stack

| Camada | Tecnologia |
|---|---|
| Servidor | Go + PostgreSQL |
| Cliente | Rust + GTK4 |
| Áudio | `cpal` + Opus + RNNoise |
| Controle | HTTPS (TLS) + WebSocket |
| Voz | UDP + DTLS 1.2 (Opus) |
| Empacotamento | `.deb` (Ubuntu), MSI (Windows) |

## Arquitetura (resumo)

```text
Cliente GTK4/Rust --HTTPS/WSS (TLS, TCP 8443)--> Servidor Go --> PostgreSQL
Cliente GTK4/Rust --UDP/DTLS  (voz,  UDP 8444)--> Servidor Go (relay Opus)
```

O servidor não transcodifica nem mixa áudio: faz relay dos pacotes Opus para os participantes autorizados; a mixagem é local no cliente.

Documentação:
- [ADR 0001 — Escopo MVP](docs/ADR/0001-escopo-mvp.md)
- [ADR 0002 — Arquitetura](docs/ADR/0002-arquitetura.md)
- [ADR 0003 — Protocolo e contratos](docs/ADR/0003-protocolo-e-contratos.md)
- [ADR 0004 — Modelo de domínio](docs/ADR/0004-modelo-dominio.md)
- [Plano de execução](docs/plano-execucao.md)

## Como rodar (placeholder honesto)

> A implementação ainda não foi iniciada. Os comandos abaixo são o alvo planejado e serão confirmados quando o código existir.

### Pré-requisitos (planejado)

- Servidor: Go 1.23+, PostgreSQL 16+, certificado TLS (autoassinado em dev).
- Cliente: Rust stable + dependências GTK4 (Linux/Windows).
- Rede: portas TCP `8443` e UDP `8444` acessíveis.

### Servidor (planejado)

```bash
# placeholder - será atualizado na implementação
cp .env.example .env
# configurar ROOM_NAME, ROOM_PASSWORD, HOST_PASSWORD, DATABASE_URL, TLS_CERT, TLS_KEY
make migrate-up
make run-server
```

### Cliente (planejado)

```bash
# placeholder - será atualizado na implementação
make run-client
```

### Empacotes (planejado)

- Linux (Ubuntu): pacote `.deb` gerado pelo pipeline de release.
- Windows: instalador `.msi` gerado pelo pipeline de release.

## Configuração (planejada)

| Variável | Descrição |
|---|---|
| `ROOM_NAME` | Nome da sala única |
| `ROOM_PASSWORD` | Senha de acesso à sala |
| `HOST_PASSWORD` | Senha do host/admin |
| `DATABASE_URL` | Conexão PostgreSQL |
| `LISTEN_ADDR` | Endereço de bind (default `0.0.0.0:8443`) |
| `VOICE_UDP_PORT` | Porta UDP de voz (default `8444`) |
| `TLS_CERT_FILE` | Certificado TLS do servidor |
| `TLS_KEY_FILE` | Chave TLS do servidor |
| `MAX_PARTICIPANTS` | Máximo de participantes (default `10`) |

> **Segurança:** não commitar valores reais. Use `.env` local (ignorado pelo git).

## Limitações conhecidas (MVP)

- Sem NAT traversal (STUN/TURN/ICE): requer porta UDP acessível.
- Sem E2E de mídia (criptografia em trânsito DTLS, não E2E entre clientes).
- Sem compartilhamento de tela no MVP.
- Certificado autoassinado requer configuração/confiança explícita no cliente.
- MSI pode não ser assinado digitalmente (depende de certificado de code signing, não incluído).

## Desenvolvimento

Estrutura planejada (monorepo):

```text
.
├── docs/                 # ADRs, plano, QA
├── server/               # Go (cmd/, internal/, migrations/)
├── client/               # Rust + GTK4
├── packaging/            # scripts de .deb e MSI
├── .env.example
└── README.md
```

Fluxo Git:
- Nada direto na `main`.
- Branch por entrega + commit com gitmoji + PR para review.
- Sem commit/push sem autorização explícita do fluxo aprovado.

## Licença

MIT. Ver [`LICENSE`](LICENSE).
