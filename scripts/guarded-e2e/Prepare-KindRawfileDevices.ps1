#Requires -Version 7.2
$ErrorActionPreference = 'Stop'
Assert-KpcpSafeBoundary
$plan = Read-KpcpJson (Join-Path (Get-Location).ProviderPath 'inputs.json')
$identities = Read-KpcpJson (Join-Path $plan.run 'clusters.json')
$target = $identities[$plan.target]
if ($plan.lane -cne 'Halter' -or !$target -or $plan.target -cne $env:KPCP_INFRA_SECOND_CLUSTER) {
    throw 'Prepare loop devices only on the admitted stateful target.'
}
$workers = @($target.nodes.Keys | Where-Object { $_ -cmatch '-worker[0-9]*$' })
if ($workers.Count -ne 3) { throw 'The dedicated target must have three known workers.' }
$docker = @('--context','desktop-linux')
$ensure = @'
set -eu
test -c /dev/loop-control
i=8
while [ "$i" -le 31 ]; do
    device="/dev/loop$i"
    if [ ! -e "$device" ]; then
        mknod -m 0660 "$device" b 7 "$i"
    fi
    test ! -L "$device" && test -b "$device"
    test "$(stat -c '%t:%T' "$device")" = "$(printf '7:%x' "$i")"
    i=$((i + 1))
done
'@
Invoke-KpcpGuardedMutation -Name 'prepare-owned-kind-rawfile-devices' -Action {
    $nodes = [ordered]@{}
    foreach ($node in $workers) {
        $id = docker.exe @docker inspect --format '{{.Id}}|{{index .Config.Labels "io.x-k8s.kind.cluster"}}|{{index .Config.Labels "io.x-k8s.kind.role"}}' $node
        if ($LASTEXITCODE -or $id -cne "$($target.nodes[$node])|$($plan.target)|worker") { throw 'The CSI worker identity changed.' }
        docker.exe @docker exec $node sh -c $ensure
        if ($LASTEXITCODE) { throw "Could not verify the Rawfile loop device paths on $node." }
        $nodes[$node] = $target.nodes[$node]
    }
    Write-KpcpAtomicJson (Join-Path $plan.run 'rawfile-devices.json') @{
        clusterUID=$target.uid; workers=$nodes; major=7; firstMinor=8; lastMinor=31; verifiesExistingPaths=$true
    }
}
