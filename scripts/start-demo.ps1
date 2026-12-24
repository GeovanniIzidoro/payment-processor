$ErrorActionPreference = 'Stop'
$project = 'payment-processor-demo'
$composeFiles = @('-f', 'docker-compose.yml', '-f', 'deploy/demo-compose.override.yml')
$oldRequireVerification = $env:AUTH_REQUIRE_EMAIL_VERIFICATION
$oldSMTPHost = $env:AUTH_SMTP_HOST
$oldSMTPPort = $env:AUTH_SMTP_PORT
$oldSMTPInsecure = $env:AUTH_SMTP_ALLOW_INSECURE
$env:AUTH_REQUIRE_EMAIL_VERIFICATION = 'false'
$env:AUTH_SMTP_HOST = 'mailpit'
$env:AUTH_SMTP_PORT = '1025'
$env:AUTH_SMTP_ALLOW_INSECURE = 'true'
try {
  docker compose -p $project @composeFiles --profile local up --build -d
  if ($LASTEXITCODE -ne 0) { throw 'Could not start the isolated demo stack.' }
  $ready = $false
  for ($attempt = 0; $attempt -lt 90; $attempt++) {
    try {
      Invoke-WebRequest -Uri 'http://127.0.0.1:28080/healthz' -TimeoutSec 2 -UseBasicParsing | Out-Null
      Invoke-WebRequest -Uri 'http://127.0.0.1:23001/' -TimeoutSec 2 -UseBasicParsing | Out-Null
      $ready = $true
      break
    } catch { Start-Sleep -Seconds 2 }
  }
  if (-not $ready) { docker compose -p $project @composeFiles logs --tail=100; throw 'Demo stack did not become ready.' }

  $web = New-Object Microsoft.PowerShell.Commands.WebRequestSession
  $email = 'demo.operator@flowstate.local'
  $password = 'Flowstate-Demo-2026!Test'
  $created = $false
  try {
    Invoke-RestMethod -Method Post -Uri 'http://127.0.0.1:28080/v1/auth/register' -ContentType 'application/json' -Body (@{ first_name='Demo'; last_name='Operator'; email=$email; password=$password } | ConvertTo-Json) -WebSession $web | Out-Null
    $created = $true
  } catch { $created = $false }
  $login = Invoke-RestMethod -Method Post -Uri 'http://127.0.0.1:28080/v1/auth/login' -ContentType 'application/json' -Body (@{ email=$email; password=$password } | ConvertTo-Json) -WebSession $web
  if ($created) {
    $workspace = $login.user.workspace_id
    $headers = @{ 'X-Workspace-ID' = $workspace }
    $account = Invoke-RestMethod -Method Post -Uri 'http://127.0.0.1:28080/v1/accounts' -ContentType 'application/json' -Headers $headers -WebSession $web -Body (@{ owner_name='Demo Synthetic Account'; currency='BRL' } | ConvertTo-Json)
    $examples = @(
      @{ card_fingerprint='fp_demo_ok'; amount_cents=5000; category='electronics' },
      @{ card_fingerprint='fp_stolen_card_001'; amount_cents=7000; category='gift_cards' },
      @{ card_fingerprint='fp_demo_review'; amount_cents=150000; category='gift_cards' }
    )
    foreach ($example in $examples) {
      $headers['Idempotency-Key'] = 'demo-' + [guid]::NewGuid().ToString('N')
      $body = @{ account_id=$account.account_id; card_fingerprint=$example.card_fingerprint; amount_cents=$example.amount_cents; currency='BRL'; merchant_category=$example.category } | ConvertTo-Json
      Invoke-RestMethod -Method Post -Uri 'http://127.0.0.1:28080/v1/payments' -ContentType 'application/json' -Headers $headers -WebSession $web -Body $body | Out-Null
    }
  }
  Write-Output 'Demo ready: http://localhost:23001'
  Write-Output 'Login: demo.operator@flowstate.local / Flowstate-Demo-2026!Test'
  Write-Output 'Observability: Grafana http://localhost:23000 · Jaeger http://localhost:26686 · Mailpit http://localhost:28025'
} finally {
  $env:AUTH_REQUIRE_EMAIL_VERIFICATION = $oldRequireVerification
  $env:AUTH_SMTP_HOST = $oldSMTPHost
  $env:AUTH_SMTP_PORT = $oldSMTPPort
  $env:AUTH_SMTP_ALLOW_INSECURE = $oldSMTPInsecure
}
