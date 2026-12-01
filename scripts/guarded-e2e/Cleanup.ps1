#Requires -Version 7.2
$ErrorActionPreference = 'Stop'
Assert-KpcpSafeBoundary
$plan = Read-KpcpJson (Join-Path (Get-Location).ProviderPath 'inputs.json')
$clusters = Read-KpcpJson (Join-Path $plan.run 'clusters.json')
if ($plan.lane -eq 'Halter') {
    $targetKube = @('--kubeconfig',$clusters[$plan.target].kubeconfig,'--context',"kind-$($plan.target)")
    $receipts = @(Get-ChildItem -LiteralPath (Join-Path $plan.run 'receipts') -File -Filter '*-halter-disposed-test-storage-*.json')
    if ($receipts.Count -ne 2) { throw 'Keep the stateful target until both test volume dispositions are verified.' }
    $volumes = kubectl.exe @targetKube get pv -o name
    if ($LASTEXITCODE -or $volumes) { throw 'A volume still exists on the dedicated stateful target.' }
}
$rows = @()
foreach ($name in @($plan.target,$plan.management | Where-Object { $_ })) {
    $owned = $clusters[$name]
    $uid = kubectl.exe --kubeconfig $owned.kubeconfig --context "kind-$name" get namespace kube-system -o 'jsonpath={.metadata.uid}'
    if ($LASTEXITCODE -or $uid -cne $owned.uid) { throw 'Cannot confirm owned cluster UID.' }
    $nodes = @(kind.exe get nodes --name $name)
    if ($LASTEXITCODE -or $nodes.Count -ne $owned.nodes.Count) { throw 'Cannot confirm owned node membership.' }
    foreach ($node in $nodes) {
        $actual = docker.exe --context desktop-linux inspect --format '{{.Id}}' $node
        if ($LASTEXITCODE -or !$owned.nodes[$node] -or $actual -cne $owned.nodes[$node]) { throw 'Cannot confirm owned Docker node identity.' }
    }
    $kube = @('--kubeconfig',$owned.kubeconfig,'--context',"kind-$name")
    $pending = kubectl.exe @kube get namespace -l platform.example.io/e2e -o json
    if ($LASTEXITCODE) { throw 'The experiment namespaces could not be verified.' }
    foreach ($ns in ($pending | ConvertFrom-Json).items) {
        if (!$ns.metadata.deletionTimestamp) { throw 'The suite did not settle every owned test namespace.' }
        kubectl.exe @kube wait --for=delete "namespace/$($ns.metadata.name)" --timeout=60s
        if ($LASTEXITCODE) { throw 'A test namespace remains in finalization.' }
    }
    Invoke-KpcpGuardedMutation -Name "delete-$name" -Action {
        kind.exe delete cluster --name $name
        if ($LASTEXITCODE) { throw 'The owned Kind cluster did not delete normally.' }
    }
    $remaining = docker.exe --context desktop-linux ps -a --filter "label=io.x-k8s.kind.cluster=$name" --format '{{.ID}}'
    if ($LASTEXITCODE -or $remaining) { throw 'The owned Kind nodes still exist.' }
    $rows += [ordered]@{cluster=$name;uid=$uid;dockerNodes=$nodes;allNodesAbsent=$true}
}
Write-KpcpAtomicJson (Join-Path $plan.run 'cleanup.json') @{clusters=$rows;owner=$plan.owner}
