#Requires -Version 7.2
[CmdletBinding()]
param([Parameter(Mandatory)][string]$Stage)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'KpcpInfraStage.ps1')
$lease = Read-KpcpJson $env:KPCP_INFRA_LEASE
if (!$lease -or $lease.runId -cne $env:KPCP_INFRA_RUN_ID -or
    $lease.stageNonce -cne $env:KPCP_INFRA_STAGE_NONCE -or $lease.runDirectory -cne $env:KPCP_INFRA_RUN_DIRECTORY) {
    throw 'The stage requires its live guard lease.'
}
$ownProcess = Get-Process -Id $PID
$phase = [ordered]@{runId=$lease.runId;nonce=$lease.stageNonce;pid=$PID;processStarted=$ownProcess.StartTime.ToUniversalTime().ToString('o');
    state='boundary';operation=$null;lastSettledOperation=$null}
Write-KpcpAtomicJson $env:KPCP_INFRA_PHASE_FILE $phase
try {
    Assert-KpcpSafeBoundary
    & $Stage
    Assert-KpcpSafeBoundary
    $outcome = 'completed'
    $code = 0
} catch [OperationCanceledException] {
    if ($_.Exception.Data['KpcpStageNonce'] -cne $lease.stageNonce -or (Get-KpcpPhase).state -cne 'boundary' -or !(Test-KpcpStopRequest)) {
        throw
    }
    $outcome = 'cooperative-stop'
    $code = 75
}
Write-KpcpAtomicJson $env:KPCP_INFRA_RESULT_FILE ([ordered]@{
    runId=$lease.runId;nonce=$lease.stageNonce;pid=$PID;outcome=$outcome;time=[DateTimeOffset]::UtcNow.ToString('o')
})
exit $code
