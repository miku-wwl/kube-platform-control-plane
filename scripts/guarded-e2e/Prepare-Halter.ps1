#Requires -Version 7.2
$ErrorActionPreference = 'Stop'
Assert-KpcpSafeBoundary
$plan = Read-KpcpJson (Join-Path (Get-Location).ProviderPath 'inputs.json')
$identities = Read-KpcpJson (Join-Path $plan.run 'clusters.json')
if ($plan.lane -cne 'Halter' -or $plan.management -cne $env:KPCP_INFRA_CLUSTER -or
    $plan.target -cne $env:KPCP_INFRA_SECOND_CLUSTER) { throw 'Halter does not match the Guard lease.' }
$built = Read-KpcpJson (Join-Path $plan.run 'images/images.json')
if (!$plan.coreProof.workingSourceSHA256 -or $built.workingSourceSHA256 -cne $plan.coreProof.workingSourceSHA256 -or
    $built.images.controller -cne $plan.coreProof.images.controller -or $built.images.runner -cne $plan.coreProof.images.runner) {
    throw 'The Halter test images must match the completed Core source and OCI identities.'
}
$target = $identities[$plan.target]
$selected = Read-KpcpJson $plan.config
$release = Read-KpcpJson (Join-Path $plan.repo 'config/halter/release.json')
$egress = Read-KpcpJson (Join-Path $plan.run 'pod-egress.json')
if (!$target -or !$egress -or $selected.HalterValkeyImage -cne $release.operandLinuxAMD64Image) {
    throw 'Halter requires the guarded target, Pod egress receipt and the pinned Valkey operand.'
}
Invoke-KpcpGuardedMutation -Name 'import-pinned-valkey' -Action {
    & (Join-Path $PSScriptRoot 'Import-KindPinnedImage.ps1') -Cluster $plan.target -Nodes $target.nodes -Image $selected.HalterValkeyImage
}
& (Join-Path $PSScriptRoot 'Install-HalterExporter.ps1')
& (Join-Path $PSScriptRoot 'Prepare-KindRawfileDevices.ps1')
Invoke-KpcpGuardedMutation -Name 'install-pinned-rawfile-csi' -Action {
    & (Join-Path $PSScriptRoot 'Install-Rawfile.ps1') -Plan $plan -Target $identities[$plan.target]
}
Invoke-KpcpGuardedMutation -Name 'install-pinned-halter' -Action {
    $installer = @{Cluster=$plan.target; Kubeconfig=$identities[$plan.target].kubeconfig
        WorkDirectory=(Join-Path $plan.run 'halter'); SourceRepository=$plan.halterSource }
    & (Join-Path $plan.repo 'scripts/install-halter-kind.ps1') @installer
}
