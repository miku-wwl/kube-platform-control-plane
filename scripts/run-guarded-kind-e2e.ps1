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
    [string]$CompletedCoreRun,
    [string]$InfrastructureDirectory = 'D:\DockerDesktop\host-infra'
)
$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).ProviderPath
$infra = (Resolve-Path -LiteralPath $InfrastructureDirectory).ProviderPath
$guard = Join-Path $infra 'Invoke-KpcpInfraGuard.ps1'
$guarded = Join-Path $PSScriptRoot 'guarded-e2e'
$fixture = (Resolve-Path -LiteralPath $FixtureRepository).ProviderPath
$mirror = (Resolve-Path -LiteralPath $ProviderMirror).ProviderPath
$run = [IO.Path]::GetFullPath($RunDirectory)

function Get-CompletedCoreProof([string]$Directory) {
    $coreRun = (Resolve-Path -LiteralPath $Directory).ProviderPath
    $inputRecord = Get-Content -LiteralPath (Join-Path $coreRun 'inputs.json') -Raw | ConvertFrom-Json
    $images = Get-Content -LiteralPath (Join-Path $coreRun 'images/images.json') -Raw | ConvertFrom-Json
    $acceptance = Get-Content -LiteralPath (Join-Path $coreRun 'acceptance.log') -Raw
    $startup = Get-Content -LiteralPath (Join-Path $coreRun 'target-startup.log') -Raw
    $ownership = Get-Content -LiteralPath (Join-Path $coreRun 'runtime-ownership.log') -Raw
    $native = Get-Content -LiteralPath (Join-Path $coreRun 'native-lock.log') -Raw
    $transcript = Get-Content -LiteralPath (Join-Path $coreRun 'guard.log') -Raw
    $static = Get-Content -LiteralPath (Join-Path $coreRun 'static-checks.json') -Raw | ConvertFrom-Json -AsHashtable
    $cleanup = Get-Content -LiteralPath (Join-Path $coreRun 'cleanup.json') -Raw | ConvertFrom-Json
    $required = @('A_ExactApproval','B_ImmutableEvidence','C_RestartRecovery','NoChange','D_MultiTarget','E_FailClosed',
        'FinalSafety/A_ContextDrift','FinalSafety/B_TerminalIdentity','FinalSafety/B_PartialUpload','FinalSafety/B_SnapshotDrift',
        'FinalSafety/E_WrongAccount','FinalSafety/E_GitOutage','FinalSafety/E_ForeignJob','FinalSafety/E04_AmbiguousApply',
        'FinalSafety/E05_PartialApply','FinalSafety/F01_PartialDestroyApply','FinalSafety/F02_F03_MissingDestroyTerminal',
        'FinalSafety/F04_RecoveryAndCleanup/e-ambiguous','FinalSafety/F04_RecoveryAndCleanup/e-partial',
        'FinalSafety/F04_RecoveryAndCleanup/f-partial','FinalSafety/F04_RecoveryAndCleanup/f-terminal',
        'FinalSafety/F_ApplySucceededBeforeConvergence','FinalSafety/InfrastructureUpdate','F_DestroyFinalizer')
    $missing = @($required | Where-Object {
        $acceptance -notmatch ('(?m)^\s*--- PASS: TestLifecycle/' + [regex]::Escape($_) + ' \(')
    })
    $startupCases = @('incarnation','unknown-context','endpoint','unknown-field')
    $missingStartup = @($startupCases | Where-Object {
        $startup -notmatch ('(?m)^\s*--- PASS: TestTargetStartupRejectsInvalidBinding/' + [regex]::Escape($_) + ' \(')
    })
    $declared = @($inputRecord.management,$inputRecord.target)
    if ($inputRecord.lane -cne 'Core' -or $inputRecord.source -cne $SourceRevision -or !$declared[0] -or
        !$declared[1] -or $declared[0] -ceq $declared[1] -or !$images.workingSourceSHA256 -or
        $transcript -notmatch '(?m)^GUARD_RUN=COMPLETED\.' -or
        (($cleanup.clusters.cluster | Sort-Object) -join '|') -cne (($declared | Sort-Object) -join '|') -or
        @($cleanup.clusters | Where-Object { !$_.allNodesAbsent }).Count -or
        $acceptance -notmatch '(?m)^--- PASS: TestLifecycle \(' -or $missing.Count -or $missingStartup.Count -or
        $startup -notmatch '(?m)^--- PASS: TestTargetStartupRejectsInvalidBinding \(' -or
        $ownership -notmatch '(?m)^--- PASS: TestRuntimeFieldOwnership \(' -or
        $native -notmatch '(?m)^--- PASS: TestLocalStackIntegration \(' -or
        $static.Count -ne 11 -or @($static.Values | Where-Object { $_.exitCode -ne 0 }).Count) {
        throw 'Halter requires a fresh completed Core run with live A–F, recovery, target, static and cleanup receipts.'
    }
    @{
        workingSourceSHA256=$images.workingSourceSHA256; images=$images.images
        lifecycle=[IO.Path]::GetFileName($coreRun)
        acceptanceSHA256=(Get-FileHash -LiteralPath (Join-Path $coreRun 'acceptance.log')).Hash
    }
}

