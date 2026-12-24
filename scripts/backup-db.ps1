param([string]$Output = "backups/payments-$(Get-Date -Format 'yyyyMMdd-HHmmss').dump")
$ErrorActionPreference = 'Stop'
$target = [IO.Path]::GetFullPath($Output)
$root = (Get-Location).Path
if (-not $target.StartsWith($root, [StringComparison]::OrdinalIgnoreCase)) { throw 'Backup path must stay inside the repository.' }
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $target) | Out-Null
$tempName = 'payment-processor-backup-' + [guid]::NewGuid().ToString('N') + '.dump'
docker compose exec -T postgres sh -c "pg_dump -U postgres -d payments -Fc -f /tmp/$tempName"
if ($LASTEXITCODE -ne 0) { throw 'pg_dump failed.' }
try {
  docker compose cp "postgres:/tmp/$tempName" $target
  if ($LASTEXITCODE -ne 0) { throw 'Could not copy the database backup.' }
} finally { docker compose exec -T postgres rm -f "/tmp/$tempName" | Out-Null }
Write-Output "Database backup created: $target"
