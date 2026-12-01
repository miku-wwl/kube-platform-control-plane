#Requires -Version 7.2
$ErrorActionPreference='Stop'
Assert-KpcpSafeBoundary
$run=(Get-Location).ProviderPath
$plan=Read-KpcpJson (Join-Path $run 'inputs.json')
$cfg=Read-KpcpJson $plan.config
$cp=Read-KpcpJson $plan.halterCheckpoint
$clusters=Read-KpcpJson (Join-Path $run 'clusters.json')
$freeze=Read-KpcpJson $plan.finalCoreProof
$images=Read-KpcpJson (Join-Path $run 'images/images.json')
if ($plan.lane -cne 'Halter' -or $plan.management -cne $env:KPCP_INFRA_CLUSTER -or $freeze.result -cne 'GO' -or
    $freeze.workingSourceSHA256 -cne $images.workingSourceSHA256 -or $freeze.images.controller -cne $cp.upgrade.controllerImage -or
    $freeze.images.runner -cne $cp.upgrade.runnerImage -or $images.images.controller -cne $freeze.images.controller -or
    $images.images.runner -cne $freeze.images.runner) {throw 'A matching final Core Freeze is required for Halter.'}
$routes=Read-KpcpJson (Join-Path $run 'private-routes.json')
if ($routes.routes.Count -ne 2 -or !$routes.mountedSecretUID -or
    $routes.verifiedSHA256 -cne (Get-FileHash -LiteralPath $cfg.ControllerKubeconfig).Hash) {
    throw 'The admitted two-target kubeconfig must match the resumed route proof.'
}
$docker=@('--context','desktop-linux')
$node="$($plan.management)-control-plane"
$id=docker.exe @docker inspect --format '{{.Id}}' $node
if($LASTEXITCODE -or $id -cne $clusters[$plan.management].nodes[$node]){throw 'The exact Halter management node changed.'}
$legacy=docker.exe @docker image inspect $cfg.RunnerImage | ConvertFrom-Json -AsHashtable
$candidate=docker.exe @docker image inspect $cp.upgrade.runnerImage | ConvertFrom-Json -AsHashtable
if($LASTEXITCODE -or !$legacy -or !$candidate -or
    ($legacy.RootFS.Layers -join '|') -cne ($candidate.RootFS.Layers -join '|')) {throw 'The original Terraform runner executable filesystem changed.'}
