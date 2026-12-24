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
  docker compose -p $project @composeFiles --profile local down -v --remove-orphans
  if ($LASTEXITCODE -ne 0) { throw 'Could not clear the isolated demo stack.' }
  & (Join-Path $PSScriptRoot 'start-demo.ps1')
  if ($LASTEXITCODE -ne 0) { throw 'Could not recreate the demo stack.' }
} finally {
  $env:AUTH_REQUIRE_EMAIL_VERIFICATION = $oldRequireVerification
  $env:AUTH_SMTP_HOST = $oldSMTPHost
  $env:AUTH_SMTP_PORT = $oldSMTPPort
  $env:AUTH_SMTP_ALLOW_INSECURE = $oldSMTPInsecure
}
