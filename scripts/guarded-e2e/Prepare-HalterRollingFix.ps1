#Requires -Version 7.2
$ErrorActionPreference='Stop'
Assert-KpcpSafeBoundary
$run=(Get-Location).ProviderPath
$plan=Read-KpcpJson (Join-Path $run 'inputs.json')
$c=Read-KpcpJson $plan.config
$p=Read-KpcpJson $plan.halterCheckpoint
$checkpoint=Read-KpcpJson (Join-Path $run 'rolling-repair-checkpoint.json')
$livePath=Join-Path $run 'live-halter-operator-and-storage.json'
$runtime=Read-KpcpJson $livePath
$clusters=Read-KpcpJson (Join-Path $run 'clusters.json')
$m=@('--kubeconfig',$c.Kubeconfig,'--context',$c.Context,'--request-timeout=10s')
$t=@('--kubeconfig',$c.Kubeconfig,'--context',$c.SecondContext,'--request-timeout=10s')
$ns=$p.namespace
$guardNamespace='valkey-cluster-operator-system'
$name='valkey-cluster-operator-controller-manager'
if($plan.lane -cne 'Halter' -or $plan.management -cne $env:KPCP_INFRA_CLUSTER -or
    !$p.upgrade.resumedAfterFailedRollout -or $checkpoint.appUID -cne $p.appUID -or
    $runtime.targetUID -cne $p.targetUID -or $runtime.operator.image -cne 'docker.io/library/kpcp-halter@sha256:4495eb37e7d5a90269ec139c9490e01bd920e4ac31707af4d9368d3ef201009a'){
    throw 'The exact guarded rolling regression and existing operator are required.'
}
$management=kubectl.exe @m -n $ns get deployment "$ns-controller" -o json|ConvertFrom-Json -AsHashtable
if($LASTEXITCODE -or $management.metadata.uid -cne $p.controllerUID -or $management.spec.replicas -ne 0 -or $management.status.replicas -gt 0){
    throw 'The candidate KPCP controller must be parked for the operator-only upgrade.'
}
$targetUID=kubectl.exe @t get namespace kube-system -o 'jsonpath={.metadata.uid}'
if($LASTEXITCODE -or $targetUID -cne $p.targetUID){throw 'The target API identity changed.'}
$docker=@('--context','desktop-linux')
foreach($node in $clusters[$plan.target].nodes.Keys){
    $id=docker.exe @docker inspect --format '{{.Id}}' $node
    if($LASTEXITCODE -or $id -cne $clusters[$plan.target].nodes[$node]){throw 'The exact target node set changed.'}
}
$dep=kubectl.exe @t -n $guardNamespace get deployment $name -o json|ConvertFrom-Json -AsHashtable
if($LASTEXITCODE -or $dep.metadata.uid -cne $runtime.operator.deploymentUID -or $dep.spec.replicas -ne 1 -or
    $dep.spec.template.spec.containers.Count -ne 1 -or $dep.spec.template.spec.containers[0].image -cne $runtime.operator.image){
    throw 'The exact previous Halter operator deployment changed.'
}
$release=Read-KpcpJson (Join-Path $plan.repo 'config/halter/release.json')
$patch=Join-Path $plan.repo "config/halter/$($release.patch)"
$patchSHA=(Get-FileHash -LiteralPath $patch).Hash.ToLowerInvariant()
$tagRevision=$release.tag+'^{commit}'
$revision=git.exe -C $plan.halterSource rev-parse $tagRevision
if($LASTEXITCODE -or $revision -cne $release.revision){throw 'The reviewed local Halter source differs.'}
$build=Join-Path $run 'rolling-operator-build'
$source=Join-Path $build 'source'
$pack=Join-Path $build 'upstream.tar'
$bundle=Join-Path $build 'container'
$metadata=Join-Path $build 'build-metadata.json'
$compiled=Read-KpcpJson (Join-Path $run 'offline-packaging-checkpoint.json')
$manager=Join-Path $bundle 'manager'
if(Test-Path -LiteralPath $build){
    if(!$compiled.operatorUnchanged -or $compiled.patchSHA256 -cne $patchSHA -or
        $compiled.managerSHA256 -cne (Get-FileHash -LiteralPath $manager).Hash.ToLowerInvariant()){
        throw 'The retained offline manager no longer matches the reviewed patch.'
    }
} else {
    $null=New-Item -ItemType Directory -Path $source,$bundle
    git.exe -c core.autocrlf=false -C $plan.halterSource archive --format=tar "--output=$pack" $revision
    if($LASTEXITCODE){throw 'Cannot export the pinned offline source.'}
    tar.exe -xf $pack -C $source
    if($LASTEXITCODE){throw 'Pinned source archive extraction failed.'}
    git.exe -C $source apply --check $patch
    if($LASTEXITCODE){throw 'The scoped patch does not apply to the pinned upstream.'}
    git.exe -C $source apply $patch
    if($LASTEXITCODE){throw 'The role-aware scoped patch failed to apply.'}
}
$env:GOTOOLCHAIN='local';$env:GOPROXY='off';$env:GOSUMDB='off';$env:GOMAXPROCS='2'
$env:GOMODCACHE='D:\DevCache\go-mod';$env:GOCACHE=$plan.staticGoCache;$env:GOTMPDIR=$plan.staticGoTemp
Invoke-KpcpGuardedMutation -Name 'build-and-deploy-the-reviewed-halter-rollout-repair' -Action {
    if(!$compiled){
        $env:GOOS='linux';$env:GOARCH='amd64';$env:CGO_ENABLED='0'
        go.exe -C $source build -p 2 -trimpath -ldflags '-s -w' -o $manager ./cmd
        if($LASTEXITCODE){throw 'The offline Halter manager build failed.'}
    }
    $replacement='docker.io/library/kpcp-halter'
    $tag=$replacement+':'+$revision.Substring(0,8)+'-'+$patchSHA.Substring(0,8)
    $base=Join-Path $build 'existing-base.tar'
    $layout=Join-Path $build 'base-oci'
    $baseDigest=($runtime.operator.image -split '@')[1]
    if(!(Test-Path -LiteralPath $layout)){
        docker.exe @docker image save --output $base $runtime.operator.image
        if($LASTEXITCODE){throw 'The existing exact local OCI base could not be exported.'}
        $entries=@(tar.exe -tf $base)
        if($LASTEXITCODE -or @($entries|Where-Object {$_ -cnotmatch '^(?:index\.json|oci-layout|manifest\.json|repositories|blobs/?|blobs/sha256/?|blobs/sha256/[a-f0-9]{64})$'}).Count){
            throw 'The local exporter returned an unrecognized OCI layout.'
        }
        $null=New-Item -ItemType Directory -Path $layout
        tar.exe -xf $base -C $layout
        if($LASTEXITCODE){throw 'The verified local archive did not extract.'}
    }
    $baseBlob=Join-Path $layout ('blobs/sha256/'+$baseDigest.Substring(7))
    if((Get-FileHash -LiteralPath $baseBlob).Hash.ToLowerInvariant() -cne $baseDigest.Substring(7) -or
        !(Test-Path -LiteralPath (Join-Path $layout 'oci-layout'))){throw 'The exported OCI ancestor did not match its pinned digest.'}
    @('FROM reviewed-local-base','COPY --chown=65532:65532 --chmod=0555 manager /manager') |
        Set-Content -LiteralPath (Join-Path $bundle 'Dockerfile') -Encoding utf8NoBOM
    $buildArgs=@('buildx','build','--platform','linux/amd64','--pull=false','--network=none','--load','--provenance=false',
        '--build-context',"reviewed-local-base=oci-layout://base-oci@$baseDigest",'--metadata-file',$metadata,
        '--label',"org.opencontainers.image.revision=$revision",'--label',"io.kpcp.halter.patch.sha256=$patchSHA",'-t',$tag,'container')
    Push-Location -LiteralPath $build
    try {
        docker.exe @docker @buildArgs
        if($LASTEXITCODE){throw 'The manager could not be packaged on its verified offline OCI ancestor.'}
    } finally {Pop-Location}
    $manifest=(Read-KpcpJson $metadata).'containerimage.digest'
    if($manifest -cnotmatch '^sha256:[a-f0-9]{64}$'){throw 'The patched image manifest is missing.'}
    $new="$replacement@$manifest"
    kind.exe load docker-image --name $plan.target $tag
    if($LASTEXITCODE){throw 'The patched operator image could not be loaded on the original target.'}
    foreach($node in $clusters[$plan.target].nodes.Keys){
        docker.exe @docker exec $node ctr -n k8s.io images tag --force $tag $new | Out-Null
        if($LASTEXITCODE){throw 'Could not pin the operator image on the exact target nodes.'}
    }
    $dep.spec.template.spec.containers[0].image=$new
    $dep|ConvertTo-Json -Depth 42 -Compress|kubectl.exe @t -n $guardNamespace replace -f - -o name
    if($LASTEXITCODE){throw 'Could not update only the guarded Halter operator deployment.'}
    kubectl.exe @t -n $guardNamespace rollout status deployment/$name --timeout=125s
    if($LASTEXITCODE){throw 'The role-aware Halter operator did not start.'}
    $live=kubectl.exe @t -n $guardNamespace get deployment $name -o json|ConvertFrom-Json -AsHashtable
    if($LASTEXITCODE -or $live.metadata.uid -cne $dep.metadata.uid -or $live.status.readyReplicas -ne 1 -or
        $live.spec.template.spec.containers[0].image -cne $new){throw 'The exact operator rollout did not settle.'}
    $pods=(kubectl.exe @t -n $guardNamespace get pods -o json|ConvertFrom-Json -AsHashtable).items
    $own=@($pods|Where-Object {$_.metadata.name -like "$name-*" -and !$_.metadata.deletionTimestamp -and
        $_.spec.containers[0].image -ceq $new -and $_.status.containerStatuses[0].ready})
    if($LASTEXITCODE -or $own.Count -ne 1){throw 'The running Halter operator Pod does not resolve.'}
    $node=$own[0].spec.nodeName
    $observed=($own[0].status.containerStatuses[0].imageID -split '@')[1]
    if($observed -cnotmatch '^sha256:[a-f0-9]{64}$' -or !$clusters[$plan.target].nodes[$node]){throw 'The live OCI reference is not from the exact target.'}
    $hash=docker.exe @docker exec $node sh -ec 'ctr -n k8s.io content get "$1" | sha256sum' sh $observed
    if($LASTEXITCODE -or ('sha256:'+($hash -split '\s+')[0]) -cne $observed){throw 'Cannot verify the live Halter descriptor.'}
    if($observed -cne $manifest){
        $index=docker.exe @docker exec $node ctr -n k8s.io content get $observed|ConvertFrom-Json -AsHashtable
        if($LASTEXITCODE -or $index.mediaType -cne 'application/vnd.oci.image.index.v1+json' -or
            $index.manifests.Count -ne 1 -or $index.manifests[0].digest -cne $manifest){throw 'The live Halter index did not select the new manifest.'}
    }
    $prior=$runtime.operator
    $runtime.guardRun=$env:KPCP_INFRA_RUN_ID
    $runtime.observedAt=[DateTimeOffset]::Now.ToString('o')
    $runtime.operator=@{deploymentUID=$dep.metadata.uid;podUID=$own[0].metadata.uid;image=$new
        observedImageID=$own[0].status.containerStatuses[0].imageID;liveDescriptorDigest=$observed;manifestDigest=$manifest
        nodeID=$clusters[$plan.target].nodes[$node];ready=$true}
    Write-KpcpAtomicJson $livePath $runtime
    Write-KpcpAtomicJson (Join-Path $run 'halter-rolling-operator-repair.json') @{
        sourceRevision=$revision;patchSHA256=$patchSHA;managerSHA256=(Get-FileHash -LiteralPath $manager).Hash.ToLowerInvariant()
        guardRunId=$env:KPCP_INFRA_RUN_ID;originalOperator=$prior;candidateOperator=$runtime.operator
        earlierUnavailablePeak=2;operatorOnly=$true;localBaseDigest=$baseDigest;reusedOfflineManager=[bool]$compiled
    }
}
