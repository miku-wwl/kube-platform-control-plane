#Requires -Version 7.2
$ErrorActionPreference='Stop'
Assert-KpcpSafeBoundary
$run=(Get-Location).ProviderPath
$plan=Read-KpcpJson (Join-Path $run 'inputs.json')
$online=Read-KpcpJson (Join-Path $run 'core-and-recovery-passed.json')
$completion=Read-KpcpJson (Join-Path $run 'core-closing-checkpoint.json')
$mirror=Read-KpcpJson (Join-Path $run 'provider-mirror-released.json')
$driver=Read-KpcpJson (Join-Path $run 'acceptance-driver.json')
if ($plan.lane -cne 'Core' -or $plan.config -cne $env:KPCP_E2E_CONFIG -or $completion.onlineGuardRunId -cne $online.guardRunId -or
    $completion.sourceSHA -cne $driver.imagesSourceSHA256 -or $online.sourceSHA -cne $driver.imagesSourceSHA256 -or
    $mirror.runId -cne $online.guardRunId -or !$mirror.unmounted -or
    $completion.onlineClosureSHA256 -cne (Get-FileHash -LiteralPath (Join-Path $run 'core-and-recovery-passed.json')).Hash -or
    $completion.onlineGuardEventsSHA256 -cne (Get-FileHash -LiteralPath $completion.onlineGuardEvents).Hash -or
    $online.acceptanceSHA256 -cne (Get-FileHash -LiteralPath (Join-Path $run 'acceptance.log')).Hash) {
    throw 'The finalization is not bound to the completed candidate online lifecycle.'
}
Write-KpcpAtomicJson (Join-Path $run 'core-finalization-admitted.json') @{
    onlineGuardRunId=$online.guardRunId; guardRunId=$env:KPCP_INFRA_RUN_ID; sourceSHA=$online.sourceSHA
    onlineAcceptanceSHA256=$online.acceptanceSHA256; onlineClosureSHA256=$completion.onlineClosureSHA256
}
$reused=Read-KpcpJson (Join-Path $run 'core-closing-static-reuse.json')
if ($reused) {
    $checks=Read-KpcpJson (Join-Path $run 'static-checks.json')
    if ($reused.onlineGuardRunId -cne $online.guardRunId -or $reused.sourceSHA -cne $online.sourceSHA -or
        $reused.configSHA256 -cne $driver.stageConfigSHA256 -or $checks.Count -ne 11 -or
        $reused.guardEventsSHA256 -cne (Get-FileHash -LiteralPath $reused.guardEvents).Hash -or
        $reused.startupSHA256 -cne (Get-FileHash -LiteralPath (Join-Path $run 'target-startup.log')).Hash -or
        $reused.staticSHA256 -cne (Get-FileHash -LiteralPath (Join-Path $run 'static-checks.json')).Hash) {
        throw 'The earlier same-candidate startup and static evidence has changed.'
    }
    foreach ($name in $checks.Keys) {
        if ($checks[$name].exitCode -ne 0 -or
            $checks[$name].logSHA256 -cne (Get-FileHash -LiteralPath (Join-Path $run "$name.static.log")).Hash) {
            throw "Static check $name no longer matches its original result."
        }
    }
} else {
    & (Join-Path $PSScriptRoot 'Verify-CoreStartup.ps1')
    & (Join-Path $PSScriptRoot 'Static.ps1')
}
& $completion.ownedBootstrapStage
& (Join-Path $PSScriptRoot 'Cleanup.ps1')
