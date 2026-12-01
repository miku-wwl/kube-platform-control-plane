#Requires -Version 7.2
$ErrorActionPreference='Stop'
Assert-KpcpSafeBoundary
$run=(Get-Location).ProviderPath
$plan=Read-KpcpJson (Join-Path $run 'inputs.json')
$c=Read-KpcpJson $plan.config
$p=Read-KpcpJson $plan.halterCheckpoint
$proof=Read-KpcpJson (Join-Path $run 'completed-body-checkpoint.json')
$core=Read-KpcpJson $plan.finalCoreProof
$old=Join-Path $run "attempt-$($proof.bodyGuard)/acceptance.log"
if($plan.lane -cne 'Halter' -or $core.result -cne 'GO' -or $proof.appUID -cne $p.appUID -or
    $proof.sourceSHA -cne $core.workingSourceSHA256 -or $proof.logSHA256 -cne (Get-FileHash -LiteralPath $old).Hash -or
    $proof.configSHA256 -cne (Get-FileHash -LiteralPath $plan.config).Hash){throw 'The completed body checkpoint changed.'}
$log=Get-Content -LiteralPath $old -Raw
if($log -notmatch '(?m)^\s+halter_lifecycle_test\.go:\d+: client rate limiter Wait returned an error: context canceled\s*$' -or
    @($log -split '\r?\n'|Where-Object {$_ -match '^--- FAIL:'}).Count -ne 1 -or
    $log -notmatch 'normal finalizers and 1 absent buckets'){
    throw 'The original body outcome or sole canceled cleanup callback differs.'
}
$required=@('halter-candidate-upgrade','halter-candidate-controller-pods','halter-initial','halter-expansion-retained',
    'halter-environment-isolation','halter-four-shards','halter-three-shards','halter-two-replicas','halter-one-replica',
    'halter-primary-pod-recovery','halter-primary-recovered','halter-worker-recovered','halter-rolling-resources','halter-rollout-health',
    'halter-config-converged','halter-config-drift-reconciled','halter-app-before-destroy','cache-infra-recovery-cleanup',
    'halter-disposed-test-storage-cache','halter-disposed-test-storage-cache-isolated-final','halter-scaled-volume-reclamation',
    'halter-continuation-closed','halter-resumed-no-change','halter-isolated-candidate-runner')
$cases=@{}
foreach($key in $required){
    $file=Join-Path $run "receipts/$($p.namespace)-$key.json"
    $item=Read-KpcpJson $file
    $hash=(Get-FileHash -LiteralPath $file).Hash
    if(!$hash -or $proof.receipts[$key] -cne $hash -or $item.sourceSHA -cne $proof.sourceSHA -or
        $item.test -cne 'TestHalterContinuation' -or $item.runID -cne $p.namespace){throw "Missing exact prior receipt $key."}
    $cases[$key]=$hash
}
$m=@('--kubeconfig',$c.Kubeconfig,'--context',$c.Context,'--request-timeout=10s')
$t=@('--kubeconfig',$c.Kubeconfig,'--context',$c.SecondContext,'--request-timeout=10s')
foreach($k in @($m,$t)){
    $jobs=kubectl.exe @k get jobs -A -o name
    if($LASTEXITCODE -or $jobs){throw 'Jobs remain on the exact closed APIs.'}
}
foreach($check in @(
    @{api=$m;name=$p.namespace},
    @{api=$t;name="valkey-cache-$($p.environmentUID)"},
    @{api=$t;name=$proof.shadowNamespace}
)){
    $k=$check.api
    $ns=kubectl.exe @k get "namespace/$($check.name)" --ignore-not-found -o name
    if($LASTEXITCODE -or $ns){throw 'An exact retired namespace remains.'}
}
$vol=kubectl.exe @t get pv -o name
if($LASTEXITCODE -or $vol){throw 'The dedicated target must have no retained test PVs after CSI disposal.'}
$env:KPCP_HALTER_CONTINUATION=$plan.halterCheckpoint
$env:KPCP_HALTER_RETIRED_MARKER='1'
$env:GOTOOLCHAIN='local';$env:GOPROXY='off';$env:GOSUMDB='off';$env:GOMAXPROCS='2'
$env:GOMODCACHE='D:\DevCache\go-mod';$env:GOCACHE=$plan.staticGoCache;$env:GOTMPDIR=$plan.staticGoTemp
$testBin=Join-Path (Split-Path -Parent $plan.halterDriver) 'halter-final-retired-marker.test.exe'
go.exe -C $plan.repo test -p 2 -c -o $testBin ./e2e
if($LASTEXITCODE){throw 'The corrected test driver did not compile.'}
$finalLog=Join-Path $run 'retired-marker-verification.log'
$argsForTests=@('-test.run=^TestHalterRetiredMarker$','-test.v','-test.count=1','-test.timeout=1m')
& $testBin @argsForTests 2>&1|Tee-Object -FilePath $finalLog
if($LASTEXITCODE -or (Get-Content -LiteralPath $finalLog -Raw) -notmatch '(?m)^--- PASS: TestHalterRetiredMarker \('){
    throw 'The corrected fallback did not prove live cleanup of the retired application.'
}
Write-KpcpAtomicJson (Join-Path $run 'halter-current-passed.json') @{
    guardRunId=$env:KPCP_INFRA_RUN_ID;bodyGuardRun=$proof.bodyGuard;sourceSHA=$proof.sourceSHA;namespaceUID=$p.namespaceUID
    cases=$cases;acceptanceSHA256=$proof.logSHA256;retiredMarkerGuardedPass=$true
    retiredMarkerLogSHA256=(Get-FileHash -LiteralPath $finalLog).Hash;retiredMarkerDriverSHA256=(Get-FileHash -LiteralPath $testBin).Hash
}
