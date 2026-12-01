#Requires -Version 7.2

function Get-KpcpHostBlockers {
    param($Snapshot,[switch]$ForBootstrap)
    $bootstrapGuest = if ($ForBootstrap) { $plannedGuestGiB } else { 0 }
    $bootstrapWindows = if ($ForBootstrap) { $plannedWindowsGiB } else { 0 }
    $needWindows = $thresholds.HostMemory + $EstimatedWindowsGiB + $bootstrapWindows
    $needGuest = $thresholds.WslMemory + $EstimatedWslGiB + $bootstrapGuest
    $needCommit = $EstimatedWindowsGiB + $EstimatedWslGiB + $bootstrapWindows + $bootstrapGuest + 2
    $needD = [math]::Max($thresholds.DStart, $thresholds.DStop + $EstimatedGrowthGiB)
    if ($EstimatedGrowthGiB -le 0) { 'Supply an estimated D: growth budget above zero.' }
    if ($Snapshot.CFreeGiB -lt $thresholds.CStart -or $Snapshot.DFreeGiB -lt $needD) {
        "Disk admission needs C: >= $($thresholds.CStart) and D: >= $needD GiB."
    }
    if (!$Snapshot.DockerVersion -or !$Snapshot.VhdxOnExpectedDrive -or !$Snapshot.VhdxAttached -or !$Snapshot.Ext4Writable) {
        'The running local Docker Engine and writable D: EXT4 data disk must be available.'
    }
    if (!$Snapshot.LicenseActivated -or !$Snapshot.Persistence -or !$Snapshot.LocalStackLoopback) {
        'LocalStack must be licensed, use the configured persistent D: bind, and publish to loopback only.'
    }
    if ($null -eq $Snapshot.HistoricalNodesRunning -or $Snapshot.HistoricalNodesRunning.Count) {
        'Historical Kind nodes must be verifiably parked before an independent experiment.'
    }
    if ($null -eq $Snapshot.HostMemoryGiB -or $Snapshot.HostMemoryGiB -lt $needWindows -or
        $null -eq $Snapshot.WslMemoryGiB -or $Snapshot.WslMemoryGiB -lt $needGuest) {
        "RAM admission needs Windows >= $needWindows and WSL >= $needGuest GiB including the declared growth."
    }
    if ($null -eq $Snapshot.HostCommitHeadroomGiB -or $Snapshot.HostCommitHeadroomGiB -lt $needCommit) {
        "Windows commit headroom must be at least $needCommit GiB."
    }
    if ($Snapshot.EngineCpus -lt $thresholds.MinimumCPUs -or $null -eq $Snapshot.HostCpuLoad -or
        $Snapshot.HostCpuLoad -gt $thresholds.MaximumCPULoad) { 'CPU headroom is below the admission thresholds.' }
}

