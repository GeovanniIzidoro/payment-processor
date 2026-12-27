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
    $retryResponse = Invoke-WebRequest -Uri "$gatewayURL/v1/payments" -Method Post -ContentType 'application/json' -Headers ($workspaceHeaders + @{ 'Idempotency-Key' = "outbox-$suffix" }) -Body (@{ account_id = $account.account_id; card_fingerprint = 'fp_demo_ok'; amount_cents = 1250; currency = 'BRL'; merchant_category = 'electronics' } | ConvertTo-Json -Compress) -WebSession $session -UseBasicParsing
    $retryPayment = $retryResponse.Content | ConvertFrom-Json
    if ($retryResponse.StatusCode -ne 201 -or $retryPayment.payment_id -ne $payment.payment_id) { throw 'Retry with the same idempotency key did not return the original payment.' }
    $paymentCount = docker compose -p $project -f docker-compose.yml -f $override exec -T postgres psql -U postgres -d payments -At -c "SELECT count(*) FROM payments WHERE id='$($payment.payment_id)'"
    if ($LASTEXITCODE -ne 0 -or $paymentCount.Trim() -ne '1') { throw "Payment retry created a duplicate ledger row: $paymentCount" }
    Write-Output "PASS: payment retry returned the same ID $($payment.payment_id) and one ledger row."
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

  $reviewResponse = Invoke-WebRequest -Uri "$gatewayURL/v1/payments" -Method Post -ContentType 'application/json' -Headers ($workspaceHeaders + @{ 'Idempotency-Key' = "inbox-$suffix" }) -Body (@{ account_id = $account.account_id; card_fingerprint = 'fp_demo_review'; amount_cents = 150000; currency = 'BRL'; merchant_category = 'gift_cards' } | ConvertTo-Json -Compress) -WebSession $session -UseBasicParsing
  if ($reviewResponse.StatusCode -ne 201) { throw "Manual-review payment returned $($reviewResponse.StatusCode)." }
  $reviewPayment = $reviewResponse.Content | ConvertFrom-Json
  $inboxSQL = "SELECT payload::text FROM outbox WHERE key = '$($reviewPayment.payment_id)' AND topic='payments.events' ORDER BY id LIMIT 1"
  $eventPayload = ''
  $eventID = ''
  for ($attempt = 0; $attempt -lt 45; $attempt++) {
    $eventPayload = docker compose -p $project -f docker-compose.yml -f $override exec -T postgres psql -U postgres -d payments -At -c $inboxSQL
    if ($LASTEXITCODE -ne 0) { throw 'Could not read the investigator event for replay.' }
    if ($eventPayload.Trim()) {
      $eventData = $eventPayload | ConvertFrom-Json
      if ($eventData.event_version -ne 1) { throw "Unexpected payment event version '$($eventData.event_version)'" }
      $eventID = $eventData.event_id
      $stateSQL = "SELECT state FROM consumer_inbox WHERE consumer_name='investigator' AND event_id='$eventID'"
      $state = docker compose -p $project -f docker-compose.yml -f $override exec -T postgres psql -U postgres -d payments -At -c $stateSQL
      if ($LASTEXITCODE -ne 0) { throw 'Could not inspect investigator inbox.' }
      if ($null -ne $state -and $state.Trim() -eq 'completed') { break }
    }
    Start-Sleep -Seconds 1
  }
  if (-not $eventID -or $null -eq $state -or $state.Trim() -ne 'completed') { throw "Investigator did not complete event $eventID." }
  $eventPayload.Trim() | docker compose -p $project -f docker-compose.yml -f $override exec -T redpanda rpk topic produce payments.events --key $reviewPayment.payment_id
  if ($LASTEXITCODE -ne 0) { throw 'Could not publish duplicate investigator event.' }
  Start-Sleep -Seconds 2
  $attemptsSQL = "SELECT attempts FROM consumer_inbox WHERE consumer_name='investigator' AND event_id='$eventID'"
  $attempts = docker compose -p $project -f docker-compose.yml -f $override exec -T postgres psql -U postgres -d payments -At -c $attemptsSQL
  if ($LASTEXITCODE -ne 0 -or $attempts.Trim() -ne '1') { throw "Duplicate event was processed again (inbox attempts=$attempts)." }
  Write-Output "PASS: duplicate Kafka event $eventID was acknowledged without rerunning the investigation."

  $staleSQL = "UPDATE consumer_inbox SET state='processing', claim_until=now()-interval '1 second' WHERE consumer_name='investigator' AND event_id='$eventID'"
  docker compose -p $project -f docker-compose.yml -f $override exec -T postgres psql -U postgres -d payments -v ON_ERROR_STOP=1 -c $staleSQL | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'Could not prepare the stale inbox claim recovery scenario.' }
  $eventPayload.Trim() | docker compose -p $project -f docker-compose.yml -f $override exec -T redpanda rpk topic produce payments.events --key $reviewPayment.payment_id
  if ($LASTEXITCODE -ne 0) { throw 'Could not replay the event after expiring its inbox lease.' }
  $reprocessed = $false
  for ($attempt = 0; $attempt -lt 20; $attempt++) {
    $attempts = docker compose -p $project -f docker-compose.yml -f $override exec -T postgres psql -U postgres -d payments -At -c $attemptsSQL
    $state = docker compose -p $project -f docker-compose.yml -f $override exec -T postgres psql -U postgres -d payments -At -c $stateSQL
    if ($LASTEXITCODE -ne 0) { throw 'Could not verify stale inbox claim recovery.' }
    if ($attempts.Trim() -eq '2' -and $state.Trim() -eq 'completed') { $reprocessed = $true; break }
    Start-Sleep -Milliseconds 500
  }
  if (-not $reprocessed) { throw "Stale event claim was not reprocessed (attempts=$attempts, state=$state)." }
  Write-Output "PASS: expired inbox lease for $eventID was reclaimed and completed."

  $deniedResponse = Invoke-WebRequest -Uri "$gatewayURL/v1/payments" -Method Post -ContentType 'application/json' -Headers ($workspaceHeaders + @{ 'Idempotency-Key' = "reconcile-deny-$suffix" }) -Body (@{ account_id = $account.account_id; card_fingerprint = 'fp_stolen_card_001'; amount_cents = 7000; currency = 'BRL'; merchant_category = 'gift_cards' } | ConvertTo-Json -Compress) -WebSession $session -UseBasicParsing
  if ($deniedResponse.StatusCode -ne 201) { throw "Denied reconciliation fixture returned $($deniedResponse.StatusCode)." }
  $deniedPayment = $deniedResponse.Content | ConvertFrom-Json
  $deniedStatus = docker compose -p $project -f docker-compose.yml -f $override exec -T postgres psql -U postgres -d payments -At -c "SELECT status FROM payments WHERE id='$($deniedPayment.payment_id)'"
  if ($LASTEXITCODE -ne 0 -or $deniedStatus.Trim() -ne 'denied') { throw "Expected denied reconciliation fixture, got '$deniedStatus'." }

  $reconciliationSQL = @"
SELECT
  (SELECT COUNT(*) FROM payments p LEFT JOIN LATERAL (SELECT COUNT(*) n, COALESCE(SUM(CASE direction WHEN 'debit' THEN amount_cents ELSE -amount_cents END),0) balance FROM ledger_entries WHERE payment_id=p.id) e ON true WHERE (p.status='approved' AND (e.n<>2 OR e.balance<>0)) OR (p.status='denied' AND (e.n<>0 OR e.balance<>0))),
  (SELECT COUNT(*) FROM payments p WHERE p.status='manual_review' AND NOT EXISTS (SELECT 1 FROM reviews r WHERE r.payment_id=p.id)),
  (SELECT COUNT(*) FROM payments p WHERE (p.status='approved' AND p.processor_state<>'succeeded') OR (p.status IN ('denied','manual_review') AND p.processor_state<>'not_charged'));
"@
  $findings = docker compose -p $project -f docker-compose.yml -f $override exec -T postgres psql -U postgres -d payments -At -c $reconciliationSQL
  if ($LASTEXITCODE -ne 0 -or $findings.Trim() -ne '0|0|0') { throw "Ledger reconciliation failed: $findings" }
  Write-Output 'PASS: reconciliation found no ledger, review, or processor-state mismatches.'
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
