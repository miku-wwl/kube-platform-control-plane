#Requires -Version 7.2
$ErrorActionPreference = 'Stop'
Assert-KpcpSafeBoundary
$plan = Read-KpcpJson (Join-Path (Get-Location).ProviderPath 'inputs.json')
$identities = Read-KpcpJson (Join-Path $plan.run 'clusters.json')
$target = $identities[$plan.target]
$release = Read-KpcpJson (Join-Path $plan.repo 'config/halter/release.json')
if ($plan.lane -cne 'Halter' -or !$target -or $plan.target -cne $env:KPCP_INFRA_SECOND_CLUSTER) {
    throw 'The Halter sidecar import requires the admitted target.'
}
Invoke-KpcpGuardedMutation -Name 'import-pinned-halter-exporter' -Action {
    & (Join-Path $PSScriptRoot 'Import-KindPinnedImage.ps1') -Cluster $plan.target -Nodes $target.nodes `
        -Image $release.exporterLinuxAMD64Image -TemplateTag $release.exporterTemplateImage
    Write-KpcpAtomicJson (Join-Path $plan.run 'halter-exporter-provenance.json') @{
        targetUID=$target.uid; sourceRevision=$release.revision; nodeCount=$target.nodes.Count
        templateTag=$release.exporterTemplateImage; image=$release.exporterLinuxAMD64Image; criLookupVerified=$true
    }
}
