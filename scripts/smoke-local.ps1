$ErrorActionPreference = 'Stop'
$checks = @(
  @{ Name = 'Console'; Url = 'http://localhost:3001/' },
  @{ Name = 'Gateway'; Url = 'http://localhost:8080/healthz' },
  @{ Name = 'Grafana'; Url = 'http://localhost:3000/api/health' },
  @{ Name = 'Jaeger'; Url = 'http://localhost:16686/' }
)
$failed = @()
foreach ($check in $checks) {
  try {
    $response = Invoke-WebRequest -Uri $check.Url -TimeoutSec 8 -UseBasicParsing
    if ($response.StatusCode -ge 200 -and $response.StatusCode -lt 400) { Write-Output "PASS $($check.Name) $($response.StatusCode)" }
    else { Write-Output "FAIL $($check.Name) $($response.StatusCode)"; $failed += $check.Name }
  } catch { Write-Output "FAIL $($check.Name): $($_.Exception.Message)"; $failed += $check.Name }
}
if ($failed.Count) { throw "Smoke checks failed: $($failed -join ', ')" }
