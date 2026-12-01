#Requires -Version 7.2
$ErrorActionPreference='Stop'
Assert-KpcpSafeBoundary
$run=(Get-Location).ProviderPath
$plan=Read-KpcpJson (Join-Path $run 'inputs.json')
$cfg=Read-KpcpJson $plan.config
$cp=Read-KpcpJson $plan.halterCheckpoint
$core=Read-KpcpJson $plan.finalCoreProof
if($plan.lane -cne 'Halter' -or $core.result -cne 'GO' -or $cfg.HostEndpoint -cne 'http://127.0.0.1:4566'){
    throw 'The exact adopted Halter fixture is required.'
}
$k=@('--kubeconfig',$cfg.Kubeconfig,'--context',$cfg.Context,'--request-timeout=12s')
$t=@('--kubeconfig',$cfg.Kubeconfig,'--context',$cfg.SecondContext,'--request-timeout=12s')
$appNamespace="valkey-cache-$($cp.environmentUID)"
$dep=kubectl.exe @k -n $cp.namespace get deployment "$($cp.namespace)-controller" -o json|ConvertFrom-Json -AsHashtable
if($LASTEXITCODE -or $dep.metadata.uid -cne $cp.controllerUID -or $dep.spec.replicas -ne 0 -or
    $dep.spec.template.spec.containers[0].image -cne $cfg.ControllerImage){throw 'The original Controller is not stopped on its prior image.'}
$app=kubectl.exe @t -n $appNamespace get valkeyclusters.cache.halter.io valkey -o json | ConvertFrom-Json -AsHashtable
if($LASTEXITCODE -or $app.metadata.uid -cne $cp.appUID -or $app.metadata.generation -ne 1 -or
    $app.spec.shards -ne 3 -or $app.spec.replicas -ne 1){throw 'The original retained three-shard App identity differs.'}
$claims=@((kubectl.exe @t -n $appNamespace get pvc -o json|ConvertFrom-Json -AsHashtable).items)
if($LASTEXITCODE -or $claims.Count -ne 6){throw 'Expected the six original bound claims.'}
$volumes=@()
foreach($claim in $claims){
    $claimUID=$claim.metadata.uid
    if($cp.upgrade.retainedVolumes[$claimUID] -cne $claim.spec.volumeName -or $claim.status.phase -cne 'Bound' -or
        $claim.status.capacity.storage -cne '2Gi'){throw 'A retained claim changed identity or capacity.'}
    $vol=kubectl.exe @t get pv $claim.spec.volumeName -o json|ConvertFrom-Json -AsHashtable
    if($LASTEXITCODE -or $vol.spec.claimRef.uid -cne $claimUID -or $vol.spec.persistentVolumeReclaimPolicy -cne 'Retain' -or
        $vol.spec.storageClassName -cne $cfg.HalterStorageClass -or !$vol.spec.csi.volumeHandle){throw 'The original Rawfile PV changed.'}
    $volumes+=@{claim=$claim.metadata.name;claimUID=$claimUID;pv=$vol.metadata.name;pvUID=$vol.metadata.uid;csiHandle=$vol.spec.csi.volumeHandle;capacity='2Gi'}
}
Assert-KpcpSafeBoundary
$pods=@((kubectl.exe @t -n $appNamespace get pods -l cache/name=valkey -o json|ConvertFrom-Json -AsHashtable).items)
if($LASTEXITCODE -or $pods.Count -ne 6 -or @($pods|Where-Object{
    $_.status.phase -cne 'Running' -or !($_.status.conditions|Where-Object{$_.type -ceq 'Ready' -and $_.status -ceq 'True'})
}).Count){throw 'All six retained database Pods must be ready for the data read.'}
$access=$pods[0]
$name=$access.metadata.name
$container=@($access.spec.containers|Where-Object image -ceq $cfg.HalterValkeyImage)
if($container.Count -ne 1){throw 'The retained Valkey container could not be identified.'}
$exe=@('-n',$appNamespace,'exec',$name,'-c',$container[0].name,'--')
$info=kubectl.exe @t @exe valkey-cli --raw CLUSTER INFO
if($LASTEXITCODE -or $info -notcontains 'cluster_state:ok' -or $info -notcontains 'cluster_slots_assigned:16384'){
    throw 'The original three-shard data plane did not recover all slots.'
}
$values=kubectl.exe @t @exe sh -ec 'for i in 00 01 02 03 04 05 06 07 08 09 10 11; do valkey-cli -c --raw GET "kpcp-$i"; done'
if($LASTEXITCODE -or @($values).Count -ne 12){throw 'The original test keys were incomplete.'}
for($i=0;$i -lt 12;$i++){if($values[$i] -cne ('value-{0:00}' -f $i)){throw 'A retained test value changed.'}}
$disk=kubectl.exe @t @exe df -Pk /data
if($LASTEXITCODE -or !$disk){throw 'Could not inspect the original expanded filesystem.'}
$row=($disk|Select-Object -Last 1).Trim() -split '\s+'
if($row.Count -ne 6 -or $row[5] -cne '/data' -or [long]$row[1] -ne $cp.expandedKiB){throw 'The actual expanded filesystem geometry changed.'}

