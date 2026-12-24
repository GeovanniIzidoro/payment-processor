param([Parameter(Mandatory=$true)][string]$Backup)
$ErrorActionPreference = 'Stop'
$source = (Resolve-Path -LiteralPath $Backup).Path
$confirm = Read-Host "This replaces the local payments database from '$source'. Type RESTORE to continue"
if ($confirm -cne 'RESTORE') { throw 'Restore cancelled.' }
$tempName = 'payment-processor-restore-' + [guid]::NewGuid().ToString('N') + '.dump'
docker compose cp $source "postgres:/tmp/$tempName"
if ($LASTEXITCODE -ne 0) { throw 'Could not copy backup into Postgres container.' }
try {
  docker compose exec -T postgres pg_restore -U postgres -d payments --clean --if-exists --no-owner "/tmp/$tempName"
  if ($LASTEXITCODE -ne 0) { throw 'pg_restore failed.' }
} finally { docker compose exec -T postgres rm -f "/tmp/$tempName" | Out-Null }
Write-Output 'Database restore completed.'