function Get-RunSignal {
    param($Snapshot,$Baseline,[int]$MemoryBreaches)
    $fileGrowth = if ($null -ne $Snapshot.VhdxBytes) {
        [math]::Max(0,($Snapshot.VhdxBytes-$Baseline.VhdxBytes)/1GB)
    } else { 0 }
    $usedGiB = [math]::Max($fileGrowth,$Baseline.DFreeGiB-$Snapshot.DFreeGiB)
    $belowMemory = $null -eq $Snapshot.HostMemoryGiB -or $Snapshot.HostMemoryGiB -lt $thresholds.HostMemory -or
        $null -eq $Snapshot.WslMemoryGiB -or $Snapshot.WslMemoryGiB -lt $thresholds.WslMemory -or
        $null -eq $Snapshot.HostCommitHeadroomGiB -or $Snapshot.HostCommitHeadroomGiB -lt 2
    $memoryStreak = if ($belowMemory) { $MemoryBreaches + 1 } else { 0 }
    $critical = ($null -ne $Snapshot.HostMemoryGiB -and $Snapshot.HostMemoryGiB -lt $thresholds.HostCritical) -or
        ($null -ne $Snapshot.WslMemoryGiB -and $Snapshot.WslMemoryGiB -lt $thresholds.WslCritical) -or
        ($null -ne $Snapshot.HostCommitHeadroomGiB -and $Snapshot.HostCommitHeadroomGiB -lt 1)
    $level = 'OK'
    $reason = $null
    if ($Snapshot.DFreeGiB -lt $thresholds.DEmergency -or $critical) {
        $level='EMERGENCY'; $reason='disk-or-memory-critical'
    } elseif ($memoryStreak -ge $thresholds.MemoryStopSamples) {
        $level='STOP'; $reason='sustained-memory-floor'
    } elseif ($Snapshot.DFreeGiB -lt $thresholds.DStop -or $Snapshot.CFreeGiB -lt $thresholds.CStop -or
        $usedGiB -ge $EstimatedGrowthGiB -or $Snapshot.Vhdx -ine $Baseline.Vhdx -or !$Snapshot.VhdxAttached -or
        !$Snapshot.Ext4Writable -or !$Snapshot.DockerVersion -or !$Snapshot.LicenseActivated -or !$Snapshot.Persistence -or
        !$Snapshot.LocalStackLoopback -or $null -eq $Snapshot.HistoricalNodesRunning -or $Snapshot.HistoricalNodesRunning.Count) {
        $level='STOP'; $reason='storage-budget-or-runtime'
    } elseif ($belowMemory -or $Snapshot.HostMemoryGiB -lt ($thresholds.HostMemory+1) -or
        $Snapshot.WslMemoryGiB -lt ($thresholds.WslMemory+0.75) -or $Snapshot.DFreeGiB -lt $thresholds.DWarn -or
        $usedGiB -ge 0.8*$EstimatedGrowthGiB -or $Snapshot.HostCpuLoad -gt $thresholds.MaximumCPULoad) {
        $level='WARNING'; $reason='resource-headroom'
    }
    [ordered]@{level=$level;reason=$reason;memoryStreak=$memoryStreak;vhdxGrowthGiB=[math]::Round($fileGrowth,3);
        dConsumedGiB=[math]::Round($usedGiB,3);host=$Snapshot}
}

function Get-KpcpLocalFile {
    param([string]$Path)
    if ($Path -cnotmatch '^[A-Za-z]:[\\/]') { throw 'Use an absolute local drive file.' }
    $item = Get-Item -LiteralPath $Path
    if ($item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
        throw 'The selected file must be a regular local file.'
    }
    $item.FullName
}

function Get-KpcpKindTarget {
    param([string]$Name,[guid]$ExpectedUid,[string]$Kubeconfig)
    if ($Name -cnotmatch '^[a-z0-9][a-z0-9-]{0,44}$' -or $ExpectedUid -eq [guid]::Empty -or $Name -in $history) { return }
    $docker = @('--context',$dockerContext)
    $node = "$Name-control-plane"
    $label = Invoke-ReadOnlyCommand 'docker.exe' ($docker + @('inspect','--format','{{index .Config.Labels "io.x-k8s.kind.cluster"}}',$node))
    if ($label -cne $Name) { return }
    $binding = Invoke-ReadOnlyCommand 'docker.exe' ($docker + @('port',$node,'6443/tcp'))
    if ($binding -notmatch '^127\.0\.0\.1:(\d{1,5})$') { return }
    $server = "https://$binding"
    $kindContext = "kind-$Name"
    $selector = @('--kubeconfig',$Kubeconfig,'--context',$kindContext)
    $view = Invoke-ReadOnlyCommand 'kubectl.exe' ($selector + @('config','view','--minify','-o','json'))
    if (!$view) { return }
    $config = $view | ConvertFrom-Json -AsHashtable
    $endpoint = $config.clusters[0].cluster
    $credentials = $config.users[0].user
    if ($endpoint.server -cne $server -or $endpoint['proxy-url'] -or $endpoint['tls-server-name'] -or
        $endpoint['insecure-skip-tls-verify'] -or !$endpoint['certificate-authority-data'] -or
        $credentials.exec -or $credentials['auth-provider'] -or $credentials.token -or $credentials.tokenFile -or
        $credentials.username -or $credentials.password -or !$credentials['client-certificate-data'] -or
        !$credentials['client-key-data']) { return }
    $kubectl = $selector + @('--server',$server,'--request-timeout=6s')
    $actualUid = Invoke-ReadOnlyCommand 'kubectl.exe' ($kubectl + @('get','namespace','kube-system','-o','jsonpath={.metadata.uid}'))
    if ($actualUid -cne $ExpectedUid.ToString()) { return }
    $nodesText = Invoke-ReadOnlyCommand 'kubectl.exe' ($kubectl + @('get','nodes','-o','json'))
    $dockerNodes = Invoke-ReadOnlyCommand 'docker.exe' ($docker + @('ps','--filter',"label=io.x-k8s.kind.cluster=$Name",'--format','{{.Names}}'))
    if (!$nodesText -or !$dockerNodes) { return }
    $nodes = @(($nodesText | ConvertFrom-Json -AsHashtable).items)
    $runningNames = @(($dockerNodes -split '\r?\n') | Sort-Object)
    if (($runningNames -join '|') -cne (($nodes.metadata.name | Sort-Object) -join '|') -or
        ($nodes | Where-Object { 'True' -cnotin @(($_.status.conditions | Where-Object { $_.type -eq 'Ready' }).status) })) { return }
    [ordered]@{name=$Name;uid=$actualUid;context=$kindContext;readyNodes=$nodes.Count;kubectl=$kubectl}
}

