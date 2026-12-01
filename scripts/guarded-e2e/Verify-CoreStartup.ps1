#Requires -Version 7.2
$ErrorActionPreference = 'Stop'
Assert-KpcpSafeBoundary
$run = (Get-Location).ProviderPath
$plan = Read-KpcpJson (Join-Path $run 'inputs.json')
$paired = Read-KpcpJson (Join-Path $run 'core-and-recovery-passed.json')
$binary = Join-Path $plan.originalRun 'acceptance.test.exe'
$driver = Read-KpcpJson (Join-Path $plan.originalRun 'acceptance-driver.json')
$closing = Read-KpcpJson (Join-Path $run 'core-finalization-admitted.json')
$pairedID = if ($closing.guardRunId -ceq $env:KPCP_INFRA_RUN_ID -and $closing.sourceSHA -ceq $paired.sourceSHA) {
    $closing.onlineGuardRunId
} else { $env:KPCP_INFRA_RUN_ID }
if ($paired.guardRunId -cne $pairedID -or (Get-FileHash -LiteralPath $binary).Hash -ine $driver.sha256 -or
    $paired.sourceSHA -cne $driver.imagesSourceSHA256) { throw 'The original startup driver is not bound to this candidate.' }
$env:KPCP_E2E_EVIDENCE_DIR = Join-Path $run 'receipts'
$env:KPCP_SOURCE_SHA = $paired.sourceSHA
Invoke-KpcpGuardedMutation -Name 'verify-target-startup-on-controller-image' -Action {
    Push-Location (Join-Path $plan.repo 'e2e')
    try {
        $testArgs = @('-test.run=^TestTargetStartupRejectsInvalidBinding$','-test.v','-test.count=1','-test.timeout=4m')
        & $binary @testArgs 2>&1 |
            Tee-Object -FilePath (Join-Path $run 'target-startup.log')
        if ($LASTEXITCODE) { throw 'The real candidate Controller startup rejection failed.' }
        $log = Get-Content -LiteralPath (Join-Path $run 'target-startup.log') -Raw
        if ($log -notmatch '(?m)^--- PASS: TestTargetStartupRejectsInvalidBinding \(' -or
            [regex]::Matches($log,'(?m)^\s+--- PASS: TestTargetStartupRejectsInvalidBinding/').Count -ne 4) {
            throw 'The exact startup rejection matrix did not complete four cases.'
        }
    } finally { Pop-Location }
}
