#Requires -Version 7.2
[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidateSet('Core','Recovery','Halter')][string]$Lane,
    [Parameter(Mandatory)][string]$RunDirectory,
    [Parameter(Mandatory)][string]$FixtureRepository,
    [Parameter(Mandatory)][ValidatePattern('^[a-f0-9]{40}$')][string]$SourceRevision,
    [ValidatePattern('^[a-f0-9]{40}$')][string]$PartialRevision,
    [ValidatePattern('^[a-f0-9]{40}$')][string]$AlternateRevision,
    [Parameter(Mandatory)][string]$ProviderMirror,
    [string]$HalterSourceRepository,
    [string]$RawfileChart,
    [string]$CompletedRecoveryRun,
    [string]$CompletedImmutableBaseline,
    [string]$CompletedCoreRun,
    [string]$InfrastructureDirectory = 'D:\DockerDesktop\host-infra'
)
$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).ProviderPath
$infra = (Resolve-Path -LiteralPath $InfrastructureDirectory).ProviderPath
$guard = Join-Path $infra 'Invoke-KpcpInfraGuard.ps1'
$fixture = (Resolve-Path -LiteralPath $FixtureRepository).ProviderPath
$mirror = (Resolve-Path -LiteralPath $ProviderMirror).ProviderPath
$run = [IO.Path]::GetFullPath($RunDirectory)
if ($Lane -eq 'Halter' -and (!$HalterSourceRepository -or !$RawfileChart -or !$CompletedCoreRun)) {
    throw 'Halter requires the completed Core run, reviewed local Halter Git source, and pinned Rawfile chart.'
}
$halterSource = if ($HalterSourceRepository) { (Resolve-Path -LiteralPath $HalterSourceRepository).ProviderPath }
$chartPath = if ($RawfileChart) { (Resolve-Path -LiteralPath $RawfileChart).ProviderPath }
$recoveryProof = if ($CompletedRecoveryRun) { (Resolve-Path -LiteralPath $CompletedRecoveryRun).ProviderPath }
$immutableBaseline = if ($CompletedImmutableBaseline) { (Resolve-Path -LiteralPath $CompletedImmutableBaseline).ProviderPath }
$coreProof = $null
if ($Lane -eq 'Halter') {
    $coreRun = (Resolve-Path -LiteralPath $CompletedCoreRun).ProviderPath
    $coreInput = Get-Content -LiteralPath (Join-Path $coreRun 'inputs.json') -Raw | ConvertFrom-Json
    $coreLog = Get-Content -LiteralPath (Join-Path $coreRun 'acceptance.log') -Raw
    $native = Get-Content -LiteralPath (Join-Path $coreRun 'native-lock.log') -Raw
    $coreGuard = Get-Content -LiteralPath ($coreRun + '.guard.log') -Raw
    $coreImage = Get-Content -LiteralPath (Join-Path $coreRun 'images/images.json') -Raw | ConvertFrom-Json
    $completed = $coreRun
    $guardCompleted = $coreGuard -match '(?m)^GUARD_RUN=COMPLETED\.'
    if (!$guardCompleted -and (Test-Path -LiteralPath ($coreRun + '-finish/core-checkpoint.json'))) {
        $finish = $coreRun + '-finish'
        $checkpoint = Get-Content -LiteralPath (Join-Path $finish 'core-checkpoint.json') -Raw | ConvertFrom-Json
        $finishGuard = Get-Content -LiteralPath ($finish + '.guard.log') -Raw
        $driver = Get-Content -LiteralPath (Join-Path $coreRun 'acceptance-driver.json') -Raw | ConvertFrom-Json
        $coreLease = [regex]::Match($coreGuard,'guard\\(\d{8}-\d{6}-[a-f0-9]{8})\\events\.jsonl')
        if (!$coreLease.Success -or $coreGuard -notmatch '(?m)^E2E_PREFLIGHT=GO\.' -or
            (Test-Path -LiteralPath (Join-Path $infra "guard/$($coreLease.Groups[1].Value)/stop.json")) -or
            $finishGuard -notmatch '(?m)^GUARD_RUN=COMPLETED\.' -or !$checkpoint.guardRunId -or
            !$finishGuard.Contains($checkpoint.guardRunId) -or $checkpoint.originalRun -cne $coreRun -or
            $checkpoint.workingSourceSHA256 -cne $coreImage.workingSourceSHA256 -or
            $checkpoint.controller -cne $coreImage.images.controller -or $checkpoint.runner -cne $coreImage.images.runner -or
            $checkpoint.driverSHA256 -cne $driver.sha256 -or !$checkpoint.businessNamespaceAbsent -or !$checkpoint.businessBucketsAbsent -or
            $checkpoint.acceptanceSHA256 -cne (Get-FileHash -LiteralPath (Join-Path $coreRun 'acceptance.log')).Hash -or
            $checkpoint.nativeSHA256 -cne (Get-FileHash -LiteralPath (Join-Path $coreRun 'native-lock.log')).Hash -or
            $checkpoint.startupSHA256 -cne (Get-FileHash -LiteralPath (Join-Path $finish 'target-startup.log')).Hash) {
            throw 'The Core continuation does not match its sealed lifecycle and startup evidence.'
        }
        $completed = $finish
        $guardCompleted = $true
    }
    $startup = Get-Content -LiteralPath (Join-Path $completed 'target-startup.log') -Raw
    $coreStatic = Get-Content -LiteralPath (Join-Path $completed 'static-checks.json') -Raw | ConvertFrom-Json -AsHashtable
    $coreCleanup = Get-Content -LiteralPath (Join-Path $completed 'cleanup.json') -Raw | ConvertFrom-Json
    $required = @('A_ExactApproval','C_RestartRecovery','NoChange',
        'E_FailClosed','FinalSafety/A_ContextDrift','FinalSafety/B_TerminalIdentity','FinalSafety/B_PartialUpload',
        'FinalSafety/B_SnapshotDrift','FinalSafety/E_WrongAccount','FinalSafety/E_GitOutage',
        'FinalSafety/E_ForeignJob','FinalSafety/F_ApplySucceededBeforeConvergence',
        'FinalSafety/InfrastructureUpdate','F_DestroyFinalizer')
    $missing = @($required | Where-Object {
        $coreLog -notmatch ('(?m)^\s*--- PASS: TestLifecycle/' + [regex]::Escape($_) + ' \(')
    })
    $coreClusters = @($coreInput.management,$coreInput.target | Where-Object { $_ })
    $dualTargetVerified = $coreLog -match '(?m)^\s*--- PASS: TestLifecycle/D_MultiTarget \(' -or
        ($coreLog -match 'dual-target isolation was verified on the same Controller and Runner manifests' -and
        (Test-Path -LiteralPath (Join-Path $coreRun 'multi-target-baseline-reused.json')))
    $immutableBaselineVerified = $coreLog -match '(?m)^\s*--- PASS: TestLifecycle/B_ImmutableEvidence \(' -or
        ($coreLog -match 'baseline immutable evidence bound to the same Controller and Runner manifests' -and
        (Test-Path -LiteralPath (Join-Path $coreRun 'immutable-baseline-reused.json')))
    $integratedRecovery = $coreLog -match '(?m)^\s*--- PASS: TestLifecycle/FinalSafety/F04_RecoveryAndCleanup \(' -and
        $coreLog -match '(?m)^\s*--- PASS: TestLifecycle/FinalSafety/F_ApplySucceededBeforeConvergence \('
    $reusedRecovery = $coreLog -match 'covered by the admitted separate run with identical Controller and Runner manifests' -and
        (Test-Path -LiteralPath (Join-Path $coreRun 'recovery-evidence-reused.json'))
    if ($coreInput.lane -cne 'Core' -or $coreInput.source -cne $SourceRevision -or
        !$guardCompleted -or
        (($coreCleanup.clusters.cluster | Sort-Object) -join '|') -cne (($coreClusters | Sort-Object) -join '|') -or
        @($coreCleanup.clusters | Where-Object {!$_.allNodesAbsent}).Count -or
        $native -notmatch '(?m)^--- PASS: TestLocalStackIntegration \(' -or
        $startup -notmatch '(?m)^--- PASS: TestTargetStartupRejectsInvalidBinding \(' -or
        $coreLog -notmatch '(?m)^--- PASS: TestLifecycle \(' -or $missing.Count -or
        (!$integratedRecovery -and !$reusedRecovery) -or !$immutableBaselineVerified -or !$dualTargetVerified -or $coreStatic.Count -ne 11 -or
        @($coreStatic.Values | Where-Object {$_.exitCode -ne 0}).Count) {
        throw 'The selected Core run lacks completed live A–F, recovery, static, or cleanup evidence.'
    }
    $coreProof = [ordered]@{
        workingSourceSHA256=$coreImage.workingSourceSHA256; images=$coreImage.images
        lifecycle=[IO.Path]::GetFileName($coreRun); completedBy=[IO.Path]::GetFileName($completed)
        acceptanceSHA256=(Get-FileHash -LiteralPath (Join-Path $coreRun 'acceptance.log')).Hash
    }
}
if (Test-Path -LiteralPath $run) { throw 'Use a new private run directory.' }
if ($Lane -in 'Core','Recovery' -and (!$PartialRevision -or !$AlternateRevision)) {
    throw 'Core and Recovery require the existing partial fixture and alternate commit.'
}
if ((docker.exe context show) -cne 'desktop-linux' -or $LASTEXITCODE) { throw 'The admitted Docker context must be desktop-linux.' }
$null = New-Item -ItemType Directory -Path $run
$owner = [Security.Principal.WindowsIdentity]::GetCurrent().User
$system = [Security.Principal.SecurityIdentifier]::new('S-1-5-18')
$acl = [Security.AccessControl.DirectorySecurity]::new()
$acl.SetAccessRuleProtection($true,$false)
foreach ($principal in @($owner,$system)) {
    $acl.AddAccessRule([Security.AccessControl.FileSystemAccessRule]::new(
        $principal,'FullControl','ContainerInherit,ObjectInherit','None','Allow'
    ))
}
Set-Acl -LiteralPath $run -AclObject $acl
$token = [guid]::NewGuid().ToString('N').Substring(0,8)
$management = "kpcp-cont-$token-m"
$target = "kpcp-cont-$token-t"
$guarded = Join-Path $PSScriptRoot 'guarded-e2e'
$config = Join-Path $run 'e2e.json'
$scope = Join-Path $run 'relay.scope'
$fault = Join-Path $run 'relay.fault'
$relay = $null