if (Test-Path -LiteralPath $run) { throw 'Use a new private run directory.' }
if ($Lane -in 'Core','Recovery' -and (!$PartialRevision -or !$AlternateRevision)) {
    throw 'Core and Recovery require the partial fixture and alternate commit.'
}
$coreProof = $null
if ($Lane -eq 'Halter') {
    if (!$HalterSourceRepository -or !$RawfileChart -or !$CompletedCoreRun) {
        throw 'Halter requires a completed Core run, the local pinned Halter Git source and the Rawfile chart.'
    }
    $coreProof = Get-CompletedCoreProof $CompletedCoreRun
}
$halterSource = if ($HalterSourceRepository) { (Resolve-Path -LiteralPath $HalterSourceRepository).ProviderPath }
$chartPath = if ($RawfileChart) { (Resolve-Path -LiteralPath $RawfileChart).ProviderPath }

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
$management = "kpcp-e2e-$token-m"
$target = "kpcp-e2e-$token-t"
$config = Join-Path $run 'e2e.json'
$scope = Join-Path $run 'relay.scope'
$fault = Join-Path $run 'relay.fault'
$relay = $null
$plan = [ordered]@{
    lane=$Lane; repo=$repo; infra=$infra; run=$run; fixture=$fixture; mirror=$mirror
    management=$management; target=$target; source=$SourceRevision; partial=$PartialRevision; alternate=$AlternateRevision
    config=$config; scope=$scope; fault=$fault; owner=$token; halterSource=$halterSource; rawfileChart=$chartPath; coreProof=$coreProof
}
$plan | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $run 'inputs.json') -Encoding utf8NoBOM

$stages = switch ($Lane) {
    'Core' { 'Acceptance.ps1'; 'Static.ps1'; 'Cleanup.ps1' }
    'Recovery' { 'Acceptance.ps1'; 'Cleanup.ps1' }
    'Halter' { 'Prepare-Halter.ps1'; 'Acceptance.ps1'; 'Cleanup.ps1' }
}
$options = @{
    Cluster=$management; SecondCluster=$target; WorkingDirectory=$run; E2EConfigPath=$config
    ProbeNamespace='guard-probe'; ProbePod='localstack-probe'
    BootstrapFile=(Join-Path $guarded 'Bootstrap.ps1')
    StageFile=@($stages | ForEach-Object { Join-Path $guarded $_ })
    PlannedNodeCount=2; EstimatedWindowsGiB=2; EstimatedWslGiB=2.5; EstimatedGrowthGiB=15
}
if ($Lane -eq 'Halter') {
    $options.PlannedNodeCount=5
    $options.EstimatedWindowsGiB=2.5
    $options.EstimatedWslGiB=3
    $options.EstimatedGrowthGiB=20
}
try {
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
    & $guard -Mode Run @options | Tee-Object -FilePath (Join-Path $run 'guard.log')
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
