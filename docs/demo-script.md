# Payment Processor demo roteiro

Este roteiro prepara uma demonstração curta e repetível do fluxo full stack. Use somente dados fictícios no ambiente local.

## Preparação

1. Na raiz do repositório, execute `./scripts/start-demo.ps1` no PowerShell. Ele inicia um projeto Compose isolado e popula um usuário e dados sintéticos.
2. Abra o console em `http://localhost:23001/?demo=1`. O modo guiado aparece ao usar `?demo=1`. Grafana, Jaeger e Mailpit usam `http://localhost:23000`, `http://localhost:26686` e `http://localhost:28025`.
3. Entre com `demo.operator@flowstate.local` e a senha `Flowstate-Demo-2026!Test`.
4. A conta de demonstração em BRL já estará criada. Também haverá pagamentos de aprovação, recusa e análise manual.

## Fluxo principal

1. Abra **Pagamentos** e crie um pagamento aprovado com a conta criada.
2. Crie um pagamento recusado com o cartão de teste bloqueado (`fp_stolen_card_001`).
3. Crie outro pagamento com o preset de análise manual.
4. Abra **Fila de análise** e selecione o caso. Mostre conta, relatório, sinais e estado da investigação.
5. Digite uma justificativa, escolha **Aprovar** ou **Recusar** e confirme. A gaveta fecha, o caso sai da fila pendente e o console mostra a confirmação.
6. Consulte a atividade ao vivo e confira os estados aprovado, recusado e a decisão humana do pagamento manual.

Cada usuário recebe um workspace isolado. A demo usa o projeto Compose `payment-processor-demo` e seu próprio volume. Para recriar os dados sintéticos, execute `.scriptseset-demo.ps1`; isso remove somente o volume desse projeto e não toca no stack local padrão.

## Segurança e observabilidade

1. Crie um segundo usuário e confira que as contas, pagamentos e casos do primeiro workspace não aparecem.
2. No painel lateral, abra **Tracing** e escolha um trace recente do Gateway.
3. Mostre os spans Gateway → Ledger → Fraud e, quando houver análise manual, o span assíncrono do Investigator.
4. Abra **Grafana** para métricas e o dashboard de tracing para pesquisas de traces.

## Encerramento

- Não encerre o Postgres do stack local com `docker compose down -v`; isso apaga os dados locais.
- Para atualizar imagens depois de mudanças: `docker compose up --build -d`.
- Para parar os serviços sem apagar dados: `docker compose stop`.
- Para retomar os containers já criados: `docker compose start`.
