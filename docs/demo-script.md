# Payment Processor demo roteiro

Este roteiro prepara uma demonstração curta e repetível do fluxo full stack. Use somente dados fictícios no ambiente local.

## Preparação

1. Na raiz do repositório, execute `docker compose up --build -d`.
2. Confirme `http://localhost:3001`, `http://localhost:8080/healthz`, `http://localhost:3000` e `http://localhost:16686`.
3. Abra o console em `http://localhost:3001` e crie ou acesse um usuário local.
4. Na navegação **Contas**, crie uma conta em BRL e copie o UUID exibido.

## Fluxo principal

1. Abra **Pagamentos** e crie um pagamento aprovado com a conta criada.
2. Crie outro pagamento com o preset de análise manual.
3. Abra **Fila de análise** e selecione o caso. Mostre conta, relatório, sinais e estado da investigação.
4. Digite uma justificativa, escolha **Aprovar** e confirme. A gaveta fecha, o caso sai da fila pendente e o console mostra a confirmação.
5. Consulte a atividade ao vivo e confira a mudança final do pagamento.

## Segurança e observabilidade

1. Crie um segundo usuário e confira que as contas, pagamentos e casos do primeiro workspace não aparecem.
2. No painel lateral, abra **Tracing** e escolha um trace recente do Gateway.
3. Mostre os spans Gateway → Ledger → Fraud e, quando houver análise manual, o span assíncrono do Investigator.
4. Abra **Grafana** para métricas e o dashboard de tracing para pesquisas de traces.

## Encerramento

- Não encerre o Postgres com `docker compose down -v`; isso apaga os dados locais.
- Para atualizar imagens depois de mudanças: `docker compose up --build -d`.
- Para parar os serviços sem apagar dados: `docker compose stop`.
- Para retomar os containers já criados: `docker compose start`.
