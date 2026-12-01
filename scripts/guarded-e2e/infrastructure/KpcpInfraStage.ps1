#Requires -Version 7.2

function Write-KpcpAtomicJson {
    param([string]$Path,$Data)
    $temp = "$Path.$PID.$([guid]::NewGuid().ToString('N')).tmp"
    try {
        [IO.File]::WriteAllText($temp, ($Data | ConvertTo-Json -Depth 16 -Compress))
        for ($attempt=0; $attempt -lt 10; $attempt++) {
            try { [IO.File]::Move($temp,$Path,$true); return }
            catch [IO.IOException] { if ($attempt -eq 9) { throw }; Start-Sleep -Milliseconds 40 }
        }
    } finally {
        if ([IO.File]::Exists($temp)) { [IO.File]::Delete($temp) }
    }
}

function Read-KpcpJson {
    param([string]$Path)
    if ([IO.File]::Exists($Path)) { [IO.File]::ReadAllText($Path) | ConvertFrom-Json -AsHashtable -Depth 100 }
}

function Enter-KpcpTransition {
    param([string]$RunDirectory)
    $path = Join-Path $RunDirectory 'transition.lock'
    for ($attempt=0; $attempt -lt 40; $attempt++) {
        try { return [IO.File]::Open($path,[IO.FileMode]::OpenOrCreate,[IO.FileAccess]::ReadWrite,[IO.FileShare]::None) }
        catch [IO.IOException] { if ($attempt -eq 39) { throw }; Start-Sleep -Milliseconds 50 }
    }
}

function Get-KpcpPhase {
    if ($env:KPCP_INFRA_STAGE_NONCE -cnotmatch '^[0-9a-f]{32}$') {
        throw 'Start this stage through Invoke-KpcpInfraGuard.ps1.'
    }
    $phase = Read-KpcpJson $env:KPCP_INFRA_PHASE_FILE
    if ($phase.runId -cne $env:KPCP_INFRA_RUN_ID -or $phase.nonce -cne $env:KPCP_INFRA_STAGE_NONCE -or $phase.pid -ne $PID) {
        throw 'The stage does not own the currently recorded mutation boundary.'
    }
    $phase
}

function Test-KpcpStopRequest {
    $signal = Read-KpcpJson $env:KPCP_INFRA_STOP_FILE
    if ($signal -and $signal.runId -cne $env:KPCP_INFRA_RUN_ID) { throw 'Stop file ownership mismatch.' }
    [bool]$signal
}

function Assert-KpcpSafeBoundary {
    $phase = Get-KpcpPhase
    if ($phase.state -cne 'boundary') { throw 'The current mutation has not settled.' }
    if (Test-KpcpStopRequest) {
        $errorRecord = [OperationCanceledException]::new('The guard requested a cooperative stop.')
        $errorRecord.Data['KpcpStageNonce'] = $phase.nonce
        throw $errorRecord
    }
}

function Invoke-KpcpGuardedMutation {
    param(
        [Parameter(Mandatory)][Alias('Name')][ValidatePattern('^[A-Za-z0-9][A-Za-z0-9-]{0,79}$')][string]$KpcpOperationName,
        [Parameter(Mandatory)][Alias('Action')][scriptblock]$KpcpMutationAction
    )
    $kpcpTransition = Enter-KpcpTransition $env:KPCP_INFRA_RUN_DIRECTORY
    try {
        Assert-KpcpSafeBoundary
        $kpcpPhase = Get-KpcpPhase
        $kpcpPhase.state = 'mutation'
        $kpcpPhase.operation = $KpcpOperationName
        $kpcpPhase.startedAt = [DateTimeOffset]::UtcNow.ToString('o')
        Write-KpcpAtomicJson $env:KPCP_INFRA_PHASE_FILE $kpcpPhase
    } finally { $kpcpTransition.Dispose() }

    # A failure remains active in the lease until an operator reconciles the underlying operation.
    & $KpcpMutationAction

    $kpcpTransition = Enter-KpcpTransition $env:KPCP_INFRA_RUN_DIRECTORY
    try {
        $kpcpPhase = Get-KpcpPhase
        $kpcpPhase.state = 'boundary'
        $kpcpPhase.lastSettledOperation = $kpcpPhase.operation
        $kpcpPhase.settledAt = [DateTimeOffset]::UtcNow.ToString('o')
        $kpcpPhase.operation = $null
        Write-KpcpAtomicJson $env:KPCP_INFRA_PHASE_FILE $kpcpPhase
    } finally { $kpcpTransition.Dispose() }
    Assert-KpcpSafeBoundary
}
