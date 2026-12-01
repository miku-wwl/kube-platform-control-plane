#Requires -Version 7.2
$ErrorActionPreference = 'Stop'
Assert-KpcpSafeBoundary
$plan = Read-KpcpJson (Join-Path (Get-Location).ProviderPath 'inputs.json')
$identities = Read-KpcpJson (Join-Path $plan.run 'clusters.json')
$docker = @('--context','desktop-linux')
if ($plan.lane -ceq 'Halter' -and $plan.finalCoreProof) {
    $config = Read-KpcpJson $plan.config
    $privateRoutes = Read-KpcpJson (Join-Path $plan.run 'private-routes.json')
    if ($privateRoutes.routes.Count -ne $identities.Count -or
        $privateRoutes.verifiedSHA256 -cne (Get-FileHash -LiteralPath $config.ControllerKubeconfig).Hash) {
        throw 'The admitted private route proof is required for the resumed Halter experiment.'
    }
    foreach ($route in $privateRoutes.routes) {
        $name = $route.context.Substring(5)
        $node = "$name-control-plane"
        $cluster = $identities[$name]
        $live = docker.exe @docker inspect --format '{{(index .NetworkSettings.Networks "kind").IPAddress}}' $node
        if ($LASTEXITCODE -or $route.clusterUID -cne $cluster.uid -or $route.nodeID -cne $cluster.nodes[$node] -or
            !$route.tlsFromManagementPod -or $route.verified -cne ('https://{0}:6443' -f $live) -or
            $live -cnotmatch '^(?:10\.\d{1,3}\.|192\.168\.|172\.(?:1[6-9]|2[0-9]|3[01])\.)\d{1,3}\.\d{1,3}$') {
            throw 'An owned Halter API route changed after private TLS verification.'
        }
        $cluster.privateIP = $live
    }
}
$gitNamespace = 'guard-source'
Invoke-KpcpGuardedMutation -Name 'restrict-experiment-pod-egress' -Action {
    & (Join-Path $PSScriptRoot 'Restrict-PodEgress.ps1') -Clusters $identities -Run $plan.run
    $node = "$($plan.management)-control-plane"
    $chain = 'KPCP_EXPERIMENT_EGRESS'
    $before = @(docker.exe @docker exec $node iptables -w -n -v -x -L $chain | Where-Object { $_ -match '\sREJECT\s' })
    if ($LASTEXITCODE) { throw 'Could not read the node egress counter.' }
    $management = @('--kubeconfig',$identities[$plan.management].kubeconfig,'--context',"kind-$($plan.management)")
    kubectl.exe @management -n $gitNamespace exec deployment/fixture -- /fixture-http check-denied-egress
    if ($LASTEXITCODE) { throw 'The reserved external route was not denied inside the probe Pod.' }
    $after = @(docker.exe @docker exec $node iptables -w -n -v -x -L $chain | Where-Object { $_ -match '\sREJECT\s' })
    if ($LASTEXITCODE) { throw 'Could not read the egress counter after the probe.' }
    if ($before.Count -ne 1 -or $after.Count -ne 1 -or
        [long]($after[0].Trim() -split '\s+')[0] -le [long]($before[0].Trim() -split '\s+')[0]) {
        throw 'The dedicated node did not account for the rejected Pod packet.'
    }
    Write-KpcpAtomicJson (Join-Path $plan.run 'pod-egress-probe.json') ([ordered]@{
        destination='192.0.2.1:443'; node=$node; before=$before[0].Trim(); after=$after[0].Trim()
    })
}