$plan = [ordered]@{
    lane=$Lane; repo=$repo; infra=$infra; run=$run; fixture=$fixture; mirror=$mirror
    management=$management; target=$target; source=$SourceRevision; partial=$PartialRevision; alternate=$AlternateRevision
    config=$config; scope=$scope; fault=$fault; owner=$token; halterSource=$halterSource; rawfileChart=$chartPath; recoveryProof=$recoveryProof; coreProof=$coreProof; immutableBaseline=$immutableBaseline
}
$plan | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $run 'inputs.json') -Encoding utf8NoBOM
$options = @{
    Cluster=$management; SecondCluster=$target; WorkingDirectory=$run; E2EConfigPath=$config
    ProbeNamespace='guard-probe'; ProbePod='localstack-probe'
    BootstrapFile=(Join-Path $guarded 'Bootstrap.ps1')
    StageFile=@((Join-Path $guarded 'Acceptance.ps1'), (Join-Path $guarded 'Cleanup.ps1'))
    PlannedNodeCount=2; EstimatedWindowsGiB=2; EstimatedWslGiB=2.5; EstimatedGrowthGiB=15
}
if ($Lane -eq 'Core') {
    $options.StageFile=@((Join-Path $guarded 'Acceptance.ps1'),(Join-Path $guarded 'Static.ps1'),(Join-Path $guarded 'Cleanup.ps1'))
}
if ($Lane -eq 'Halter') {
    $options.StageFile=@((Join-Path $guarded 'Prepare-Halter.ps1'),(Join-Path $guarded 'Acceptance.ps1'),(Join-Path $guarded 'Cleanup.ps1'))
    $options.PlannedNodeCount=5
    $options.EstimatedWindowsGiB=2.5
    $options.EstimatedWslGiB=3
    $options.EstimatedGrowthGiB=20
}
try {
    if ($Lane -in 'Core','Recovery','Halter') {
        if (Get-NetTCPConnection -State Listen -LocalPort 14566 -ErrorAction SilentlyContinue) {
            throw 'The scoped relay port already has an owner.'
        }
        $binary = Join-Path $run 'localstack-fault.exe'
        $env:GOTOOLCHAIN='local'
        $env:GOPROXY='off'
        go.exe -C $repo build -mod=readonly -trimpath -o $binary ./test/tools/localstack-fault
        if ($LASTEXITCODE) { throw 'The reviewed relay did not build from the local Go cache.' }
        $relayArgs = @('--listen','127.0.0.1:14566','--upstream','http://127.0.0.1:4566',
            '--scope-file',('"' + $scope + '"'),'--fault-file',('"' + $fault + '"'))
        $relay = Start-Process -FilePath $binary -ArgumentList $relayArgs -PassThru -WindowStyle Hidden -RedirectStandardOutput (Join-Path $run 'relay.log') -RedirectStandardError (Join-Path $run 'relay-error.log')
        $options.RecoveryRelayBinary = $binary
        $options.RecoveryRelaySha256 = (Get-FileHash -LiteralPath $binary -Algorithm SHA256).Hash
    }
    & $guard -Mode Run @options
} finally {
    if ($relay) {
        $relay.Refresh()
        if (!$relay.HasExited) {
            $lease = (& $guard -Mode LeaseStatus | Out-String | ConvertFrom-Json).active
            if ($lease -and $management -in $lease.clusters) {
                Write-Warning "Retained the private relay for the unresolved Guard lease $($lease.runId)."
            } else {
                Stop-Process -InputObject $relay
            }
        }
    }
}
