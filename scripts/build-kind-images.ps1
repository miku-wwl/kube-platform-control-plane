[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Cluster,
    [Parameter(Mandatory)][string]$WorkDirectory
)

$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$work = (New-Item -ItemType Directory -Force -Path $WorkDirectory).FullName
$nodes = @(kind get nodes --name $Cluster)
if ($LASTEXITCODE -ne 0 -or $nodes.Count -eq 0) { throw "Kind cluster '$Cluster' must already exist." }
$baseRevision = git -C $repo rev-parse HEAD
if ($LASTEXITCODE -ne 0) { throw 'Cannot read the baseline Git revision.' }

$sourceFiles = @(git -C $repo ls-files --cached --others --exclude-standard -- api cmd internal go.mod go.sum Dockerfile runner.Dockerfile config/terraform/runner.tfrc test/fixtures/terraform/aws-compatible-basic)
if ($LASTEXITCODE -ne 0) { throw 'Cannot list the build inputs.' }
$source = foreach ($file in ($sourceFiles | Sort-Object -Unique)) {
    $fullPath = Join-Path $repo $file
    if (Test-Path -LiteralPath $fullPath -PathType Leaf) {
        [ordered]@{ path = $file; sha256 = (Get-FileHash -LiteralPath $fullPath).Hash.ToLowerInvariant() }
    }
}
$sourceFile = Join-Path $work 'source-files.json'
ConvertTo-Json -Depth 5 -InputObject @($source) | Set-Content -LiteralPath $sourceFile -Encoding utf8NoBOM
$sourceDigest = (Get-FileHash -LiteralPath $sourceFile).Hash.ToLowerInvariant()
$images = [ordered]@{}
foreach ($definition in @(
    @{ name = 'controller'; dockerfile = 'Dockerfile' },
    @{ name = 'runner'; dockerfile = 'runner.Dockerfile' }
)) {
    $name = "docker.io/library/kpcp-$($definition.name)"
    $tag = "${name}:$($sourceDigest.Substring(0, 16))"
    $metadata = Join-Path $work "$($definition.name)-build.json"
    docker buildx build --platform linux/amd64 --load --provenance=false --metadata-file $metadata `
        --label "org.opencontainers.image.revision=$baseRevision" `
        --label "io.kpcp.source.sha256=$sourceDigest" `
        -f (Join-Path $repo $definition.dockerfile) -t $tag $repo
    if ($LASTEXITCODE -ne 0) { throw "Could not build $name." }
    $manifest = (Get-Content -Raw -LiteralPath $metadata | ConvertFrom-Json).'containerimage.digest'
    if ($manifest -notmatch '^sha256:[0-9a-f]{64}$') { throw "Could not determine the manifest digest for $name." }
    $reference = "$name@$manifest"
    kind load docker-image --name $Cluster $tag
    if ($LASTEXITCODE -ne 0) { throw "Could not load $name into the named Kind cluster." }
    foreach ($node in $nodes) {
        docker exec $node ctr -n k8s.io images tag --force $tag $reference | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "Could not register $reference on $node." }
    }
    $images[$definition.name] = $reference
}
foreach ($entry in $source) {
    if ((Get-FileHash -LiteralPath (Join-Path $repo $entry.path)).Hash -ne $entry.sha256) {
        throw 'A recorded source file changed during the build. Rebuild before using the images.'
    }
}
$receipt = [ordered]@{ baselineRevision = $baseRevision; workingSourceSHA256 = $sourceDigest; cluster = $Cluster; images = $images }
$receipt | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath (Join-Path $work 'images.json') -Encoding utf8NoBOM
$receipt | ConvertTo-Json -Depth 4
