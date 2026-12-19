# ADR 0001 — Escopo do MVP

- **Status:** Aceito (Fase 0)
- **Data:** 2026-12-19
- **Decisores:** Product Owner (usuário) + Architect
- **Prazo:** 2 semanas (1 desenvolvedor orquestrado por subagentes)
- **Licença:** MIT

## Contexto

Construir um produto de voz para uma sala de conversa auto-hospedada, com foco em baixa fricção de deploy (binário único no servidor), uso em Linux e Windows, e proteção básica contra ruído de microfone. O projeto é novo (`/home/michael/sala`).

## Decisões confirmadas (entradas do produto)

| Item | Decisão |
|---|---|
| Capacidade | 1 sala única, máximo 10 participantes (inclui o host) |
| Acesso | Nome da sala + senha da sala |
| Admissão | Entrada só com permissão do host (aprovação explícita) |
| Convite | Host/admin pode convidar (convite = pré-aprovação emitida pelo host) |
| DM | Sem mensagens diretas no MVP |
| Hospedagem | Self-hosted, binário único no servidor (VPS/IP público ou LAN/VPN) |
| Anti-ruído | RNNoise + toggle no cliente; VAD/PTT opcionais no cliente |
| Stack servidor | Go + PostgreSQL |
| Stack cliente | Rust + GTK4 (`cpal` + Opus + RNNoise) |
| Transporte | TLS no controle; voz criptografada em trânsito (DTLS/UDP — definido no ADR 0002/0003) |
| Plataformas cliente | Linux e Windows (GTK4 em ambos) |
| Empacotamento | Linux: `.deb` (Ubuntu). Windows: instalador MSI (genérico/intuitivo) |
| Compartilhamento de tela | **STRETCH** (não bloqueia MVP) |

## Escopo MVP (obrigatório para entrega em 2 semanas)

### Servidor (Go, binário único)
- Configuração por arquivo/env (nome da sala, senha da sala, senha do host, limites, portas, certificados TLS).
- API de controle versionada (`/api/v1`) sobre HTTPS (TLS).
- Canal de eventos em tempo real via WebSocket seguro (WSS) para estado da sala.
- Fluxo de autenticação/autorização:
  - Host autentica com senha de host.
  - Convidado solicita entrada com nome+senha da sala + nome de exibição.
  - Solicitação fica pendente até aprovação/negação pelo host.
  - Host pode gerar convite (token de pré-aprovação) para entrada direta.
- Sala única em memória com estado consistente; persistência em PostgreSQL para auditoria mínima e convites/sessões (detalhe no ADR 0004).
- Relay de voz UDP/DTLS: recebe pacotes Opus e encaminha aos demais participantes autorizados (sem transcodificação/mixagem no servidor).
- Limite rígido de 10 participantes.
- Health check e logs estruturados.
- Documentação de deploy (VPS/IP público e nota para LAN/VPN).

### Cliente (Rust + GTK4)
- UI GTK4 funcional em Linux e Windows (mesma base de código).
- Conexão ao servidor (URL), login como host ou solicitação de entrada como convidado.
- Tela de espera de aprovação (convidado) e painel de aprovação (host).
- Lista de participantes com estado (conectado, mutado, falando/atividade básica).
- Captura de áudio (`cpal`), encode Opus, envio; recebimento, decode, mixagem local e reprodução.
- RNNoise no caminho de captura com toggle ligado/desligado.
- Controles: mute/unmute, ajuste de volume de entrada/saída, indicador de microfone.
- VAD **ou** PTT simples (opcional no MVP, habilitável se couber; toggle de RNNoise é obrigatório).
- Tratamento de erros visíveis (senha errada, sala cheia, conexão perdida, recusado).
- Empacotamento: `.deb` (Ubuntu) e MSI (Windows).

### Operacional / qualidade
- Migrações de banco versionadas.
- Testes automatizados mínimos críticos (auth/admissão/limite/protocolo) + smoke manual documentado.
- README com visão, status, stack e instruções honestas (incluindo placeholders onde não executado).
- Sem segredos no repositório.

## Escopo stretch (somente após MVP estável)

- **Compartilhamento de tela** (captura + transmissão + visualização). Não inicia antes do MVP concluído e validado.
- VAD/PTT refinado (se não couber no MVP).
- Presença rica (avatares), histórico de salas, múltiplas salas.
- Instalação automática de certificado / ACME integrado.
- Observabilidade avançada (métricas Prometheus, tracing distribuído).

## Fora de escopo (não será feito neste ciclo)

- Mensagens diretas (DM), chat de texto, reações.
- Múltiplas salas simultâneas.
- Contas de usuário persistentes com cadastro público / OAuth.
- Gravação de chamadas.
- E2E criptografia de mídia com troca de chaves entre pares (além da criptografia em trânsito DTLS).
- Suporte mobile, web ou macOS.
- SFU/MCU com transcodificação, mixagem server-side ou adaptação complexa de bitrate.
- Federação entre servidores.

## Suposições confirmadas / restrições

- 1 desenvolvedor orquestrado; prioridade absoluta: fluxo de voz confiável no MVP.
- Rede alvo: baixa latência preferencial; funciona em LAN/VPN; VPS público suportado com portas documentadas.
- Certificado TLS: pode ser autoassinado no MVP (documentado); cliente deve suportar configuração de certificado/aceite controlado (detalhe no ADR 0003/plano).
- NAT traversal avançado (STUN/TURN/ICE) **não** está no MVP; deploy assume porta UDP acessível. **Incógnita de produto:** se o alvo principal exigir NAT difícil, isso vira risco (marcado no plano).
- Áudio: mono, 48 kHz, Opus 20 ms — suficiente para voz.
- “Admin” e “host” são o mesmo papel operacional no MVP (quem possui a senha de host).

## Incógnitas (marcadas)

1. **NAT/firewall restritivo sem encaminhamento de porta UDP** — pode impedir voz em alguns cenários; mitigação: documentar requisito de porta UDP; STUN/TURN fica fora do prazo.
2. **Assinatura de código Windows (MSI)** — não confirmada; MSI será gerado, mas assinatura depende de certificado (não presumido).
3. **Distribuição de certificado autoassinado ao cliente** — UX exata (pinning por fingerprint vs. aceitar na primeira conexão) a definir na implementação com validação de segurança.
4. **Captura de tela no Wayland/Windows (stretch)** — complexidade de permissões; reforça status stretch.

## Critérios de aceite do MVP (alto nível)

- Host sobe o servidor com config, conecta pelo cliente, aprova 1 convidado e os dois trocam áudio audível.
- Terceiro convidado não entra sem aprovação; convite do host permite entrada.
- 11ª conexão é recusada.
- Toggle de RNNoise altera o processamento no cliente (verificável por teste/manual).
- Build/empacote gera `.deb` (Ubuntu) e MSI (Windows) via pipeline documentada.
- Nenhum segredo commitado; contratos e ADRs presentes no repositório.
