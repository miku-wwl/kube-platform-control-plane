#Requires -Version 7.2
$ErrorActionPreference = 'Stop'
Assert-KpcpSafeBoundary
$run = (Get-Location).ProviderPath
$plan = Read-KpcpJson (Join-Path $run 'inputs.json')
$record = Read-KpcpJson (Join-Path $run 'provider-mirror.json')
$resultName = if ($plan.lane -ceq 'Halter') { 'halter-current-passed.json' } else { 'core-and-recovery-passed.json' }
$closed = Read-KpcpJson (Join-Path $run $resultName)
$cfg = Read-KpcpJson $plan.config
$api = @('--kubeconfig',$cfg.Kubeconfig,'--context',$cfg.Context,'--request-timeout=10s')
$docker = @('--context','desktop-linux')
$name = "kpcp-closure-mirror-$($plan.owner)"
if ($record.policy -cne $name -or $record.mount -cne "/run/$name" -or
    $record.managementNode -cne "$($plan.management)-control-plane" -or $closed.guardRunId -cne $env:KPCP_INFRA_RUN_ID) {
    throw 'The mirror cleanup does not match this live guarded fixture.'
}
$id = docker.exe @docker inspect --format '{{.Id}}' $record.managementNode
if ($LASTEXITCODE -or $id -cne $record.nodeID) { throw 'The mirror node UID changed.' }
$ns = kubectl.exe @api get namespace $record.namespace --ignore-not-found -o name
if ($LASTEXITCODE -or $ns) { throw 'Finish normal experiment namespace deletion before removing the mirror.' }
Invoke-KpcpGuardedMutation -Name 'release-reviewed-ephemeral-provider-mirror' -Action {
    $resources = [ordered]@{
        mutatingadmissionpolicybinding='mutatingadmissionpolicybindings'
        mutatingadmissionpolicy='mutatingadmissionpolicies'
    }
    foreach ($kind in $resources.Keys) {
        $o = kubectl.exe @api get "$kind/$name" -o json | ConvertFrom-Json -AsHashtable
        if ($LASTEXITCODE -or $o.metadata.labels.'platform.example.io/qa-run' -cne $plan.owner -or !$o.metadata.uid) {
            throw 'The admission object experiment ownership changed.'
        }
        $body = Join-Path $run 'provider-mirror-delete-options.json'
        Write-KpcpAtomicJson $body @{apiVersion='v1';kind='DeleteOptions';preconditions=@{uid=$o.metadata.uid}}
        kubectl.exe @api delete "--raw=/apis/admissionregistration.k8s.io/v1/$($resources[$kind])/$name" -f $body | Out-Null
        if ($LASTEXITCODE) { throw 'Could not delete the exact owned admission object.' }
    }
    docker.exe @docker exec $record.managementNode umount $record.mount
    if ($LASTEXITCODE) { throw 'Could not unmount the exact test mirror.' }
    docker.exe @docker exec $record.managementNode rmdir $record.mount
    if ($LASTEXITCODE) { throw 'The owned node mirror mount directory is not empty.' }
    Write-KpcpAtomicJson (Join-Path $run 'provider-mirror-released.json') @{
        runId=$env:KPCP_INFRA_RUN_ID; nodeID=$id; policy=$name; unmounted=$true
    }
}