foreach($field in 'Env','Entrypoint','Cmd','User','WorkingDir','Volumes','StopSignal'){
    if (($legacy.Config[$field]|ConvertTo-Json -Compress) -cne ($candidate.Config[$field]|ConvertTo-Json -Compress)) {
        throw "The retained Runner execution configuration differs at $field."
    }
}
Invoke-KpcpGuardedMutation -Name 'import-existing-final-candidate-into-halter-management' -Action {
    $imported=@()
    foreach($name in @('controller','runner')){
        $reference=$images.images[$name]
        $tag=($reference -split '@',2)[0]+':'+$images.workingSourceSHA256.Substring(0,16)
        $engine=docker.exe @docker image inspect $tag | ConvertFrom-Json -AsHashtable
        $shortRef=$reference.Substring('docker.io/library/'.Length)
        if($LASTEXITCODE -or ($engine.RepoDigests -cnotcontains $reference -and $engine.RepoDigests -cnotcontains $shortRef) -or
            $engine.Os -cne 'linux' -or $engine.Architecture -cne 'amd64'){
            throw "The accepted $name image is unavailable in the local engine."
        }
        kind.exe load docker-image --name $plan.management $tag
        if($LASTEXITCODE){throw "Could not load the existing $name without a rebuild."}
        docker.exe @docker exec $node ctr -n k8s.io images tag --force $tag $reference
        if($LASTEXITCODE){throw "The accepted $name digest was not registered in the dedicated node."}
        $observed=docker.exe @docker exec $node crictl inspecti $reference | ConvertFrom-Json -AsHashtable
        if($LASTEXITCODE -or !$observed.status.id){throw 'The accepted manifest does not resolve in the owned CRI.'}
        $imported+=@{ref=$reference;nodeID=$id;criImageID=$observed.status.id}
    }
    Write-KpcpAtomicJson (Join-Path $run 'halter-candidate-images.json') @{
        guardRunId=$env:KPCP_INFRA_RUN_ID; sourceSHA=$freeze.workingSourceSHA256; coreProofSHA256=(Get-FileHash -LiteralPath $plan.finalCoreProof).Hash
        imported=$imported; legacyRunner=$cfg.RunnerImage; candidateRunner=$cp.upgrade.runnerImage; runnerFilesystemIdentical=$true; runnerExecutionConfigIdentical=$true
    }
}
Invoke-KpcpGuardedMutation -Name 'refresh-exact-stopped-halter-controller-private-routes' -Action {
    $k=@('--kubeconfig',$cfg.Kubeconfig,'--context',$cfg.Context,'--request-timeout=10s','-n',$cp.namespace)
    $name="$($cp.namespace)-controller"
    $dep=kubectl.exe @k get deployment $name -o json | ConvertFrom-Json -AsHashtable
    if ($LASTEXITCODE -or $dep.metadata.uid -cne $cp.controllerUID -or $dep.spec.replicas -ne 0 -or $dep.status.replicas -gt 0 -or
        @($dep.spec.template.spec.volumes | Where-Object {$_.secret.secretName -ceq "$name-targets"}).Count -ne 1) {
        throw 'The exact earlier deployment must be stopped and mount its owned target Secret.'
    }
    $secret=kubectl.exe @k get secret "$name-targets" -o json | ConvertFrom-Json -AsHashtable
    if ($LASTEXITCODE -or $secret.metadata.uid -cne $routes.mountedSecretUID -or
        $secret.metadata.labels.'platform.example.io/e2e' -cne $cp.namespace -or !$secret.metadata.resourceVersion -or
        $secret.data.Count -ne 2 -or !$secret.data.'targets.json' -or !$secret.data.kubeconfig) {
        throw 'The previously verified target Secret identity differs.'
    }
    $before=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Convert]::FromBase64String($secret.data.kubeconfig)))
    $registry=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Convert]::FromBase64String($secret.data.'targets.json')))
    if ($before -cnotin $routes.legacySHA256,$routes.verifiedSHA256 -or $registry -cne $routes.targetRegistrySHA256) {
        throw 'The original credentials or registry differ from the reviewed route inputs.'
    }
    if ($before -cne $routes.verifiedSHA256) {
        $bytes=[IO.File]::ReadAllBytes($cfg.ControllerKubeconfig)
        if ([Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($bytes)) -cne $routes.verifiedSHA256) {
            throw 'The admitted kubeconfig changed before the guarded update.'
        }
        $secret.data.kubeconfig=[Convert]::ToBase64String($bytes)
        $secret | ConvertTo-Json -Depth 16 -Compress | kubectl.exe @k replace -f - -o name | Out-Null
        if ($LASTEXITCODE) { throw 'The guarded, resourceVersion-fenced private route update failed.' }
    }
    $current=kubectl.exe @k get secret "$name-targets" -o json | ConvertFrom-Json -AsHashtable
    if ($LASTEXITCODE -or $current.metadata.uid -cne $secret.metadata.uid -or
        $current.data.kubeconfig -cne $secret.data.kubeconfig -or $current.data.'targets.json' -cne $secret.data.'targets.json') {
        throw 'The refreshed kubeconfig or the original target registry could not be verified.'
    }
    Write-KpcpAtomicJson (Join-Path $run 'mounted-private-routes.json') @{
        guardRunId=$env:KPCP_INFRA_RUN_ID; secretUID=$current.metadata.uid; controllerUID=$dep.metadata.uid
        oldSHA256=$before; kubeconfigSHA256=$routes.verifiedSHA256; targetRegistrySHA256=$registry
    }
}
