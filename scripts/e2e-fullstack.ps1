$ErrorActionPreference = 'Stop'
$project = 'payment-processor-e2e-' + [guid]::NewGuid().ToString('N').Substring(0, 8)
$override = Join-Path ([IO.Path]::GetTempPath()) ("payment-processor-e2e-" + [guid]::NewGuid().ToString('N') + '.yml')
$testRoot = Join-Path ([IO.Path]::GetTempPath()) ("payment-processor-playwright-" + [guid]::NewGuid().ToString('N'))
$ports = @{}
$portListeners = [Collections.Generic.List[Net.Sockets.TcpListener]]::new()
try {
  foreach ($name in @('postgres','redpanda','fraud','ledger','gateway','mailpit','console','prometheus','grafana','jaeger','otlpGrpc','otlpHttp')) {
    $listener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
    $listener.Start()
    $portListeners.Add($listener)
    $ports[$name] = $listener.LocalEndpoint.Port
  }
} finally {
  foreach ($listener in $portListeners) { $listener.Stop() }
}
$compose = @"
services:
  postgres:
    ports: !override ["127.0.0.1:$($ports.postgres):5432"]
  redpanda:
    ports: !override ["127.0.0.1:$($ports.redpanda):19092"]
  fraud:
    ports: !override ["127.0.0.1:$($ports.fraud):9002"]
  ledger:
    ports: !override ["127.0.0.1:$($ports.ledger):9001"]
  gateway:
    ports: !override ["127.0.0.1:$($ports.gateway):8080"]
  mailpit:
    ports: !override ["127.0.0.1:$($ports.mailpit):8025"]
  console:
    ports: !override ["127.0.0.1:$($ports.console):80"]
  prometheus:
    ports: !override ["127.0.0.1:$($ports.prometheus):9090"]
  grafana:
    ports: !override ["127.0.0.1:$($ports.grafana):3000"]
  jaeger:
    ports: !override
      - "127.0.0.1:$($ports.jaeger):16686"
      - "127.0.0.1:$($ports.otlpGrpc):4317"
      - "127.0.0.1:$($ports.otlpHttp):4318"