Assert-KpcpSafeBoundary
$runs=@((kubectl.exe @k -n $cp.namespace get terraformruns -o json|ConvertFrom-Json -AsHashtable).items)
$planRun=@($runs|Where-Object {$_.metadata.uid -ceq $cp.planUID})
$apply=@($runs|Where-Object {$_.spec.operation -ceq 'Apply'})
if($LASTEXITCODE -or $planRun.Count -ne 1 -or $apply.Count -ne 1 -or $apply[0].metadata.uid -cne $cp.applyUID -or
    $apply[0].spec.approvalUID -cne $cp.approvalUID -or $apply[0].spec.planRunUID -cne $cp.planUID -or
    $apply[0].status.jobUID -cne $cp.jobUID -or $apply[0].status.terminalResultDigest -cne $cp.terminalDigest){
    throw 'The original exact Plan, Approval or Apply identity changed.'
}
$aws=@('--no-cli-pager','--endpoint-url','http://127.0.0.1:4566','--region','us-east-1')
$statePath=Join-Path $run 'retained-halter-state.private.tfstate'
$null=aws.exe @aws s3api get-object --bucket "$($cp.namespace)-state" --key "env:/cache/$($cp.namespace)/state.tfstate" $statePath --output json
if($LASTEXITCODE){throw 'Could not read the original specific workspace.'}
$state=Read-KpcpJson $statePath
$sha=(Get-FileHash -LiteralPath $statePath).Hash.ToLowerInvariant()
if($sha -cne $cp.stateSHA256 -or $state.lineage -cne $cp.stateLineage -or $state.serial -ne $cp.stateSerial){
    throw 'The original workspace digest, lineage or serial changed.'
}
$termPath=Join-Path $run 'retained-halter-terminal.private.json'
$null=aws.exe @aws s3api get-object --bucket $cp.namespace --key "runs/$($cp.applyUID)/terminal-result.json" $termPath --output json
if($LASTEXITCODE -or ('sha256:'+(Get-FileHash -LiteralPath $termPath).Hash.ToLowerInvariant()) -cne $cp.terminalDigest){
    throw 'The original immutable Apply terminal changed.'
}
Write-KpcpAtomicJson (Join-Path $run 'retained-halter-readonly-verified.json') @{
    guardRunId=$env:KPCP_INFRA_RUN_ID;observedAt=[DateTimeOffset]::Now.ToString('o');readonly=$true
    candidateSource=$core.workingSourceSHA256;liveControllerImage=$cfg.ControllerImage;newControllerStarted=$false
    applicationUID=$app.metadata.uid;applicationGeneration=$app.metadata.generation;databasePods=@($pods.metadata.uid)
    actualMountKiB=[long]$row[1];volumeUIDs=$volumes;slots=16384;keysRead=12
    planUID=$cp.planUID;applyUID=$cp.applyUID;approvalUID=$cp.approvalUID;jobUID=$cp.jobUID;terminalDigest=$cp.terminalDigest
    stateSHA256=$sha;lineage=$state.lineage;serial=$state.serial;applicationMutationReplayed=$false
}
