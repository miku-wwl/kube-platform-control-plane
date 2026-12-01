#Requires -Version 7.2
[CmdletBinding()]
param(
    [ValidateSet('Inspect','HostPreflight','Preflight','Run','RequestStop','LeaseStatus','RecoverLease')][string]$Mode = 'Inspect',
    [ValidateRange(0,500)][double]$EstimatedGrowthGiB = 0,
    [ValidateRange(0.25,64)][double]$EstimatedWindowsGiB = 1,
    [ValidateRange(0.25,32)][double]$EstimatedWslGiB = 1.5,
    [ValidateRange(0,20)][int]$PlannedNodeCount = 0,
    [ValidatePattern('^[a-z0-9][a-z0-9-]{0,44}$')][string]$Cluster,
    [ValidatePattern('^[a-z0-9][a-z0-9-]{0,44}$')][string]$SecondCluster,
    [guid]$ExpectedClusterUid,
    [guid]$ExpectedSecondClusterUid,
    [string]$E2EConfigPath,
    [string]$RecoveryRelayBinary,
    [ValidatePattern('^[0-9a-fA-F]{64}$')][string]$RecoveryRelaySha256,
    [ValidatePattern('^[a-z0-9][a-z0-9-]{0,62}$')][string]$ProbeNamespace,
    [ValidatePattern('^[a-z0-9][a-z0-9-]{0,62}$')][string]$ProbePod,
    [string]$BootstrapFile,
    [string[]]$StageFile,
    [string]$WorkingDirectory = (Get-Location).ProviderPath,
    [ValidateRange(3,60)][int]$IntervalSeconds = 10,
    [ValidatePattern('^\d{8}-\d{6}-[a-f0-9]{8}$')][string]$LeaseId,
    [string]$RecoveryNote
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'KpcpInfraStage.ps1')
. (Join-Path $PSScriptRoot 'KpcpInfraHost.ps1')
. (Join-Path $PSScriptRoot 'KpcpInfraAdmission.ps1')
$dockerContext = 'desktop-linux'
$dockerPipe = 'npipe:////./pipe/dockerDesktopLinuxEngine'
$profilePath = Join-Path $PSScriptRoot 'host-profile.local.json'
$profile = Read-KpcpJson $profilePath
if (!$profile -or !$profile.Contains('protectedKindClusters') -or
    $profile.dockerDataRoot -cnotmatch '^[Dd]:[\\/].+' -or
    $profile.localStackState -cnotmatch '^[Dd]:[\\/].+') {
    throw 'Configure the Docker data and LocalStack bind paths on D: and list the protected Kind clusters.'
}
$expectedDataRoot = (Resolve-Path -LiteralPath $profile.dockerDataRoot).ProviderPath.TrimEnd('\') + '\'
$expectedLocalStackState = (Resolve-Path -LiteralPath $profile.localStackState).ProviderPath.TrimEnd('\')
if ($expectedDataRoot -cnotmatch '^[Dd]:\\' -or $expectedLocalStackState -cnotmatch '^[Dd]:\\') {
    throw 'The resolved storage paths must remain on D: for disk budget accounting.'
}
$hostEndpoint = 'http://127.0.0.1:4566'
$podEndpoint = 'http://host.docker.internal:4566'
$relayPort = 14566
$relayPodEndpoint = "http://host.docker.internal:$relayPort"
$history = @($profile.protectedKindClusters)
if (@($history | Where-Object { $_ -cnotmatch '^[a-z0-9][a-z0-9-]{0,44}$' }).Count) {
    throw 'The protected Kind inventory must contain valid cluster names.'
}
$stateRoot = Join-Path $PSScriptRoot 'guard'
$leasePath = Join-Path $stateRoot 'active-run.json'
$thresholds = [ordered]@{
    CStart=50;CStop=35;DStart=60;DWarn=55;DStop=40;DEmergency=20
    HostMemory=4;WslMemory=2;HostCritical=2;WslCritical=1;MemoryStopSamples=2;MinimumCPUs=8;MaximumCPULoad=80
}
$declared = @($Cluster,$SecondCluster | Where-Object { $_ })
$planes = [math]::Max(1,$declared.Count)
$plannedGuestGiB = if ($PlannedNodeCount) {
    [math]::Round(0.5 + 1.25*$planes + 0.45*[math]::Max(0,$PlannedNodeCount-$planes),2)
} else { 0 }
$plannedWindowsGiB = if ($PlannedNodeCount) { 0.5 } else { 0 }
$runId = [DateTimeOffset]::Now.ToString('yyyyMMdd-HHmmss') + '-' + [guid]::NewGuid().ToString('N').Substring(0,8)
$runDirectory = Join-Path $stateRoot $runId
$evidencePath = Join-Path $runDirectory 'events.jsonl'
$signalPath = Join-Path $runDirectory 'stop.json'

function Write-Evidence {
    param([string]$Event,$Data)
    [ordered]@{time=[DateTimeOffset]::Now.ToString('o');event=$Event;data=$Data} |
        ConvertTo-Json -Depth 12 -Compress | Add-Content -LiteralPath $evidencePath -Encoding utf8
}

function Test-LivePid {
    param($ProcessId,$Started)
    if (!$ProcessId) { return $false }
    $process = Get-Process -Id $ProcessId -ErrorAction SilentlyContinue
    if (!$process) { return $false }
    # A recorded PID without a start time is conservatively treated as active.
    if (!$Started) { return $true }
    $recorded = if ($Started -is [datetime]) { $Started.ToUniversalTime() } else { ([DateTimeOffset]$Started).UtcDateTime }
    $process.StartTime.ToUniversalTime() -eq $recorded
}

function Publish-Stop {
    param($Lease,[string]$Reason,[string]$Level)
    $expected = Join-Path $stateRoot $Lease.runId
    if ($Lease.runId -cnotmatch '^\d{8}-\d{6}-[a-f0-9]{8}$' -or $Lease.runDirectory -cne $expected -or
        $Lease.stopFile -cne (Join-Path $expected 'stop.json')) { throw 'Run directory does not match the guard lease.' }
    $transition = Enter-KpcpTransition $expected
    try {
        $present = Read-KpcpJson $leasePath
        if ($present.runId -cne $Lease.runId) { throw 'There is no active lease for that stop request.' }
        if (![IO.File]::Exists($Lease.stopFile)) {
            Write-KpcpAtomicJson $Lease.stopFile ([ordered]@{
                runId=$Lease.runId;reason=$Reason;level=$Level;time=[DateTimeOffset]::UtcNow.ToString('o')
            })
        }
    } finally { $transition.Dispose() }
}

function Archive-Lease {
    param($Lease,[string]$Outcome)
    $transition = Enter-KpcpTransition $Lease.runDirectory
    try {
        $active = Read-KpcpJson $leasePath
        if ($active.runId -cne $Lease.runId) { throw 'Lease ownership changed.' }
        $Lease.outcome = $Outcome
        $Lease.finishedAt = [DateTimeOffset]::UtcNow.ToString('o')
        Write-KpcpAtomicJson $leasePath $Lease
        [IO.File]::Move($leasePath,(Join-Path $Lease.runDirectory 'lease-final.json'))
    } finally { $transition.Dispose() }
}

function New-RunLease {
    param([string[]]$Names)
    $record = [ordered]@{runId=$runId;runDirectory=$runDirectory;guardPid=$PID;
        guardStarted=(Get-Process -Id $PID).StartTime.ToUniversalTime().ToString('o');
        phase='admitted';clusters=$Names;evidence=$evidencePath;stopFile=$signalPath}
    [IO.File]::WriteAllText((Join-Path $runDirectory 'aws-config-empty'),'')
    [IO.File]::WriteAllText((Join-Path $runDirectory 'aws-credentials-empty'),'')
    Write-KpcpAtomicJson $leasePath $record
    Write-Evidence 'lease-acquired' @{runId=$runId;clusters=$Names}
    $record
}

function Assert-LocalProxyGuard {
    $client = [Net.Sockets.TcpClient]::new()
    try {
        $attempt = $client.ConnectAsync('127.0.0.1',1)
        if (!$attempt.Wait(4000)) { throw 'Could not confirm the loopback deny-proxy port.' }
        if ($client.Connected) { throw 'The loopback deny-proxy port is occupied.' }
    } catch {
        $failure = $_.Exception
        while ($failure -and $failure -isnot [Net.Sockets.SocketException]) { $failure = $failure.InnerException }
        if (!$failure -or $failure.SocketErrorCode -ne [Net.Sockets.SocketError]::ConnectionRefused) { throw }
    } finally { $client.Dispose() }
}

function Set-GuardedEnvironment {
    param($Environment)
    foreach ($name in @($Environment.Keys)) {
        if ($name -match '^(AWS_|TF_)' -or $name -in 'DOCKER_HOST','DOCKER_CERT_PATH','DOCKER_TLS_VERIFY','KUBECONFIG',
            'LOCALSTACK_AUTH_TOKEN','LOCALSTACK_API_KEY') {
            $null = $Environment.Remove($name)
        }
    }
    $Environment['DOCKER_CONTEXT'] = $dockerContext
    $Environment['KIND_EXPERIMENTAL_PROVIDER'] = 'docker'
    $Environment['AWS_ACCESS_KEY_ID'] = '000000000000'
    $Environment['AWS_SECRET_ACCESS_KEY'] = 'test'
    $Environment['AWS_REGION'] = 'us-east-1'
    $Environment['AWS_DEFAULT_REGION'] = 'us-east-1'
    $Environment['AWS_EC2_METADATA_DISABLED'] = 'true'
    $Environment['PCP_ENABLE_AWS_EKS'] = 'false'
    $Environment['AWS_CONFIG_FILE'] = Join-Path $runDirectory 'aws-config-empty'
    $Environment['AWS_SHARED_CREDENTIALS_FILE'] = Join-Path $runDirectory 'aws-credentials-empty'
    $Environment['AWS_ENDPOINT_URL'] = $hostEndpoint
    foreach ($service in 'S3','S3_CONTROL','STS','IAM','DYNAMODB') { $Environment["AWS_ENDPOINT_URL_$service"] = $hostEndpoint }
    foreach ($proxy in 'HTTP_PROXY','HTTPS_PROXY','ALL_PROXY') { $Environment[$proxy] = 'http://127.0.0.1:1' }
    $Environment['NO_PROXY'] = '127.0.0.1,localhost,::1'
    $Environment['CHECKPOINT_DISABLE'] = '1'
    $Environment['TF_INPUT'] = '0'
    $Environment['TF_IN_AUTOMATION'] = '1'
}

function Invoke-StageProcess {
    param([string]$Path,[string]$Kind)
    Assert-LocalProxyGuard
    $lease.phase = $Kind
    $lease.stageNonce = [guid]::NewGuid().ToString('N')
    $lease.stagePid = $null
    $lease.stageStarted = $null
    $lease.stagePhaseFile = Join-Path $runDirectory "$($lease.stageNonce).phase.json"
    $lease.stageResultFile = Join-Path $runDirectory "$($lease.stageNonce).result.json"
    Write-KpcpAtomicJson $leasePath $lease
    $process = [Diagnostics.Process]::new()
    try {
        $settings = $process.StartInfo
        $settings.FileName = (Get-Command pwsh.exe -CommandType Application | Select-Object -First 1).Source
        $settings.UseShellExecute = $false
        $settings.WorkingDirectory = $workPath
        foreach ($argument in @('-NoProfile','-NonInteractive','-File',(Join-Path $PSScriptRoot 'Invoke-KpcpGuardedStage.ps1'),'-Stage',$Path)) {
            $settings.ArgumentList.Add($argument)
        }
        Set-GuardedEnvironment $settings.Environment
        $settings.Environment['KPCP_INFRA_RUN_ID'] = $runId
        $settings.Environment['KPCP_INFRA_RUN_DIRECTORY'] = $runDirectory
        $settings.Environment['KPCP_INFRA_STAGE_NONCE'] = $lease.stageNonce
        $settings.Environment['KPCP_INFRA_PHASE_FILE'] = $lease.stagePhaseFile
        $settings.Environment['KPCP_INFRA_RESULT_FILE'] = $lease.stageResultFile
        $settings.Environment['KPCP_INFRA_STOP_FILE'] = $signalPath
        $settings.Environment['KPCP_INFRA_LEASE'] = $leasePath
        $settings.Environment['KPCP_INFRA_CLUSTER'] = $Cluster
        $settings.Environment['KPCP_INFRA_KUBE_CONTEXT'] = "kind-$Cluster"
        $settings.Environment['KPCP_INFRA_SECOND_CLUSTER'] = $SecondCluster
        $settings.Environment['KPCP_INFRA_HOST_LOCALSTACK'] = $hostEndpoint
        $settings.Environment['KPCP_INFRA_POD_LOCALSTACK'] = if ($experimentProof) { $experimentProof.podEndpoint } else { $podEndpoint }
        $settings.Environment['KPCP_INFRA_BOOTSTRAP_RECEIPT'] = Join-Path $runDirectory 'bootstrap.json'
        $settings.Environment['KPCP_E2E_CONFIG'] = $E2EConfigPath
        if ($experimentProof) { $settings.Environment['KUBECONFIG'] = $experimentProof.kubeconfig }
        $null = $process.Start()
        $lease.stagePid = $process.Id
        try { $lease.stageStarted = $process.StartTime.ToUniversalTime().ToString('o') } catch {}
        Write-KpcpAtomicJson $leasePath $lease
        Write-Evidence 'stage-started' @{kind=$Kind;pid=$process.Id;nonce=$lease.stageNonce;file=[IO.Path]::GetFileName($Path)}

        $streak = 0
        $previousLevel = 'OK'
        $stopObserved = $false
        while (!$process.WaitForExit(1000*$IntervalSeconds)) {
            $sample = Get-RunSignal (Get-HostSnapshot) $baseline $streak
            $streak = $sample.memoryStreak
            $phase = Read-KpcpJson $lease.stagePhaseFile
            Write-Evidence 'runtime-sample' @{kind=$Kind;stageState=$phase.state;sample=$sample}
            if ($sample.level -in 'STOP','EMERGENCY') { Publish-Stop $lease $sample.reason $sample.level }
            if (!$stopObserved -and [IO.File]::Exists($signalPath)) {
                $stopObserved = $true
                Write-Evidence 'stop-observed' @{request=(Read-KpcpJson $signalPath);stageState=$phase.state}
            }
            if ($sample.level -ne 'OK' -and $sample.level -ne $previousLevel) { Write-Warning "$($sample.level) $($sample.reason)" }
            $previousLevel = $sample.level
        }
        $result = Read-KpcpJson $lease.stageResultFile
        $phase = Read-KpcpJson $lease.stagePhaseFile
        $exitCode = $process.ExitCode
        $lastSample = Get-RunSignal (Get-HostSnapshot) $baseline $streak
        Write-Evidence 'stage-end-sample' @{kind=$Kind;stageState=$phase.state;sample=$lastSample}
        if ($lastSample.level -in 'STOP','EMERGENCY') { Publish-Stop $lease $lastSample.reason $lastSample.level }
        $valid = $result.runId -ceq $runId -and $result.nonce -ceq $lease.stageNonce -and
            $result.pid -eq $process.Id -and $phase.nonce -ceq $lease.stageNonce -and $phase.state -ceq 'boundary'
        Write-Evidence 'stage-exited' @{kind=$Kind;exitCode=$exitCode;acknowledged=$valid;outcome=$result.outcome;phase=$phase.state}
        if ($valid -and $exitCode -eq 75 -and $result.outcome -ceq 'cooperative-stop' -and [IO.File]::Exists($signalPath)) {
            return 'cooperative-stop'
        }
        if (!$valid -or $exitCode -ne 0 -or $result.outcome -cne 'completed') {
            throw 'The stage exited without a valid safe-boundary acknowledgement. The lease was retained.'
        }
        return 'completed'
    } finally { $process.Dispose() }
}

function Confirm-NoActiveExperimentJobs {
    param([string[]]$Names)
    if (Get-Process -Name terraform,terragrunt -ErrorAction SilentlyContinue) { throw 'A host Terraform process is still active.' }
    if ((Invoke-ReadOnlyCommand 'docker.exe' @('--context',$dockerContext,'context','inspect',$dockerContext,'--format','{{.Endpoints.docker.Host}}')) -cne $dockerPipe) {
        throw 'The local Docker identity could not be checked.'
    }
    foreach ($name in ($Names | Where-Object { $_ })) {
        if ($name -in $history -or $name -cnotmatch '^[a-z0-9][a-z0-9-]{0,44}$') { throw 'The lease lists an unexpected cluster.' }
        $ids = Invoke-ReadOnlyCommand 'docker.exe' @('--context',$dockerContext,'ps','-a','--filter',
            "label=io.x-k8s.kind.cluster=$name",'--format','{{.ID}}')
        if ($null -eq $ids) { throw 'Cluster state could not be confirmed.' }
        if (!$ids) { continue }
        $data = Invoke-ReadOnlyCommand 'docker.exe' @('--context',$dockerContext,'exec',"$name-control-plane",'kubectl',
            '--kubeconfig','/etc/kubernetes/admin.conf','--request-timeout=6s','get','jobs,pods,cronjobs','-A','-o','json') 9
        if (!$data) { throw "Cannot prove workload inactivity for $name." }
        $work = ($data | ConvertFrom-Json -AsHashtable).items
        if ($work | Where-Object {
            ($_.kind -eq 'Job' -and ($_.status.active -gt 0 -or (!$_.spec.suspend -and !($_.status.conditions | Where-Object {
                $_.type -in 'Complete','Failed' -and $_.status -eq 'True' })))) -or
            ($_.kind -eq 'CronJob' -and !$_.spec.suspend) -or
            ($_.kind -eq 'Pod' -and $_.status.phase -in 'Running','Pending','Unknown' -and
                (($_.metadata.name,@($_.spec.containers.image) -join ' ') -match '(?i)terraform|terragrunt|kpcp.*runner|tf-runner'))
        }) { throw "An unfinished workload in $name keeps the lease active." }
    }
}

if ($Mode -eq 'RequestStop') {
    $active = Read-KpcpJson $leasePath
    if (!$LeaseId -or $active.runId -cne $LeaseId) { throw 'Select the current lease ID for the stop request.' }
    Publish-Stop $active 'operator-stop' 'STOP'
    "STOP_REQUESTED $LeaseId"
    return
}
if ($Mode -eq 'LeaseStatus') {
    $active = Read-KpcpJson $leasePath
    $phase = if ($active.stagePhaseFile) { Read-KpcpJson $active.stagePhaseFile }
    $stop = if ($active.stopFile) { Read-KpcpJson $active.stopFile }
    [ordered]@{active=$active;phase=$phase;stop=$stop} | ConvertTo-Json -Depth 10
    return
}

$null = New-Item -ItemType Directory -Path $runDirectory -Force
if ($Mode -eq 'Inspect') {
    $observation = Get-HostSnapshot
    Write-Evidence 'host-snapshot' $observation
    [ordered]@{host=$observation;thresholds=$thresholds;evidence=$evidencePath;leasePresent=[IO.File]::Exists($leasePath)} |
        ConvertTo-Json -Depth 8
    return
}

$lock = $null
$lease = $null
$experimentProof = $null
try {
    try {
        $lock = [IO.File]::Open((Join-Path $stateRoot 'heavy-run.lock'),[IO.FileMode]::OpenOrCreate,[IO.FileAccess]::ReadWrite,[IO.FileShare]::None)
    } catch [IO.IOException] {
        Write-Evidence 'concurrency-block' 'Another guard owns the heavy-run lock.'
        throw "Another guard owns the heavy-run lock. Evidence $evidencePath"
    }
    $active = Read-KpcpJson $leasePath
    if ($Mode -eq 'RecoverLease') {
        if (!$LeaseId -or $active.runId -cne $LeaseId -or [string]::IsNullOrWhiteSpace($RecoveryNote) -or $RecoveryNote.Length -gt 400) {
            throw 'Provide the exact lease ID and a concise reconciliation record.'
        }
        $savedPhase = if ($active.stagePhaseFile) { Read-KpcpJson $active.stagePhaseFile }
        if ((Test-LivePid $active.guardPid $active.guardStarted) -or (Test-LivePid $active.stagePid $active.stageStarted) -or
            (Test-LivePid $savedPhase.pid $savedPhase.processStarted)) { throw 'An identified guard or stage process is still active.' }
        Confirm-NoActiveExperimentJobs $active.clusters
        $active.reconciledNote = $RecoveryNote
        $active.reconciledAt = [DateTimeOffset]::UtcNow.ToString('o')
        Archive-Lease $active 'reconciled'
        Write-Evidence 'lease-reconciled' @{lease=$LeaseId}
        "LEASE_RECOVERED $LeaseId"
        return
    }
    if ($active) { throw "Persistent lease $($active.runId) requires reconciliation before admission." }
    $baseline = Get-HostSnapshot
    $forBootstrap = [bool]($BootstrapFile -or ($Mode -eq 'HostPreflight' -and $PlannedNodeCount))
    $errors = @(Get-KpcpHostBlockers $baseline -ForBootstrap:$forBootstrap)
    if ($forBootstrap -and (!$declared.Count -or $PlannedNodeCount -lt $declared.Count -or
        ($declared | Where-Object { $_ -in $history }) -or ($SecondCluster -and $SecondCluster -ceq $Cluster))) {
        $errors += 'Declare distinct new cluster names and the exact planned node count before bootstrap.'
    }
    Write-Evidence 'host-admission' @{go=(!$errors.Count);blockers=$errors;host=$baseline;bootstrapWindowsGiB=$plannedWindowsGiB;
        bootstrapWslGiB=$plannedGuestGiB;stageWindowsGiB=$EstimatedWindowsGiB;stageWslGiB=$EstimatedWslGiB;diskGrowthGiB=$EstimatedGrowthGiB}
    if ($errors.Count) { $errors | ForEach-Object { Write-Warning $_ }; throw "HOST_PREFLIGHT=NO_GO. Evidence $evidencePath" }
    "HOST_PREFLIGHT=GO. Evidence $evidencePath"
    if ($Mode -eq 'HostPreflight') { return }

    if ($Mode -eq 'Run') {
        if (!$StageFile -or !$E2EConfigPath -or $E2EConfigPath -cnotmatch '^[A-Za-z]:[\\/]') {
            throw 'Run requires stage files and an absolute local E2E config path.'
        }
        $workPath = (Resolve-Path -LiteralPath $WorkingDirectory).ProviderPath
        $stages = @($StageFile | ForEach-Object { Get-KpcpLocalFile $_ })
        if ($stages | Where-Object { [IO.Path]::GetExtension($_) -ine '.ps1' }) { throw 'Each stage must be a PowerShell file.' }
        if ($BootstrapFile) {
            $bootstrap = Get-KpcpLocalFile $BootstrapFile
            if ([IO.Path]::GetExtension($bootstrap) -ine '.ps1') { throw 'The bootstrap must be a PowerShell file.' }
            foreach ($name in $declared) {
                $exists = Invoke-ReadOnlyCommand 'docker.exe' @('--context',$dockerContext,'ps','-a','--filter',"label=io.x-k8s.kind.cluster=$name",'--format','{{.ID}}')
                if ($null -eq $exists -or $exists) { throw 'Bootstrap requires unused local Kind names.' }
            }
        }
        if ($bootstrap) {
            $lease = New-RunLease $declared
            $outcome = Invoke-StageProcess $bootstrap 'bootstrap'
            if ($outcome -eq 'cooperative-stop') {
                Confirm-NoActiveExperimentJobs $lease.clusters
                Archive-Lease $lease $outcome
                "GUARD_RUN=COOPERATIVE_STOP. Evidence $evidencePath"
                return
            }
            $receipt = Read-KpcpJson (Join-Path $runDirectory 'bootstrap.json')
            if ($receipt.runId -cne $runId -or $receipt.primary -cne $Cluster -or $receipt.secondary -cne $SecondCluster) {
                throw 'The bootstrap identity receipt is missing or belongs to another run.'
            }
            $ExpectedClusterUid = [guid]$receipt.primaryUid
            if ($SecondCluster) { $ExpectedSecondClusterUid = [guid]$receipt.secondaryUid }
        }
    }

    $full = Get-HostSnapshot
    $errors = @(Get-KpcpHostBlockers $full)
    try { $experimentProof = Get-KpcpExperimentProof } catch { $experimentProof = $null }
    if (!$experimentProof) { $errors += 'The dedicated Kind identities, TLS routes, restricted Pods or LocalStack mock endpoints could not be verified.' }
    Write-Evidence 'full-admission' @{go=(!$errors.Count);blockers=$errors;host=$full;experiment=$experimentProof}
    if ($errors.Count) {
        $errors | ForEach-Object { Write-Warning $_ }
        throw "E2E_PREFLIGHT=NO_GO. Evidence $evidencePath"
    }
    "E2E_PREFLIGHT=GO. Evidence $evidencePath"
    if ($Mode -eq 'Preflight') { return }
    if (!$lease) {
        $names = @($experimentProof.name)
        if ($experimentProof.secondaryRoute) { $names += @($experimentProof.secondaryRoute.context.Substring(5)) }
        $lease = New-RunLease $names
    }

    $outcome = 'completed'
    foreach ($stage in $stages) {
        $sample = Get-HostSnapshot
        $errors = @(Get-KpcpHostBlockers $sample)
        $signal = Get-RunSignal $sample $baseline ($thresholds.MemoryStopSamples-1)
        if ($errors.Count -or $signal.level -in 'STOP','EMERGENCY') {
            Publish-Stop $lease 'stage-boundary-admission' 'STOP'
            Write-Evidence 'stage-blocked' @{blockers=$errors;sample=$signal}
        }
        if ([IO.File]::Exists($signalPath)) { $outcome='cooperative-stop'; break }
        if ((Get-FileHash -LiteralPath $experimentProof.configPath -Algorithm SHA256).Hash -cne $experimentProof.configSha256 -or
            (Get-FileHash -LiteralPath $experimentProof.kubeconfig -Algorithm SHA256).Hash -cne $experimentProof.kubeconfigSha256) {
            throw 'The validated E2E or Kubernetes configuration changed before the next stage.'
        }
        if ($experimentProof.controller -and
            (Get-FileHash -LiteralPath $experimentProof.controller.path -Algorithm SHA256).Hash -cne $experimentProof.controller.sha256) {
            throw 'The controller Kubernetes configuration changed before the next stage.'
        }
        if ($experimentProof.relay) {
            $relay = Get-KpcpRecoveryRelay (Read-KpcpJson $experimentProof.configPath)
            if (!$relay -or $relay.pid -ne $experimentProof.relay.pid) { throw 'The scoped LocalStack relay changed before the next stage.' }
        }
        $outcome = Invoke-StageProcess $stage 'run'
        if ($outcome -eq 'cooperative-stop' -or [IO.File]::Exists($signalPath)) { $outcome='cooperative-stop'; break }
    }
    Confirm-NoActiveExperimentJobs $lease.clusters
    Archive-Lease $lease $outcome
    Write-Evidence 'lease-released' @{outcome=$outcome}
    "GUARD_RUN=$($outcome.ToUpperInvariant().Replace('-','_')). Evidence $evidencePath"
} catch {
    if ($lease -and [IO.File]::Exists($leasePath)) {
        $kind = $_.Exception.GetType().Name
        Write-Evidence 'lease-retained' @{phase=$lease.phase;exception=$kind}
    }
    throw
} finally {
    if ($lock) { $lock.Dispose() }
}
