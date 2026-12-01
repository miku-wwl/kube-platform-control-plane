#Requires -Version 7.2
param(
    [Parameter(Mandatory)][string]$Cluster,
    [Parameter(Mandatory)]$Nodes,
    [Parameter(Mandatory)][ValidatePattern('^[^\s@]+@sha256:[a-f0-9]{64}$')][string]$Image,
    [ValidatePattern('^[^\s@]+:[A-Za-z0-9_.-]+$')][string]$TemplateTag
)
$ErrorActionPreference = 'Stop'
$docker = @('--context','desktop-linux')
if ($TemplateTag -and $TemplateTag.Substring(0,$TemplateTag.LastIndexOf(':')) -cne ($Image -split '@')[0]) {
    throw 'The upstream template tag must name the same reviewed image repository.'
}
foreach ($node in $Nodes.Keys) {
    $identity = docker.exe @docker inspect --format '{{.Id}}|{{index .Config.Labels "io.x-k8s.kind.cluster"}}' $node
    if ($LASTEXITCODE -or $identity -cne "$($Nodes[$node])|$Cluster") {
        throw 'The pinned image import target changed.'
    }
}
docker.exe @docker pull --platform linux/amd64 $Image
if ($LASTEXITCODE) { throw "Could not fetch $Image by digest." }
$platform = docker.exe @docker image inspect $Image --format '{{.Os}}/{{.Architecture}}'
if ($LASTEXITCODE -or $platform -cne 'linux/amd64') { throw "Unexpected platform for $Image." }
$tag = 'docker.io/library/kpcp-pinned-cache:' + ($Image -split '@sha256:')[1]
docker.exe @docker image tag $Image $tag
if ($LASTEXITCODE) { throw "Could not create an import tag for $Image." }
kind.exe load docker-image --name $Cluster $tag
if ($LASTEXITCODE) { throw "Could not import $Image into the owned cluster." }
foreach ($node in $Nodes.Keys) {
    docker.exe @docker exec $node ctr -n k8s.io images tag --force $tag $Image | Out-Null
    if ($LASTEXITCODE) { throw "Could not register $Image on $node." }
    $exact = docker.exe @docker exec $node crictl inspecti $Image | ConvertFrom-Json
    if ($LASTEXITCODE -or !$exact.status.id) { throw "Kubelet cannot resolve $Image on $node." }
    if ($TemplateTag) {
        docker.exe @docker exec $node ctr -n k8s.io images tag --force $Image $TemplateTag | Out-Null
        if ($LASTEXITCODE) { throw "Could not register the upstream template tag on $node." }
        $selected = docker.exe @docker exec $node crictl inspecti $TemplateTag | ConvertFrom-Json
        if ($LASTEXITCODE -or $selected.status.id -cne $exact.status.id) {
            throw "The upstream template tag does not resolve to the verified image on $node."
        }
    }
}
