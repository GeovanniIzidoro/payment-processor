# Deploy no OCI ou GCP

## OCI: demo privada via túnel SSH

Este fluxo usa Docker Compose em uma VM Linux ARM64 e não cria a VM. Os serviços da aplicação ficam acessíveis somente por loopback na VM e por túnel SSH; não é uma configuração pronta para processar pagamentos reais. A VM precisa ter Docker Compose v2.24.4 ou posterior.

Antes de iniciar:
- Verifique na console OCI se o formato da VM e os recursos de rede/disco estão explicitamente elegíveis ao Always Free na sua região. O Free Tier não garante capacidade nem custo zero; não continue se houver cobrança prevista.
- Na VCN/firewall do OCI, permita entrada somente em SSH, restrito ao seu IP público. Não abra HTTP, HTTPS, banco, Kafka, gRPC, Grafana ou Prometheus.
- Copie `.env.oci.example` para `.env.oci` e preencha as variáveis. Não compartilhe nem versione `.env.oci`.
- Use uma senha aleatória de 64 caracteres hexadecimais para `POSTGRES_PASSWORD`, assim ela pode ser usada com segurança na URL do banco.
- Defina uma senha forte para `GRAFANA_ADMIN_PASSWORD`.
- Defina `AUTH_PUBLIC_URL` como `http://localhost:13001`, endereço usado pelo navegador através do túnel SSH. Configure também `AUTH_SMTP_*` com um remetente e credenciais SMTP válidas com STARTTLS; sem SMTP, o cadastro não consegue enviar a confirmação.

Com as variáveis configuradas na VM:

```
docker compose --env-file .env.oci -f docker-compose.yml -f docker-compose.oci.yaml config --quiet
docker compose --env-file .env.oci -f docker-compose.yml -f docker-compose.oci.yaml up --build -d
docker compose --env-file .env.oci -f docker-compose.yml -f docker-compose.oci.yaml ps
```

O Caddy encaminha a interface e as rotas `/v1/` da API, mas escuta somente em `127.0.0.1:18080` na VM. Banco, Kafka, gRPC, console e gateway não têm portas públicas. Grafana e Prometheus também ficam limitados a loopback.

No PowerShell do seu computador, abra o túnel SSH (substitua usuário e IP pelos dados da VM):

```
ssh -L 13001:127.0.0.1:18080 -L 13000:127.0.0.1:3000 -L 19090:127.0.0.1:9090 USUARIO@IP_PUBLICO
```

Mantenha esse terminal aberto e acesse:
- Console/API: `http://localhost:13001`
- Grafana: `http://localhost:13000`
- Prometheus: `http://localhost:19090`

O túnel protege o tráfego e o acesso depende da chave/conta SSH. Use uma regra de entrada SSH restrita ao seu IP e não compartilhe a chave privada. Um orçamento/alerta de R$ 10 não limita nem bloqueia cobranças; a política escolhida aqui é não prosseguir quando algum recurso não estiver confirmado como Always Free.

O console é construído localmente a partir de `web/console` pela imagem Docker do serviço. O frontend usa caminhos `/v1/...`, roteados pelo Caddy ao gateway.
O cookie de sessão usa `Secure` nesse modo. Cada novo usuário recebe um workspace próprio, e pagamentos, contas e análises são isolados por workspace. Registros legados anteriores à separação ficam em um workspace sem membros e não aparecem para novas contas. Este fluxo continua sendo uma demonstração privada, não uma configuração para pagamentos reais.

## GCP

Este documento explica como colocar o sistema pra rodar num cluster GKE real.

Pré-requisitos:
- Conta no Google Cloud com faturamento ativado
- gcloud instalado e autenticado (`gcloud auth login`)
- kubectl instalado
- Docker instalado
- Terraform instalado

Aviso: os passos abaixo criam recursos reais na nuvem e geram custo. Lembre de rodar o passo de destruição no final quando terminar de usar.

## 1. Ativar as APIs necessárias

```
gcloud services enable \
  compute.googleapis.com \
  container.googleapis.com \
  sqladmin.googleapis.com \
  servicenetworking.googleapis.com \
  managedkafka.googleapis.com \
  artifactregistry.googleapis.com \
  monitoring.googleapis.com \
  --project SEU_PROJECT_ID
```

