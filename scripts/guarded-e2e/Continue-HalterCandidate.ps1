#Requires -Version 7.2
$ErrorActionPreference='Stop'
Assert-KpcpSafeBoundary
$run=(Get-Location).ProviderPath
$plan=Read-KpcpJson (Join-Path $run 'inputs.json')
$images=Read-KpcpJson (Join-Path $run 'halter-candidate-images.json')
$freeze=Read-KpcpJson $plan.finalCoreProof
$cfg=Read-KpcpJson $plan.config
$cp=Read-KpcpJson $plan.halterCheckpoint
if($plan.lane -cne 'Halter' -or $plan.config -cne $env:KPCP_E2E_CONFIG -or !$images.runnerFilesystemIdentical -or
    !$images.runnerExecutionConfigIdentical -or $freeze.workingSourceSHA256 -cne $images.sourceSHA){throw 'The live Halter candidate identity changed.'}
if($images.guardRunId -cne $env:KPCP_INFRA_RUN_ID){
    $previous=Read-KpcpJson (Join-Path $run 'formal-continuation-checkpoint.json')
    if(!$cp.upgrade.resumedControllerUpgrade -or $previous.priorGuard -cne $images.guardRunId -or
        $previous.controllerUID -cne $cp.controllerUID -or $previous.originalApplyUID -cne $cp.applyUID -or
        $previous.nodeID -cne $cp.upgrade.managementNodeID -or $previous.configSHA256 -cne (Get-FileHash -LiteralPath $plan.config).Hash){
        throw 'The earlier guarded setup is not attributable to this exact fixture.'
    }
    $bindings=@{
        'halter-candidate-images.json'=$previous.imagesSHA256
        'provider-mirror.json'=$previous.mirrorSHA256
        'pod-egress.json'=$previous.egressSHA256
        'mounted-private-routes.json'=$previous.mountedRoutesSHA256
    }
    foreach($file in $bindings.Keys){
        if($bindings[$file] -cne (Get-FileHash -LiteralPath (Join-Path $run $file)).Hash){throw "The guarded setup differs at $file."}
    }
    $node="$($plan.management)-control-plane"
    $docker=@('--context','desktop-linux')
    $actual=docker.exe @docker inspect --format '{{.Id}}' $node
    if($LASTEXITCODE -or $actual -cne $previous.nodeID){throw 'The admitted setup node changed.'}
    foreach($entry in $images.imported){
        $live=docker.exe @docker exec $node crictl inspecti $entry.ref|ConvertFrom-Json -AsHashtable
        if($LASTEXITCODE -or $entry.nodeID -cne $actual -or $live.status.id -cne $entry.criImageID -or
            $live.status.repoDigests -cnotcontains $entry.ref){throw 'A pinned image changed since the earlier admitted import.'}
    }
    $preparedMirror=Read-KpcpJson (Join-Path $run 'provider-mirror.json')
    $bin="$($preparedMirror.mount)/mirror/registry.terraform.io/hashicorp/aws/5.100.0/linux_amd64/terraform-provider-aws_v5.100.0_x5"
    $hash=docker.exe @docker exec $node sha256sum $bin
    if($LASTEXITCODE -or ($hash -split '\s+')[0] -cne $preparedMirror.binarySHA256){throw 'The lockfile-verified provider mirror changed.'}
    docker.exe @docker exec $node mountpoint -q $preparedMirror.mount
    if($LASTEXITCODE){throw 'The exact provider mirror is no longer mounted.'}
    $k=@('--kubeconfig',$cfg.Kubeconfig,'--context',$cfg.Context,'--request-timeout=10s')
    foreach($kind in 'mutatingadmissionpolicy','mutatingadmissionpolicybinding'){
        $policy=kubectl.exe @k get "$kind/$($preparedMirror.policy)" -o json|ConvertFrom-Json -AsHashtable
        if($LASTEXITCODE -or $policy.metadata.labels.'platform.example.io/qa-run' -cne $plan.owner){throw 'The scoped mirror admission object changed.'}
    }
    kubectl.exe @k -n guard-source exec deployment/fixture -- /fixture-http check-denied-egress
    if($LASTEXITCODE){throw 'The scoped egress test did not revalidate.'}
    Write-KpcpAtomicJson (Join-Path $run 'halter-setup-revalidated.json') @{
        guardRunId=$env:KPCP_INFRA_RUN_ID; priorGuard=$previous.priorGuard; nodeID=$actual; hashes=$bindings; egressDenied=$true
    }
}
$mirror=Read-KpcpJson (Join-Path $run 'provider-mirror.json')
if(!$mirror.actualSymlink -or $mirror.namespaceUID -cne $cp.namespaceUID -or $mirror.alternate -cne $images.candidateRunner){
    throw 'The short-lived mirrored Provider is not bound to both selected Runner manifests.'
}
$env:KPCP_HALTER_CONTINUATION=$plan.halterCheckpoint
$env:KPCP_E2E_EVIDENCE_DIR=Join-Path $run 'receipts'
$env:KPCP_SOURCE_SHA=$images.sourceSHA
$env:GOTOOLCHAIN='local';$env:GOPROXY='off';$env:GOSUMDB='off';$env:GOMAXPROCS='2'
$env:GOMODCACHE='D:\DevCache\go-mod'
$env:GOCACHE=$plan.staticGoCache
$env:GOTMPDIR=$plan.staticGoTemp
$binary=$plan.halterDriver
Invoke-KpcpGuardedMutation -Name 'final-candidate-halter-lifecycle' -Action {
    go.exe -C $plan.repo test -p 2 -c -o $binary ./e2e
    if($LASTEXITCODE){throw 'The exact Halter acceptance driver failed to compile.'}
    Write-KpcpAtomicJson (Join-Path $run 'acceptance-driver.json') @{
        sha256=(Get-FileHash -LiteralPath $binary).Hash.ToLowerInvariant();filter='^TestHalterContinuation$';go=(go.exe version)
        imagesSourceSHA256=$images.sourceSHA;stageConfigSHA256=(Get-FileHash -LiteralPath $plan.config).Hash
    }
    Push-Location (Join-Path $plan.repo 'e2e')
    try {
        $argsForTests=@('-test.run=^TestHalterContinuation$','-test.v','-test.count=1','-test.timeout=42m')
        & $binary @argsForTests 2>&1 | Tee-Object -FilePath (Join-Path $run 'acceptance.log')
        if($LASTEXITCODE){throw 'The Halter lifecycle did not complete. Preserve the exact resource identities.'}
        if(Test-KpcpStopRequest){
            Write-KpcpAtomicJson (Join-Path $run 'cooperative-stop.json') @{runId=$env:KPCP_INFRA_RUN_ID;resumable=$true}
            return
        }
        $log=Get-Content -LiteralPath (Join-Path $run 'acceptance.log') -Raw
        if($log -notmatch '(?m)^--- PASS: TestHalterContinuation \('){throw 'The candidate Halter test did not complete.'}
        $required=@('halter-candidate-upgrade','halter-candidate-controller-pods','halter-initial','halter-expansion-retained',
            'halter-environment-isolation','halter-four-shards','halter-three-shards','halter-two-replicas','halter-one-replica',
            'halter-primary-recovered','halter-worker-recovered','halter-rollout-health','halter-config-converged',
            'halter-app-before-destroy','cache-infra-recovery-cleanup','halter-disposed-test-storage-cache',
            'halter-disposed-test-storage-cache-isolated-final','halter-continuation-closed')
        if($cp.upgrade.resumedControllerUpgrade){$required+='halter-resumed-no-change'}
        if($cp.isolated.fixtureName -ceq 'cache-isolated-final'){$required+='halter-isolated-candidate-runner'}
        if($cp.upgrade.resumedAfterShardContraction){$required+='halter-scaled-volume-reclamation'}
        if($cp.upgrade.resumedAfterFailedRollout){$required+='halter-config-drift-reconciled'}
        $evidence=@{}
        foreach($case in $required){
            $path=Join-Path $env:KPCP_E2E_EVIDENCE_DIR "$($cp.namespace)-$case.json"
            $receipt=Read-KpcpJson $path
            if($receipt.sourceSHA -cne $images.sourceSHA -or $receipt.runID -cne $cp.namespace){throw "Missing candidate Halter receipt $case."}
            $evidence[$case]=(Get-FileHash -LiteralPath $path).Hash
        }
        Write-KpcpAtomicJson (Join-Path $run 'halter-current-passed.json') @{
            guardRunId=$env:KPCP_INFRA_RUN_ID; sourceSHA=$images.sourceSHA; namespaceUID=$cp.namespaceUID
            cases=$evidence; acceptanceSHA256=(Get-FileHash -LiteralPath (Join-Path $run 'acceptance.log')).Hash
        }
    } finally {Pop-Location}
}
