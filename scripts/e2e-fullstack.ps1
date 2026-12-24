$ErrorActionPreference = 'Stop'
$project = 'payment-processor-e2e-local'
$override = Join-Path ([IO.Path]::GetTempPath()) ("payment-processor-e2e-" + [guid]::NewGuid().ToString('N') + '.yml')
$testRoot = Join-Path ([IO.Path]::GetTempPath()) ("payment-processor-playwright-" + [guid]::NewGuid().ToString('N'))
$compose = @'
services:
  postgres:
    ports: !override ["127.0.0.1:25432:5432"]
  redpanda:
    ports: !override ["127.0.0.1:29092:19092"]
  fraud:
    ports: !override ["127.0.0.1:29002:9002"]
  ledger:
    ports: !override ["127.0.0.1:29001:9001"]
  gateway:
    ports: !override ["127.0.0.1:28080:8080"]
  mailpit:
    ports: !override ["127.0.0.1:28025:8025"]
  console:
    ports: !override ["127.0.0.1:23001:80"]
  prometheus:
    ports: !override ["127.0.0.1:29090:9090"]
  grafana:
    ports: !override ["127.0.0.1:23000:3000"]
  jaeger:
    ports: !override
      - "127.0.0.1:26686:16686"
      - "127.0.0.1:24317:4317"
      - "127.0.0.1:24318:4318"
'@
Set-Content -LiteralPath $override -Value $compose -Encoding utf8
$oldProxy = $env:E2E_GATEWAY_PROXY
$oldLive = $env:E2E_LIVE_API
$oldVerification = $env:AUTH_REQUIRE_EMAIL_VERIFICATION
$oldSMTPHost = $env:AUTH_SMTP_HOST
$oldSMTPPort = $env:AUTH_SMTP_PORT
$oldSMTPInsecure = $env:AUTH_SMTP_ALLOW_INSECURE
$env:E2E_GATEWAY_PROXY = 'http://127.0.0.1:28080'
$env:E2E_LIVE_API = '1'
$env:AUTH_REQUIRE_EMAIL_VERIFICATION = 'false'
$env:AUTH_SMTP_HOST = 'mailpit'
$env:AUTH_SMTP_PORT = '1025'
$env:AUTH_SMTP_ALLOW_INSECURE = 'true'
try {
  docker compose -p $project -f docker-compose.yml -f $override --profile local up --build -d
  if ($LASTEXITCODE -ne 0) { throw 'Could not start the disposable full stack.' }
  $ready = $false
  for ($attempt = 0; $attempt -lt 90; $attempt++) {
    try {
      Invoke-WebRequest -Uri 'http://127.0.0.1:28080/healthz' -TimeoutSec 2 -UseBasicParsing | Out-Null
      Invoke-WebRequest -Uri 'http://127.0.0.1:23001/' -TimeoutSec 2 -UseBasicParsing | Out-Null
      $ready = $true
      break
    } catch { Start-Sleep -Seconds 2 }
  }
  if (-not $ready) { docker compose -p $project -f docker-compose.yml -f $override logs --tail=100; throw 'Disposable stack did not become ready.' }
  New-Item -ItemType Directory -Force -Path (Join-Path $testRoot 'e2e') | Out-Null
  Copy-Item -Path 'web/console/e2e/*.spec.ts' -Destination (Join-Path $testRoot 'e2e')
  $config = @"
import { defineConfig } from '@playwright/test'
export default defineConfig({
  testDir: '$($testRoot.Replace('\', '/'))/e2e',
  fullyParallel: true,
  reporter: 'list',
  use: { baseURL: 'http://127.0.0.1:23001', trace: 'retain-on-failure', screenshot: 'only-on-failure' },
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
  $env:AUTH_REQUIRE_EMAIL_VERIFICATION = $oldVerification
  $env:AUTH_SMTP_HOST = $oldSMTPHost
  $env:AUTH_SMTP_PORT = $oldSMTPPort
  $env:AUTH_SMTP_ALLOW_INSECURE = $oldSMTPInsecure
}
