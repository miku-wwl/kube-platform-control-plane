#Requires -Version 7.2
param([Parameter(Mandatory)]$Plan,[Parameter(Mandatory)]$Target)
$ErrorActionPreference = 'Stop'
$releaseSHA = '57da44022c61e8e6b08650c34308997fb06f48bc66f37afacf0fdcc61ee08bcb'
if ((Get-FileHash -LiteralPath $Plan.rawfileChart).Hash -ine $releaseSHA) {
    throw 'Rawfile localpv chart must match the reviewed v0.15.3 release digest.'
}
$docker = @('--context','desktop-linux')
$selection = @('--kubeconfig',$Target.kubeconfig,'--context',"kind-$($Plan.target)")
foreach ($node in $Target.nodes.Keys) {
    $id = docker.exe @docker inspect --format '{{.Id}}' $node
    if ($LASTEXITCODE -or $id -cne $Target.nodes[$node]) { throw 'The CSI install target node changed.' }
    docker.exe @docker exec $node test -c /dev/loop-control
    if ($LASTEXITCODE) { throw "The test node $node has no usable loop device control path." }
}
$namespace = 'guard-storage'
$values = Join-Path $Plan.repo 'config/halter/rawfile-kind-values.yaml'
$yaml = helm.exe template kpcp-rawfile $Plan.rawfileChart --include-crds --namespace $namespace -f $values | Out-String
if ($LASTEXITCODE -or !$yaml.Contains('kpcp-rawfile-retain')) { throw 'Pinned CSI chart rendering failed.' }
$refs = @([regex]::Matches($yaml,'(?m)^\s*image:\s*["'']?([^"''\s]+)["'']?\s*$') |
    ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique)
$pinned = Read-KpcpJson (Join-Path $Plan.repo 'config/halter/rawfile-images.json')
if (!$pinned -or ($refs -join '|') -cne (($pinned.Keys | Sort-Object) -join '|')) {
    throw 'Rendered CSI images differ from the reviewed linux/amd64 lock.'
}
$images = [ordered]@{}
foreach ($ref in $refs) {
    $imageRepo = $ref.Substring(0,$ref.LastIndexOf(':'))
    $exact = "$imageRepo@$($pinned[$ref])"
    & (Join-Path $PSScriptRoot 'Import-KindPinnedImage.ps1') -Cluster $Plan.target -Nodes $Target.nodes -Image $exact
    $yaml = $yaml.Replace($ref,$exact)
    $images[$ref]=$exact
}
$manifest = Join-Path $Plan.run 'rawfile.private.yaml'
$yaml | Set-Content -LiteralPath $manifest -Encoding utf8NoBOM
kubectl.exe @selection create namespace $namespace
if ($LASTEXITCODE) { throw 'Could not create the dedicated storage namespace.' }
kubectl.exe @selection -n $namespace apply -f $manifest
if ($LASTEXITCODE) { throw 'Could not apply the pinned CSI resources.' }
foreach ($workload in (kubectl.exe @selection -n $namespace get deployment,daemonset -o name)) {
    kubectl.exe @selection -n $namespace rollout status $workload --timeout=120s
    if ($LASTEXITCODE) { throw "The CSI workload $workload did not become ready." }
}
$driver = kubectl.exe @selection get csidriver rawfile.csi.openebs.io -o json
if ($LASTEXITCODE -or !$driver) { throw 'Rawfile CSI registration was not observed.' }
Write-KpcpAtomicJson (Join-Path $Plan.run 'rawfile-provenance.json') ([ordered]@{
    chartSHA256=$releaseSHA; chart='openebs/rawfile-localpv v0.15.3'; images=$images
    storageClass='kpcp-rawfile-retain'; clusterUID=$Target.uid; analytics=$false
})