function Get-KpcpKubeEntry {
    param([string]$Path,[string]$Context)
    $text = Invoke-ReadOnlyCommand 'kubectl.exe' @('--kubeconfig',$Path,'--context',$Context,'config','view','--minify','--raw','-o','json')
    if (!$text) { return }
    $entry = $text | ConvertFrom-Json -AsHashtable
    if ($entry.clusters.Count -ne 1 -or $entry.users.Count -ne 1) { return }
    $server = $entry.clusters[0].cluster
    $user = $entry.users[0].user
    if (@($server.Keys | Where-Object { $_ -cnotin 'server','certificate-authority-data' }).Count -or
        @($user.Keys | Where-Object { $_ -cnotin 'client-certificate-data','client-key-data' }).Count -or
        !$server['certificate-authority-data'] -or !$user['client-certificate-data'] -or !$user['client-key-data']) { return }
    [ordered]@{server=$server.server;ca=$server['certificate-authority-data'];cert=$user['client-certificate-data'];key=$user['client-key-data']}
}

function Test-KpcpKubeContexts {
    param([string]$Path,[string[]]$Contexts)
    $view = Invoke-ReadOnlyCommand 'kubectl.exe' @('--kubeconfig',$Path,'config','view','-o','json')
    if (!$view) { return $false }
    $data = $view | ConvertFrom-Json -AsHashtable
    $data['current-context'] -ceq $Contexts[0] -and
        (($data.contexts.name | Sort-Object) -join '|') -ceq (($Contexts | Sort-Object) -join '|') -and
        $data.clusters.Count -eq $Contexts.Count -and $data.users.Count -eq $Contexts.Count
}

