#Requires -Version 7.2
param([Parameter(Mandatory)]$Clusters,[Parameter(Mandatory)][string]$Run)
$ErrorActionPreference = 'Stop'
$docker = @('--context','desktop-linux')
$apis = @($Clusters.Values | ForEach-Object { $_.privateIP })
$evidence = [ordered]@{}
function Invoke-NodeRule([string]$Node,[string[]]$Rule) {
    docker.exe @docker exec $Node iptables -w @Rule
    if ($LASTEXITCODE) { throw "Node egress rule failed on $Node." }
}
foreach ($name in $Clusters.Keys) {
    $cluster = $Clusters[$name]
    $localRoute = $null
    foreach ($node in $cluster.nodes.Keys) {
        $live = docker.exe @docker inspect --format '{{.Id}}' $node
        if ($LASTEXITCODE -or $live -cne $cluster.nodes[$node]) { throw 'Refusing to change a different node.' }
        $route = docker.exe @docker exec $node getent ahostsv4 host.docker.internal
        if ($LASTEXITCODE -or !$route) { throw 'LocalStack host bridge route is unresolved.' }
        $hostAddress = ($route | Select-Object -First 1).Split(' ',[StringSplitOptions]::RemoveEmptyEntries)[0]
        if ($hostAddress -notmatch '^(?:10\.|172\.(?:1[6-9]|2[0-9]|3[01])\.|192\.168\.)') { throw 'Host bridge route is not private.' }
        if ($localRoute -and $hostAddress -cne $localRoute) { throw 'Nodes disagree on the emulator bridge route.' }
        $localRoute = $hostAddress
        $chain = 'KPCP_EXPERIMENT_EGRESS'
        Invoke-NodeRule $node @('-N',$chain)
        Invoke-NodeRule $node @('-A',$chain,'-m','conntrack','--ctstate','ESTABLISHED,RELATED','-j','RETURN')
        Invoke-NodeRule $node @('-A',$chain,'-d','10.244.0.0/16','-j','RETURN')
        foreach ($ip in $apis) {
            Invoke-NodeRule $node @('-A',$chain,'-d',$ip,'-p','tcp','--dport','6443','-j','RETURN')
        }
        Invoke-NodeRule $node @('-A',$chain,'-d',$hostAddress,'-p','tcp','-m','multiport','--dports','4566,14566','-j','RETURN')
        Invoke-NodeRule $node @('-A',$chain,'-j','REJECT','--reject-with','icmp-admin-prohibited')
        Invoke-NodeRule $node @('-I','FORWARD','1','-s','10.244.0.0/16','-j',$chain)
        $lines = docker.exe @docker exec $node iptables -w -S $chain
        if ($LASTEXITCODE) { throw 'Cannot verify persisted rules on the dedicated node.' }
        $evidence[$node] = [ordered]@{ nodeID=$live; podCIDR='10.244.0.0/16'; localStackHost=$hostAddress; chain=@($lines) }
    }
    $kube = @('--kubeconfig',$cluster.kubeconfig,'--context',"kind-$name",'-n','kube-system')
    $dns = kubectl.exe @kube get configmap coredns -o json | ConvertFrom-Json -AsHashtable
    if ($LASTEXITCODE -or !$dns.data.Corefile.StartsWith('.:53 {')) { throw 'Dedicated CoreDNS configuration is unexpected.' }
    $newline = [string][char]10
    $hosts = @('.:53 {','    hosts {',"        $localRoute host.docker.internal",'        fallthrough','    }') -join $newline
    if ($dns.data.Corefile.StartsWith($hosts + $newline, [StringComparison]::Ordinal)) { continue }
    if ($dns.data.Corefile -match '(?m)^\s*\S+\s+host\.docker\.internal\s*$') {
        throw 'The existing dedicated DNS binding differs from the verified host address.'
    }
    $dns.data.Corefile = $hosts + $dns.data.Corefile.Substring('.:53 {'.Length)
    $dns | ConvertTo-Json -Depth 10 | kubectl.exe @kube replace -f -
    if ($LASTEXITCODE) { throw 'Could not bind the external emulator name to its private address.' }
    kubectl.exe @kube rollout restart deployment/coredns
    if ($LASTEXITCODE) { throw 'Could not refresh dedicated CoreDNS.' }
    kubectl.exe @kube rollout status deployment/coredns --timeout=60s
    if ($LASTEXITCODE) { throw 'Dedicated DNS did not converge.' }
}
Write-KpcpAtomicJson (Join-Path $Run 'pod-egress.json') $evidence