"@
Set-Content -LiteralPath $override -Value $compose -Encoding utf8
$oldProxy = $env:E2E_GATEWAY_PROXY
$oldLive = $env:E2E_LIVE_API
$oldMailpitURL = $env:E2E_MAILPIT_URL
$oldVerification = $env:AUTH_REQUIRE_EMAIL_VERIFICATION
$oldAuthRateLimit = $env:AUTH_RATE_LIMIT_PER_MINUTE
$oldSMTPHost = $env:AUTH_SMTP_HOST
$oldSMTPPort = $env:AUTH_SMTP_PORT
$oldSMTPInsecure = $env:AUTH_SMTP_ALLOW_INSECURE
$env:E2E_GATEWAY_PROXY = "http://127.0.0.1:$($ports.gateway)"
$env:E2E_LIVE_API = '1'
$env:E2E_MAILPIT_URL = "http://127.0.0.1:$($ports.mailpit)"
$env:AUTH_REQUIRE_EMAIL_VERIFICATION = 'false'
$env:AUTH_RATE_LIMIT_PER_MINUTE = '100'
$env:AUTH_SMTP_HOST = 'mailpit'
$env:AUTH_SMTP_PORT = '1025'
$env:AUTH_SMTP_ALLOW_INSECURE = 'true'
try {
  docker compose -p $project -f docker-compose.yml -f $override --profile local up --build -d
  if ($LASTEXITCODE -ne 0) { throw 'Could not start the disposable full stack.' }
  $ready = $false
  for ($attempt = 0; $attempt -lt 90; $attempt++) {
    try {
      Invoke-WebRequest -Uri "http://127.0.0.1:$($ports.gateway)/healthz" -TimeoutSec 2 -UseBasicParsing | Out-Null
      Invoke-WebRequest -Uri "http://127.0.0.1:$($ports.console)/" -TimeoutSec 2 -UseBasicParsing | Out-Null
      $ready = $true
      break
    } catch { Start-Sleep -Seconds 2 }
  }
  if (-not $ready) { docker compose -p $project -f docker-compose.yml -f $override logs --tail=100; throw 'Disposable stack did not become ready.' }
  $suffix = [guid]::NewGuid().ToString('N')
  $gatewayURL = "http://127.0.0.1:$($ports.gateway)"
  $session = [Microsoft.PowerShell.Commands.WebRequestSession]::new()
  $email = "outbox-$suffix@example.test"
  $password = 'E2E-only-password-2026'
  Invoke-RestMethod -Uri "$gatewayURL/v1/auth/register" -Method Post -ContentType 'application/json' -Body (@{ first_name = 'Outbox'; last_name = 'Recovery'; email = $email; password = $password } | ConvertTo-Json -Compress) -WebSession $session | Out-Null
  $login = Invoke-RestMethod -Uri "$gatewayURL/v1/auth/login" -Method Post -ContentType 'application/json' -Body (@{ email = $email; password = $password } | ConvertTo-Json -Compress) -WebSession $session
  $workspace = $login.user.workspace_id
  $workspaceHeaders = @{ 'X-Workspace-ID' = $workspace }
  $account = Invoke-RestMethod -Uri "$gatewayURL/v1/accounts" -Method Post -ContentType 'application/json' -Headers $workspaceHeaders -Body (@{ owner_name = 'Outbox recovery account'; currency = 'BRL' } | ConvertTo-Json -Compress) -WebSession $session
  docker compose -p $project -f docker-compose.yml -f $override stop redpanda | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'Could not stop disposable Redpanda for outbox recovery.' }
  try {
    $paymentResponse = Invoke-WebRequest -Uri "$gatewayURL/v1/payments" -Method Post -ContentType 'application/json' -Headers ($workspaceHeaders + @{ 'Idempotency-Key' = "outbox-$suffix" }) -Body (@{ account_id = $account.account_id; card_fingerprint = 'fp_demo_ok'; amount_cents = 1250; currency = 'BRL'; merchant_category = 'electronics' } | ConvertTo-Json -Compress) -WebSession $session -UseBasicParsing
    if ($paymentResponse.StatusCode -ne 201) { throw "Payment returned $($paymentResponse.StatusCode) while Kafka was unavailable." }
    $payment = $paymentResponse.Content | ConvertFrom-Json
    $traceId = $paymentResponse.Headers['X-Trace-ID']
    if ($traceId -notmatch '^[0-9a-f]{32}$') { throw "Gateway returned an invalid X-Trace-ID '$traceId'." }
    $outboxSQL = "SELECT COALESCE(published_at::text, '') FROM outbox WHERE key = '$($payment.payment_id)' AND topic = 'payments.events' ORDER BY id DESC LIMIT 1"
    $pending = ''
    for ($attempt = 0; $attempt -lt 20; $attempt++) {
      $pending = docker compose -p $project -f docker-compose.yml -f $override exec -T postgres psql -U postgres -d payments -At -c $outboxSQL
      if ($LASTEXITCODE -ne 0) { throw 'Could not inspect outbox during Kafka outage.' }
      if ($null -ne $pending) { break }
      Start-Sleep -Milliseconds 250
    }
    if ($pending.Trim()) { throw 'Outbox row was marked published while Redpanda was stopped.' }
  } finally {
    docker compose -p $project -f docker-compose.yml -f $override start redpanda | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Could not restart disposable Redpanda after outbox test.' }
  }
  $published = ''
  for ($attempt = 0; $attempt -lt 60; $attempt++) {
    $published = docker compose -p $project -f docker-compose.yml -f $override exec -T postgres psql -U postgres -d payments -At -c $outboxSQL
    if ($LASTEXITCODE -ne 0) { throw 'Could not verify outbox after Kafka recovery.' }
    if ($published.Trim()) { break }
    Start-Sleep -Seconds 1
  }
  if (-not $published.Trim()) { throw "Outbox did not publish payment $($payment.payment_id) after Redpanda recovered." }
  Write-Output "PASS: outbox published after Kafka recovery; trace $traceId."
  New-Item -ItemType Directory -Force -Path (Join-Path $testRoot 'e2e') | Out-Null
  Copy-Item -Path 'web/console/e2e/*.spec.ts' -Destination (Join-Path $testRoot 'e2e')
  $config = @"
import { defineConfig } from '@playwright/test'
export default defineConfig({
  testDir: '$($testRoot.Replace('\', '/'))/e2e',
  fullyParallel: true,
  reporter: 'list',
  use: { baseURL: 'http://127.0.0.1:$($ports.console)', trace: 'retain-on-failure', screenshot: 'only-on-failure' },
})
"@
  $configPath = Join-Path $testRoot 'playwright.config.mjs'
  Set-Content -LiteralPath $configPath -Value $config -Encoding utf8
  npm install --prefix $testRoot --no-save @playwright/test
  if ($LASTEXITCODE -ne 0) { throw 'Could not prepare isolated Playwright dependencies.' }
  & (Join-Path $testRoot 'node_modules/.bin/playwright.cmd') install chromium
  if ($LASTEXITCODE -ne 0) { throw 'Playwright Chromium installation failed.' }
  $env:E2E_LIVE_API = '1'
  & node (Join-Path $testRoot 'node_modules/@playwright/test/cli.js') test --config $configPath
  if ($LASTEXITCODE -ne 0) { throw 'Full-stack Playwright tests failed.' }
} finally {
  docker compose -p $project -f docker-compose.yml -f $override --profile local down -v --remove-orphans
  Remove-Item -LiteralPath $override -Force -ErrorAction SilentlyContinue
  if (Test-Path -LiteralPath $testRoot) { Remove-Item -LiteralPath $testRoot -Recurse -Force -ErrorAction SilentlyContinue }
  $env:E2E_GATEWAY_PROXY = $oldProxy
  $env:E2E_LIVE_API = $oldLive
  $env:E2E_MAILPIT_URL = $oldMailpitURL
  $env:AUTH_REQUIRE_EMAIL_VERIFICATION = $oldVerification
  $env:AUTH_RATE_LIMIT_PER_MINUTE = $oldAuthRateLimit
  $env:AUTH_SMTP_HOST = $oldSMTPHost
  $env:AUTH_SMTP_PORT = $oldSMTPPort
  $env:AUTH_SMTP_ALLOW_INSECURE = $oldSMTPInsecure
}
