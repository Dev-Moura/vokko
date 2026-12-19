# Vokko — Fluxos e Estados (MVP)

## Fluxos
1. **Conectar servidor**: usuário informa URL (`https://host:8443`), nome da sala, nome de exibição.
2. **Entrar como host**: senha do host -> autentica -> painel host (pendências + participantes).
3. **Entrar como convidado**: senha da sala (+ convite opcional) -> `pending` (aguarda aprovação) ou `approved` (entra na sala).
4. **Aprovação host**: host vê pedido -> aprovar/nega -> convidado recebe estado.
5. **Sala de voz**: lista de participantes, mute/unmute, toggle RNNoise, sair.

## Estados de UI (obrigatórios)
- **Loading**: conectando/autenticando/carregando sala.
- **Empty**: sem participantes pendentes / sem participantes além do host.
- **Error**: senha inválida, sala cheia, nome em uso, convite inválido/expirado, sem conexão/TLS.
- **Success**: conectado, aprovado, convite criado.
- **Disabled**: botões enquanto request em voo; controles de voz desabilitados quando `pending`.
- **Voz**: muted/unmuted, noise_suppression on/off, speaking (indicador), disconnected/reconnecting.

## Acessibilidade (mínimo)
- Navegação por teclado (Tab/Enter/Esc), labels explícitos, contraste AA, foco visível.
- Não usar cor como único indicador (mute/speaking devem ter texto/ícone).