function Get-KpcpControllerProof {
    param([string]$Path,[string]$HostConfig,$Management,[object[]]$Targets)
    $digest = (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash
    $contexts = @($Targets.context)
    if (!(Test-KpcpKubeContexts $Path $contexts)) { return }
    $routes = foreach ($target in $Targets) {
        $hostCredentials = Get-KpcpKubeEntry $HostConfig $target.context
        $podCredentials = Get-KpcpKubeEntry $Path $target.context
        $ip = Invoke-ReadOnlyCommand 'docker.exe' @('--context',$dockerContext,'inspect',
            '--format','{{(index .NetworkSettings.Networks "kind").IPAddress}}',"$($target.name)-control-plane")
        if ($ip -cnotmatch '^(?:10\.\d{1,3}\.|192\.168\.|172\.(?:1[6-9]|2[0-9]|3[01])\.)\d{1,3}\.\d{1,3}$') { return }
        if (!$hostCredentials -or !$podCredentials -or $podCredentials.server -cne "https://${ip}:6443" -or
            $podCredentials.ca -cne $hostCredentials.ca -or $podCredentials.cert -cne $hostCredentials.cert -or
            $podCredentials.key -cne $hostCredentials.key) { return }
        $test = Invoke-ReadOnlyCommand 'kubectl.exe' ($Management.kubectl + @('-n',$ProbeNamespace,'exec',$ProbePod,'--',
            '/probe','kube-api',$ip,$podCredentials.ca)) 14
        if ($test -cne 'Private Kind API TLS: OK') { return }
        [ordered]@{context=$target.context;clusterUid=$target.uid;api=$podCredentials.server;tlsFromManagementPod=$true}
    }
    if (@($routes).Count -ne $Targets.Count -or (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash -cne $digest) { return }
    [ordered]@{path=$Path;sha256=$digest;routes=@($routes)}
}

function Get-KpcpRecoveryRelay {
    param($Config)
    if (!$RecoveryRelayBinary -or !$RecoveryRelaySha256 -or $Config.PodEndpoint -cne $relayPodEndpoint) { return }
    $binary = Get-KpcpLocalFile $RecoveryRelayBinary
    if ((Get-FileHash -LiteralPath $binary -Algorithm SHA256).Hash -ine $RecoveryRelaySha256) { return }
    $privateFolder = Split-Path -Parent (Get-KpcpLocalFile $E2EConfigPath)
    if (!$Config.TransportScopeFile -or !$Config.FinalSafetyFaultFile) { return }
    $scope = [IO.Path]::GetFullPath($Config.TransportScopeFile)
    $fault = [IO.Path]::GetFullPath($Config.FinalSafetyFaultFile)
    if ($scope -cne $Config.TransportScopeFile -or $fault -cne $Config.FinalSafetyFaultFile -or $scope -ieq $fault -or
        (Split-Path -Parent $scope) -ine $privateFolder -or (Split-Path -Parent $fault) -ine $privateFolder -or
        (Test-Path -LiteralPath $scope) -or (Test-Path -LiteralPath $fault)) { return }
    $listeners = @(Get-NetTCPConnection -State Listen -LocalPort $relayPort -ErrorAction SilentlyContinue)
    if ($listeners.Count -ne 1 -or $listeners[0].LocalAddress -cne '127.0.0.1') { return }
    $owner = Get-CimInstance Win32_Process -Filter "ProcessId=$($listeners[0].OwningProcess)" -OperationTimeoutSec 3
    if (!$owner -or $owner.ExecutablePath -ine $binary) { return }
    $arguments = @($binary,'--listen',"127.0.0.1:$relayPort",'--upstream',$hostEndpoint,'--scope-file',$scope,'--fault-file',$fault)
    $pattern = '^' + (($arguments | ForEach-Object { $p=[regex]::Escape($_); '(?:"' + $p + '"|' + $p + ')' }) -join '\s+') + '$'
    if ($owner.CommandLine -inotmatch $pattern) { return }
    $body = Invoke-ReadOnlyCommand 'curl.exe' @('--disable','--silent','--noproxy','*','--max-time','3','--write-out',"`n%{http_code}","http://127.0.0.1:$relayPort/")
    if ($body -notmatch '^unknown test resource scope\r?\n\s*403$') { return }
    [ordered]@{pid=$owner.ProcessId;sha256=$RecoveryRelaySha256;host='127.0.0.1';port=$relayPort;unscopedRequestStatus=403}
}

function Test-KpcpPodRoute {
    param($Target)
    $argsPod = @('-n',$ProbeNamespace)
    $podText = Invoke-ReadOnlyCommand 'kubectl.exe' ($Target.kubectl + $argsPod + @('get','pod',$ProbePod,'-o','json'))
    if (!$podText) { return }
    $pod = $podText | ConvertFrom-Json -AsHashtable
    if ($pod.status.phase -cne 'Running' -or $pod.spec.hostNetwork -or $pod.spec.automountServiceAccountToken -ne $false -or
        !$pod.spec.securityContext.runAsNonRoot -or $pod.spec.volumes.Count -or $pod.spec.initContainers.Count -or $pod.spec.ephemeralContainers.Count -or
        $pod.spec.containers.Count -ne 1 -or $pod.spec.containers[0].imagePullPolicy -cne 'Never' -or
        !$pod.spec.containers[0].securityContext.readOnlyRootFilesystem -or $pod.spec.containers[0].securityContext.privileged -or
        $pod.spec.containers[0].securityContext.allowPrivilegeEscalation -ne $false) { return }
    $result = Invoke-ReadOnlyCommand 'kubectl.exe' ($Target.kubectl + $argsPod + @('exec',$ProbePod,'--','/probe')) 16
    if ($result -notmatch 'HTTP health: 200 pro' -or $result -notmatch 'STS GetCallerIdentity: mock account 000000000000' -or
        $result -notmatch 'S3 ListBuckets: OK' -or $result -notmatch 'IAM ListRoles: OK') { return }
    [ordered]@{context=$Target.context;clusterUid=$Target.uid;podUid=$pod.metadata.uid;
        imageId=$pod.status.containerStatuses[0].imageID;awsMockAccount='000000000000'}
}

function Get-KpcpExperimentProof {
    if (!$Cluster -or $ExpectedClusterUid -eq [guid]::Empty -or !$ProbeNamespace -or !$ProbePod -or !$E2EConfigPath) { return }
    $configPath = Get-KpcpLocalFile $E2EConfigPath
    $configDigest = (Get-FileHash -LiteralPath $configPath -Algorithm SHA256).Hash
    $config = Read-KpcpJson $configPath
    if ($config.Context -cne "kind-$Cluster" -or $config.HostEndpoint -cne $hostEndpoint -or
        $config.PodEndpoint -cnotin $podEndpoint,$relayPodEndpoint -or $config.Keys -icontains 'AWSProfile') { return }
    $kubeconfig = Get-KpcpLocalFile $config.Kubeconfig
    $kubeDigest = (Get-FileHash -LiteralPath $kubeconfig -Algorithm SHA256).Hash
    $relay = if ($config.PodEndpoint -ceq $relayPodEndpoint) { Get-KpcpRecoveryRelay $config }
    if ($config.PodEndpoint -ceq $relayPodEndpoint -and !$relay) { return }
    $targetName = $SecondCluster
    if ($config.SecondContext -and $config.SecondContext -cmatch '^kind-([a-z0-9][a-z0-9-]{0,44})$') {
        if (!$targetName) { $targetName = $Matches[1] }
    }
    if ($targetName) {
        if ($targetName -ceq $Cluster -or $config.SecondContext -cne "kind-$targetName") { return }
        $secondary = Get-KpcpKindTarget $targetName $ExpectedSecondClusterUid $kubeconfig
        if (!$secondary -or $secondary.uid -ceq $ExpectedClusterUid.ToString()) { return }
        $secondaryRoute = Test-KpcpPodRoute $secondary
        if (!$secondaryRoute) { return }
    } elseif ($config.SecondContext) { return }
    $primary = Get-KpcpKindTarget $Cluster $ExpectedClusterUid $kubeconfig
    if (!$primary) { return }
    $primaryRoute = Test-KpcpPodRoute $primary
    if (!$primaryRoute) { return }
    $targets = @($primary,$secondary | Where-Object { $_ })
    if (!(Test-KpcpKubeContexts $kubeconfig @($targets.context))) { return }
    if ($config.ControllerImage -and !$config.ControllerKubeconfig) { return }
    $controller = if ($config.ControllerKubeconfig) { Get-KpcpControllerProof (Get-KpcpLocalFile $config.ControllerKubeconfig) $kubeconfig $primary $targets }
    if ($config.ControllerKubeconfig -and !$controller) { return }
    if ($relay) {
        foreach ($target in $targets) {
            $relayTest = Invoke-ReadOnlyCommand 'kubectl.exe' ($target.kubectl + @('-n',$ProbeNamespace,'exec',$ProbePod,'--','/probe','recovery-relay')) 14
            if ($relayTest -notmatch '(?m)^Private LocalStack recovery relay: unscoped request denied \(403\)\s*$') { return }
        }
        $relay.podScopeGuards = $targets.Count
    }
    $totalNodes = $primary.readyNodes + [int]$secondary.readyNodes
    if ($BootstrapFile -and $totalNodes -ne $PlannedNodeCount) { return }
    if ((Get-FileHash -LiteralPath $configPath -Algorithm SHA256).Hash -cne $configDigest -or
        (Get-FileHash -LiteralPath $kubeconfig -Algorithm SHA256).Hash -cne $kubeDigest) { return }
    [ordered]@{name=$Cluster;uid=$primary.uid;context=$primary.context;readyNodes=$totalNodes;
        primaryRoute=$primaryRoute;secondaryRoute=$secondaryRoute;podEndpoint=$config.PodEndpoint;controller=$controller;relay=$relay;
        configPath=$configPath;kubeconfig=$kubeconfig;
        configSha256=$configDigest;kubeconfigSha256=$kubeDigest}
}
