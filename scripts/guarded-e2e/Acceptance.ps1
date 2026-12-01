#Requires -Version 7.2
$ErrorActionPreference = 'Stop'
Assert-KpcpSafeBoundary
$plan = Read-KpcpJson (Join-Path (Get-Location).ProviderPath 'inputs.json')
$images = Read-KpcpJson (Join-Path $plan.run 'images/images.json')
if ($plan.config -cne $env:KPCP_E2E_CONFIG -or !$images.workingSourceSHA256) { throw 'The accepted source or run identity is missing.' }
$env:KPCP_E2E_EVIDENCE_DIR = Join-Path $plan.run 'receipts'
$env:KPCP_TEST_STORAGE_DIR = Join-Path $plan.run 'storage'
$env:KPCP_TEST_PROVIDER_MIRROR = $plan.mirror
$env:KPCP_SOURCE_SHA = $images.workingSourceSHA256
$env:KPCP_TEST_LOCALSTACK_ENDPOINT = 'http://127.0.0.1:4566'
$env:GOPROXY='off'; $env:GOSUMDB='off'; $env:GOTOOLCHAIN='local'
if (Test-Path -LiteralPath 'D:\DevCache\go-mod') { $env:GOMODCACHE='D:\DevCache\go-mod' }
if (Test-Path -LiteralPath 'D:\DevCache\go-build') { $env:GOCACHE='D:\DevCache\go-build' }
$env:KPCP_RECOVERY_ONLY=''; $env:KPCP_HALTER_ONLY=''; $env:KPCP_FINAL_SAFETY=''; $env:KPCP_ACCEPTED_RECOVERY=''
$env:KPCP_FINAL_GATE=''
$env:KPCP_ACCEPTED_IMMUTABLE_BASELINE=''
$env:KPCP_ACCEPTED_MULTI_TARGET_BASELINE=''
$filter = '^TestLifecycle$'
$timeout = '72m'
if ($plan.lane -eq 'Core') {
    Invoke-KpcpGuardedMutation -Name 'localstack-native-lock-and-artifact-lifecycle' -Action {
        go.exe -C $plan.repo test ./internal/artifacts -run '^TestLocalStackIntegration$' -v -count=1 -timeout 8m |
            Tee-Object -FilePath (Join-Path $plan.run 'native-lock.log')
        if ($LASTEXITCODE) { throw 'The guarded LocalStack native lock regression failed.' }
    }
    $env:KPCP_FINAL_SAFETY='1'
    if ($plan.immutableBaseline) {
        $baseline = $plan.immutableBaseline
        $previous = Read-KpcpJson (Join-Path $baseline 'images/images.json')
        $baselineLog = Get-Content -LiteralPath (Join-Path $baseline 'acceptance.log') -Raw
        $baselineGuard = Get-Content -LiteralPath ($baseline + '.guard.log') -Raw
        $guardMatch = [regex]::Match($baselineGuard,'guard\\(\d{8}-\d{6}-[a-f0-9]{8})\\events\.jsonl')
        if (!$guardMatch.Success -or $baselineGuard -notmatch '(?m)^E2E_PREFLIGHT=GO\.') {
            throw 'The selected immutable baseline was not admitted by Infrastructure Guard.'
        }
        $oldLease = Join-Path (Join-Path $plan.infra 'guard') $guardMatch.Groups[1].Value
        $stop = Read-KpcpJson (Join-Path $oldLease 'stop.json')
        $required = @('tamper','missing','source-tamper','backend-tamper','report-missing','report-tamper',
            'plan-missing','terminal-tamper','credential-change','expired')
        $proof = @{}
        foreach ($receipt in (Get-ChildItem -LiteralPath (Join-Path $baseline 'receipts') -File -Filter '*.json')) {
            if ($receipt.Name -notmatch '-(?:rejected|expired-superseded-blocked)\.json$') { continue }
            $entry = Read-KpcpJson $receipt.FullName
            if ($entry.test -cne 'TestLifecycle/B_ImmutableEvidence' -or $entry.sourceSHA -cne $images.workingSourceSHA256 -or
                ($stop -and ([datetimeoffset]$entry.at -ge [datetimeoffset]$stop.time))) { continue }
            $prefix = [regex]::Escape($entry.runID)
            foreach ($case in $required) {
                $suffix = if ($case -eq 'expired') { 'expired-superseded-blocked' } else { "$case-rejected" }
                if ($receipt.Name -cmatch "^$prefix-$suffix\.json$") {
                    $proof[$case] = (Get-FileHash -LiteralPath $receipt.FullName).Hash
                }
            }
        }
        if ($previous.workingSourceSHA256 -cne $images.workingSourceSHA256 -or
            $previous.images.controller -cne $images.images.controller -or $previous.images.runner -cne $images.images.runner -or
            $baselineLog -notmatch '(?m)^\s*--- PASS: TestLifecycle/B_ImmutableEvidence \(' -or $proof.Count -ne $required.Count) {
            throw 'The immutable baseline is incomplete, changed, or was recorded after its Guard stop.'
        }
        $env:KPCP_ACCEPTED_IMMUTABLE_BASELINE='1'
        Write-KpcpAtomicJson (Join-Path $plan.run 'immutable-baseline-reused.json') @{
            run=[IO.Path]::GetFileName($baseline); previousLease=$guardMatch.Groups[1].Value
            firstStop=$stop.time; source=$images.workingSourceSHA256; images=$images.images; checks=$proof
        }
        if (!$plan.target) {
            $test = [regex]::Match($baselineLog,'(?m)^\s*--- PASS: TestLifecycle/D_MultiTarget \(([0-9.]+)s\)')
            $isolation = @{}
            $latest = [DateTimeOffset]::MinValue
            foreach ($case in @('plans','states','recovered')) {
                $receipts = @(Get-ChildItem -LiteralPath (Join-Path $baseline 'receipts') -File -Filter "*-isolation-$case.json")
                if ($receipts.Count -ne 1) { throw 'Missing exact dual-target receipt.' }
                $entry = Read-KpcpJson $receipts[0].FullName
                if ($entry.test -cne 'TestLifecycle/D_MultiTarget' -or $entry.sourceSHA -cne $images.workingSourceSHA256) {
                    throw 'Dual-target evidence belongs to another driver or run.'
                }
                $isolation[$case] = @{body=$entry.evidence;sha256=(Get-FileHash -LiteralPath $receipts[0].FullName).Hash}
                if ([DateTimeOffset]$entry.at -gt $latest) { $latest = [DateTimeOffset]$entry.at }
            }
            $targetProof = $isolation.plans.body
            if (!$test.Success -or !$targetProof.multiCluster -or !$targetProof.clusterAUID -or !$targetProof.clusterBUID -or
                $targetProof.clusterAUID -ceq $targetProof.clusterBUID -or !$isolation.recovered.body.controllerRestartDuringContention -or
                (!$stop -and $baselineGuard -notmatch '(?m)^GUARD_RUN=COMPLETED\.')) {
                throw 'The previous run did not verify both actual target identities and failover.'
            }
            # Add the whole test duration to the last receipt for a conservative end bound.
            $duration = [double]::Parse($test.Groups[1].Value,[Globalization.CultureInfo]::InvariantCulture)
            $completionBound = $latest.AddSeconds([math]::Ceiling($duration))
            if ($stop -and $completionBound -ge [DateTimeOffset]$stop.time) {
                throw 'Dual-target run completion cannot be placed before the Guard stop.'
            }
            $env:KPCP_ACCEPTED_MULTI_TARGET_BASELINE='1'
            Write-KpcpAtomicJson (Join-Path $plan.run 'multi-target-baseline-reused.json') @{
                run=[IO.Path]::GetFileName($baseline); previousLease=$guardMatch.Groups[1].Value
                source=$images.workingSourceSHA256; images=$images.images; completionBound=$completionBound.ToString('o')
                firstStop=$stop.time; managementUID=$targetProof.clusterAUID; targetUID=$targetProof.clusterBUID
                plansSHA256=$isolation.plans.sha256; statesSHA256=$isolation.states.sha256; recoveredSHA256=$isolation.recovered.sha256
            }
        }
    }
    if (!$plan.target -and $env:KPCP_ACCEPTED_MULTI_TARGET_BASELINE -cne '1') {
        throw 'Core requires live dual-target coverage or exact verified evidence from the same build.'
    }
    if ($plan.recoveryProof) {
        $prior = Read-KpcpJson (Join-Path $plan.recoveryProof 'images/images.json')
        $priorInput = Read-KpcpJson (Join-Path $plan.recoveryProof 'inputs.json')
        $declaredClusters = @($priorInput.management,$priorInput.target | Where-Object { $_ })
        $completionPath = $plan.recoveryProof
        $log = Get-Content -LiteralPath (Join-Path $plan.recoveryProof 'acceptance.log') -Raw
        $runGuard = Get-Content -LiteralPath ($plan.recoveryProof + '.guard.log') -Raw
        $guardSentinel = $runGuard -match '(?m)^GUARD_RUN=COMPLETED\.'
        if (!$guardSentinel -and (Test-Path -LiteralPath ($plan.recoveryProof + '-close/inputs.json'))) {
            $close = $plan.recoveryProof + '-close'
            $closeInput = Read-KpcpJson (Join-Path $close 'inputs.json')
            $convergence = Read-KpcpJson (Join-Path $close 'convergence-verified.json')
            $storage = Read-KpcpJson (Join-Path $close 'bootstrap-storage-closed.json')
            $closeGuard = Get-Content -LiteralPath ($close + '.guard.log') -Raw
            $guardSentinel = $runGuard -match '(?m)^E2E_PREFLIGHT=GO\.' -and
                $closeGuard -match '(?m)^GUARD_RUN=COMPLETED\.' -and
                $convergence.guardRunId -and $convergence.guardRunId -ceq $storage.guardRunId -and
                $closeGuard.Contains($convergence.guardRunId) -and $closeInput.originalRun -ceq $plan.recoveryProof -and
                $convergence.sourceSHA -ceq $images.workingSourceSHA256 -and $convergence.observedFinally -ceq 'Succeeded' -and
                $convergence.businessObjectsAbsent -and $convergence.businessBucketsAbsent -and $storage.terraformOnly -and
                $storage.ownedNamespace -ceq $convergence.namespace -and $storage.namespaceUID -ceq $convergence.namespaceUID
            if ($guardSentinel) { $completionPath = $close }
        }
        $cleanup = Read-KpcpJson (Join-Path $completionPath 'cleanup.json')
        $cases = @('F01_PartialDestroyApply','F02_F03_MissingDestroyTerminal','E04_AmbiguousApply','E05_PartialApply',
            'F04_RecoveryAndCleanup/f-partial','F04_RecoveryAndCleanup/f-terminal','F04_RecoveryAndCleanup/e-ambiguous',
            'F04_RecoveryAndCleanup/e-partial')
        $missing = @($cases | Where-Object {
            $log -notmatch ('(?m)^\s*--- PASS: TestLifecycle/FinalSafety/' + [regex]::Escape($_) + ' \(')
        })
        $negative = @(Get-ChildItem -LiteralPath (Join-Path $plan.recoveryProof 'receipts') -File |
            Where-Object Name -Match 'recovery-(artifact-rejected|state-drift-rejected|expiry-rejected|foreign-context-rejected)\.json$')
        if ($guardSentinel -and $priorInput.lane -ceq 'Recovery' -and $declaredClusters.Count -in 1,2 -and
            (($cleanup.clusters.cluster | Sort-Object) -join '|') -ceq (($declaredClusters | Sort-Object) -join '|') -and
            !@($cleanup.clusters | Where-Object { !$_.allNodesAbsent }).Count -and !$missing.Count -and $negative.Count -eq 4 -and
            $prior.images.controller -ceq $images.images.controller -and $prior.images.runner -ceq $images.images.runner -and
            $prior.workingSourceSHA256 -ceq $images.workingSourceSHA256) {
            $env:KPCP_ACCEPTED_RECOVERY='1'
            Write-KpcpAtomicJson (Join-Path $plan.run 'recovery-evidence-reused.json') ([ordered]@{
                recoveredRun=[IO.Path]::GetFileName($plan.recoveryProof); completedBy=[IO.Path]::GetFileName($completionPath)
                images=$images.images; cases=$cases
                acceptanceSHA256=(Get-FileHash -LiteralPath (Join-Path $plan.recoveryProof 'acceptance.log')).Hash
                negativeReceiptSHA256=@($negative | ForEach-Object { (Get-FileHash -LiteralPath $_.FullName).Hash })
            })
        } else {
            Write-Output 'Prior recovery evidence could not be bound to this exact build. Run the recovery cases in this lane.'
        }
    }
}
if ($plan.lane -eq 'Recovery') { $env:KPCP_RECOVERY_ONLY='1'; $filter='^TestLifecycle$/^FinalSafety$'; $timeout='38m' }
$env:KPCP_HALTER_CONTINUATION=''
if ($plan.lane -eq 'Halter') {
    $env:KPCP_HALTER_ONLY='1'
    $filter='^TestLifecycle$/^HalterComposition$'
    $timeout='38m'
    if ($plan.halterCheckpoint) {
        $env:KPCP_HALTER_CONTINUATION=$plan.halterCheckpoint
        $filter='^TestHalterContinuation$'
    }
}
$testBinary = Join-Path $plan.run 'acceptance.test.exe'
Invoke-KpcpGuardedMutation -Name "go-$($plan.lane)-acceptance" -Action {
    go.exe -C $plan.repo test -c -o $testBinary ./e2e
    if ($LASTEXITCODE) { throw 'The live acceptance driver did not compile.' }
    $driver = [ordered]@{
        sha256=(Get-FileHash -LiteralPath $testBinary).Hash.ToLowerInvariant()
        filter=$filter; go=(go.exe version); imagesSourceSHA256=$images.workingSourceSHA256
    }
    Write-KpcpAtomicJson (Join-Path $plan.run 'acceptance-driver.json') $driver
    Push-Location (Join-Path $plan.repo 'e2e')
    try {
        $testArguments = @("-test.run=$filter",'-test.v','-test.count=1',"-test.timeout=$timeout")
        & $testBinary @testArguments |
            Tee-Object -FilePath (Join-Path $plan.run 'acceptance.log')
        $testExit = $LASTEXITCODE
        if (Test-KpcpStopRequest) {
            $clusters = Read-KpcpJson (Join-Path $plan.run 'clusters.json')
            $settled = @()
            foreach ($name in @($plan.management,$plan.target | Where-Object { $_ })) {
                $kube = @('--kubeconfig',$clusters[$name].kubeconfig,'--context',"kind-$name",'--request-timeout=12s')
                $objects = kubectl.exe @kube get jobs,pods,deployments -A -o json
                if ($LASTEXITCODE) { throw "Cannot prove the stopped workloads for $name." }
                $unfinished = @(($objects | Out-String | ConvertFrom-Json -AsHashtable).items | Where-Object {
                    ($_.kind -eq 'Job' -and ($_.status.active -gt 0 -or (!$_.spec.suspend -and !($_.status.conditions | Where-Object {
                        $_.type -in 'Complete','Failed' -and $_.status -eq 'True' })))) -or
                    ($_.kind -eq 'Pod' -and $_.status.phase -in 'Running','Pending','Unknown' -and
                        (($_.metadata.name,@($_.spec.containers.image) -join ' ') -match '(?i)terraform|kpcp.*runner|tf-runner')) -or
                    ($_.kind -eq 'Deployment' -and $_.metadata.labels.'app.kubernetes.io/name' -like 'kpcp-*-controller' -and $_.spec.replicas -gt 0)
                })
                if ($unfinished.Count) { throw "Unfinished workloads in $name keep the Guard lease active." }
                $settled += $name
            }
            Write-KpcpAtomicJson (Join-Path $plan.run 'cooperative-stop.json') @{settled=$settled;testExit=$testExit}
            return
        }
        if ($testExit) { throw "The guarded $($plan.lane) E2E failed. Keep the lease and fixture identities for reconciliation." }
    } finally {
        Pop-Location
    }
}
if ($plan.lane -eq 'Core') {
    Invoke-KpcpGuardedMutation -Name 'verify-target-startup-on-controller-image' -Action {
        $startupArguments = @('-test.run=^TestTargetStartupRejectsInvalidBinding$','-test.v','-test.count=1','-test.timeout=3m')
        & $testBinary @startupArguments | Tee-Object -FilePath (Join-Path $plan.run 'target-startup.log')
        if ($LASTEXITCODE) { throw 'The exact Controller image did not pass target startup rejection.' }
    }
}
