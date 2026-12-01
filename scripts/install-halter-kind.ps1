[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Cluster,
    [Parameter(Mandatory)][string]$Kubeconfig,
    [Parameter(Mandatory)][string]$WorkDirectory,
    [switch]$InstallRetainedLocalStorage,
    [string]$SourceRepository
)

$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$config = Join-Path $repo 'config/halter'
$release = Get-Content -Raw -LiteralPath (Join-Path $config 'release.json') | ConvertFrom-Json
$work = (New-Item -ItemType Directory -Force -Path $WorkDirectory).FullName
$kubeconfigFile = (Resolve-Path -LiteralPath $Kubeconfig).Path
$clusterArgs = @('--kubeconfig', $kubeconfigFile, '--context', "kind-$Cluster")
$nodes = @(kind get nodes --name $Cluster)
if ($LASTEXITCODE -ne 0 -or $nodes.Count -eq 0) { throw "Kind cluster '$Cluster' must already exist." }
function Check([string]$step) {
    if ($LASTEXITCODE -ne 0) { throw "$step failed with exit $LASTEXITCODE." }
}
$build = Join-Path $work ("halter-" + [Guid]::NewGuid().ToString('N'))
$source = Join-Path $build 'source'
New-Item -ItemType Directory -Path $source | Out-Null
$expectedFile = Join-Path $build 'cluster-identity.private.yaml'
try {
    kind get kubeconfig --name $Cluster | Set-Content -LiteralPath $expectedFile -Encoding utf8NoBOM
    Check 'Kind kubeconfig'
    $expected = kubectl config view --kubeconfig $expectedFile -o 'jsonpath={.clusters[0].cluster.server}'
    Check 'Kind API server'
    $selected = kubectl @clusterArgs config view --minify -o 'jsonpath={.clusters[0].cluster.server}'
    Check 'selected kubeconfig'
    if ($expected -ne $selected) { throw 'The selected Kubernetes context does not address the named Kind API.' }
} finally {
    if (Test-Path -LiteralPath $expectedFile) { Remove-Item -LiteralPath $expectedFile }
}
$git = if ($SourceRepository) { (Resolve-Path -LiteralPath $SourceRepository).ProviderPath } else {
    if ($env:KPCP_INFRA_RUN_ID) { throw 'Guarded Halter installation requires the reviewed local Git source.' }
    $checkout = Join-Path $build 'upstream.git'
    git clone --bare --filter=blob:none $release.source $checkout
    Check 'upstream Git checkout'
    $checkout
}
$resolved = git -C $git rev-parse "$($release.tag)^{commit}"
Check 'upstream release resolution'
if ($resolved -ne $release.revision) { throw 'Halter tag does not match the reviewed commit.' }
$archive = Join-Path $build 'source.tar'
git -c core.autocrlf=false -C $git archive --format=tar "--output=$archive" $release.revision
Check 'pinned source archive'
tar -xf $archive -C $source
Check 'source extraction'
$patch = Join-Path $config $release.patch
git -C $source apply $patch
Check 'generation-aware readiness compatibility patch'
$patchHash = (Get-FileHash -LiteralPath $patch).Hash.ToLowerInvariant()
Push-Location $source
try {
    $previousGoOS = $env:GOOS
    $previousGoArch = $env:GOARCH
    $previousCGO = $env:CGO_ENABLED
    try {
        $env:GOOS = 'linux'
        $env:GOARCH = 'amd64'
        $env:CGO_ENABLED = '0'
        go build -trimpath -ldflags '-s -w' -o manager ./cmd
        Check 'Halter binary'
    } finally {
        $env:GOOS = $previousGoOS
        $env:GOARCH = $previousGoArch
        $env:CGO_ENABLED = $previousCGO
    }
    $image = 'docker.io/library/kpcp-halter'
    $tag = "${image}:$($release.revision.Substring(0, 8))-$($patchHash.Substring(0, 8))"
    $metadata = Join-Path $build 'image-build.json'
    docker buildx build --platform linux/amd64 --load --provenance=false --metadata-file $metadata `
        --label "org.opencontainers.image.revision=$($release.revision)" `
        --label "io.kpcp.halter.patch.sha256=$patchHash" -t $tag .
    Check 'Halter image'
    $digest = (Get-Content -Raw -LiteralPath $metadata | ConvertFrom-Json).'containerimage.digest'
    if ($digest -notmatch '^sha256:[0-9a-f]{64}$') { throw 'Patched operator manifest digest is missing.' }
    kind load docker-image --name $Cluster $tag
    Check 'Halter Kind image load'
    foreach ($node in $nodes) {
        docker exec $node ctr -n k8s.io images tag --force $tag "$image@$digest" | Out-Null
        Check "Halter digest on $node"
    }
    New-Item -ItemType Directory -Path 'config/kpcp-kind' | Out-Null
    @"
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
- ../default
images:
- name: valkey-cluster-operator
  newName: $image
  digest: $digest
"@ | Set-Content -LiteralPath 'config/kpcp-kind/kustomization.yaml' -Encoding utf8NoBOM
    if ($InstallRetainedLocalStorage) {
        kubectl @clusterArgs apply -f (Join-Path $config 'storage-kind.yaml')
        Check 'Retain StorageClass'
    }
    kubectl @clusterArgs apply -k 'config/kpcp-kind'
    Check 'Halter CRD, RBAC and deployment'
    kubectl @clusterArgs -n valkey-cluster-operator-system rollout status deployment/valkey-cluster-operator-controller-manager --timeout=120s
    Check 'Halter deployment readiness'
    $receipt = [ordered]@{
        cluster = $Cluster; source = $release.source; revision = $release.revision; patchSHA256 = $patchHash
        operatorImage = "$image@$digest"; operandImage = $release.operandImage; go = (go version)
    }
    $receipt | ConvertTo-Json -Depth 3 | Set-Content -LiteralPath (Join-Path $build 'provenance.json') -Encoding utf8NoBOM
    $receipt | ConvertTo-Json -Depth 3
} finally {
    Pop-Location
}
