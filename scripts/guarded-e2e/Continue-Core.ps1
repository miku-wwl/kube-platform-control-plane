#Requires -Version 7.2
$ErrorActionPreference = 'Stop'
Assert-KpcpSafeBoundary
$run = (Get-Location).ProviderPath
$plan = Read-KpcpJson (Join-Path $run 'inputs.json')
$images = Read-KpcpJson (Join-Path $run 'images/images.json')
$driver = Read-KpcpJson (Join-Path $run 'acceptance-driver.json')
$filter = '^TestCoreContinuation$'
if ($plan.config -cne $env:KPCP_E2E_CONFIG -or !$driver.sha256 -or $driver.filter -cne $filter -or
    $driver.imagesSourceSHA256 -cne $images.workingSourceSHA256 -or
    (Get-FileHash -LiteralPath $driver.path).Hash -ine $driver.sha256) { throw 'Core Driver and admitted configuration identities differ.' }

$env:KPCP_CORE_CONTINUATION = $plan.coreCheckpoint
$env:KPCP_E2E_EVIDENCE_DIR = Join-Path $run 'receipts'
$env:KPCP_SOURCE_SHA = $images.workingSourceSHA256
$env:KPCP_TEST_LOCALSTACK_ENDPOINT = 'http://127.0.0.1:4566'
Invoke-KpcpGuardedMutation -Name 'resume-exact-core-and-recovery-gates' -Action {
    Push-Location (Join-Path $plan.repo 'e2e')
    try {
        $binary = $driver.path
        $arguments = @("-test.run=$filter",'-test.v','-test.count=1','-test.timeout=75m')
        & $binary @arguments 2>&1 |
            Tee-Object -FilePath (Join-Path $run 'acceptance.log')
        $exitCode = $LASTEXITCODE
        if ($exitCode) { throw 'The live continuation failed. Retain the fixture and Guard lease.' }
        if (Test-KpcpStopRequest) {
            # The installed Guard checks unfinished Jobs before releasing this lease.
            Write-KpcpAtomicJson (Join-Path $run 'cooperative-stop.json') @{
                runId=$env:KPCP_INFRA_RUN_ID; liveChecksResumable=$true; exitCode=$exitCode
            }
            return
        }
        $log = Get-Content -LiteralPath (Join-Path $run 'acceptance.log') -Raw
        $allLog = $log
        if ($plan.completedCoreSegment) {
            $previous = Read-KpcpJson (Join-Path $run 'prior-core-segment.json')
            $previousLog = Join-Path $plan.completedCoreSegment 'acceptance.log'
            if ($previous.sourceSHA -cne $images.workingSourceSHA256 -or
                (Get-FileHash -LiteralPath $previousLog).Hash -cne $previous.acceptanceSHA256) {
                throw 'The earlier stopped segment does not match this candidate.'
            }
            $allLog += [Environment]::NewLine + (Get-Content -LiteralPath $previousLog -Raw)
        }
        $required = @('A_ContextDrift/target','A_ContextDrift/backend','A_ContextDrift/runner','A_ContextDrift/inputs','A_ContextDrift/profile',
            'B_TerminalIdentity/run-uid','B_TerminalIdentity/job-uid','B_TerminalIdentity/operation','B_TerminalIdentity/plan-uid','B_TerminalIdentity/plan-digest',
            'B_PartialUpload','B_SnapshotDrift','E_WrongAccount','E_GitOutage','E_ForeignJob',
            'F01_PartialDestroyApply','F02_F03_MissingDestroyTerminal','E04_AmbiguousApply','E05_PartialApply',
            'RecoveryClosure/f-partial','RecoveryClosure/f-terminal','RecoveryClosure/e-ambiguous','RecoveryClosure/e-partial',
            'F_ApplySucceededBeforeConvergence','InfrastructureUpdate','F_DestroyFinalizer')
        foreach ($case in $required) {
            if ($allLog -notmatch ('(?m)^\s*--- PASS: TestCoreContinuation/' + [regex]::Escape($case) + ' \(')) {
                throw "The continuation did not pass $case."
            }
        }
        if ($log -notmatch '(?m)^--- PASS: TestCoreContinuation \(') { throw 'The continuation did not complete.' }
        $closed = @(Get-ChildItem -LiteralPath $env:KPCP_E2E_EVIDENCE_DIR -File -Filter '*-core-continuation-closed.json')
        if ($closed.Count -ne 1 -or (Read-KpcpJson $closed[0].FullName).evidence.guardRunID -cne $env:KPCP_INFRA_RUN_ID) {
            throw 'The live closure receipt is absent or belongs to another Guard run.'
        }
        Write-KpcpAtomicJson (Join-Path $run 'core-and-recovery-passed.json') @{
            guardRunId=$env:KPCP_INFRA_RUN_ID; sourceSHA=$images.workingSourceSHA256; cases=$required
            acceptanceSHA256=(Get-FileHash -LiteralPath (Join-Path $run 'acceptance.log')).Hash
            closureSHA256=(Get-FileHash -LiteralPath $closed[0].FullName).Hash; previousSegment=$plan.completedCoreSegment
        }
    } finally { Pop-Location }
}