## 2. Criar a infraestrutura com Terraform

```
cd deploy/terraform
terraform init
terraform apply \
  -var="project_id=SEU_PROJECT_ID" \
  -var="region=us-central1" \
  -var="db_password=UMA_SENHA_FORTE"
```

Guarde a senha que você escolheu, ela vai ser usada no passo 5.

Ao final, veja os dados gerados:

```
terraform output
```

## 3. Conectar o kubectl ao cluster criado

```
gcloud container clusters get-credentials payment-processor \
  --region us-central1 \
  --project SEU_PROJECT_ID
```

## 4. Buildar e publicar as imagens

```
gcloud auth configure-docker us-central1-docker.pkg.dev

deploy/scripts/push-images.sh SEU_PROJECT_ID us-central1 v1
```

Esse script builda as imagens do gateway, ledger, investigator, console e fraud, e publica no Artifact Registry criado pelo Terraform.

## 5. Criar o Secret do banco e o ConfigMap do Kafka

```
DB_IP=$(cd deploy/terraform && terraform output -raw ledger_db_private_ip)
KAFKA_BOOTSTRAP=$(cd deploy/terraform && terraform output -raw kafka_bootstrap)

kubectl create namespace payment-processor

kubectl -n payment-processor create secret generic ledger-database \
  --from-literal=url="postgres://postgres:UMA_SENHA_FORTE@${DB_IP}:5432/payments?sslmode=require"

kubectl -n payment-processor create secret generic gateway-auth-smtp \
  --from-literal=host="SMTP_HOST" \
  --from-literal=port="587" \
  --from-literal=username="SMTP_USERNAME" \
  --from-literal=password="SMTP_PASSWORD" \
  --from-literal=from="Flowstate <no-reply@example.com>"

kubectl -n payment-processor create configmap kafka-config \
  --from-literal=broker="$KAFKA_BOOTSTRAP"
```

Use a mesma senha que você definiu no passo 2.

## 6. Aplicar os manifests da aplicação

```
make gcp-deploy GCP_PROJECT=SEU_PROJECT_ID
```

## 7. Verificar se está tudo rodando

```
kubectl get pods -n payment-processor
```

Todos os pods devem ficar com status Running e 0 reinícios.

Para abrir o console e concluir o cadastro com o e-mail de verificação, abra um túnel local:

```
kubectl port-forward -n payment-processor svc/console 13001:80
```

Abra `http://localhost:13001`, cadastre a conta e use a mensagem entregue ao SMTP configurado para verificar o e-mail. O Gateway usa essa URL pública para montar os links. O port-forward transporta a conexão pelo canal autenticado do Kubernetes; se o Console for publicado diretamente, coloque TLS na entrada e defina `AUTH_COOKIE_SECURE=true` no Gateway.

O Gateway lê a mesma Secret `ledger-database` que Ledger e Investigator. Cada réplica do Gateway usa um grupo Kafka independente para receber todos os eventos destinados ao seu SSE local.

## 8. Ver as métricas

As métricas ficam disponíveis no Cloud Monitoring, na seção Metrics Explorer, usando PromQL.

Exemplo de consulta:

```
ledger_decisions_total
```

## 9. Destruir tudo quando terminar

```
cd deploy/terraform
terraform destroy \
  -var="project_id=SEU_PROJECT_ID" \
  -var="region=us-central1" \
  -var="db_password=UMA_SENHA_FORTE"
```

Se aparecer um erro dizendo que o banco não pode ser apagado por causa de proteção contra exclusão, rode primeiro:

```
terraform apply -target=google_sql_database_instance.ledger \
  -var="project_id=SEU_PROJECT_ID" \
  -var="region=us-central1" \
  -var="db_password=UMA_SENHA_FORTE"
```

Depois de mudar `deletion_protection` para `false` no arquivo `database.tf`, e então rode o comando de destroy novamente.

Se der um erro sobre a conexão de rede ainda estar em uso, espere alguns minutos e rode o comando de destroy de novo. É uma demora normal do lado do Google depois de apagar o banco.
