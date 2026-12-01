#Requires -Version 7.2
param(
    [Parameter(Mandatory)]$Plan,
    [Parameter(Mandatory)]$Identities,
    [Parameter(Mandatory)][ValidateSet('http://127.0.0.1:4566')][string]$HostEndpoint,
    [string]$AlternateRunner
)
$ErrorActionPreference = 'Stop'
$gitNamespace = 'guard-source'
$gitImage = 'alpine/git:2.45.2@sha256:16ad8e788e1d3b0c30f18da8dde5c0ace3b187445a62d8af893b003ca1e70592'
$hostConfig = Join-Path $plan.run 'host-kubeconfig.json'
$podConfig = Join-Path $plan.run 'controller-kubeconfig.json'
$previousKubeconfig = $env:KUBECONFIG
try {
    $env:KUBECONFIG = ($Identities.Values | ForEach-Object { $_.kubeconfig }) -join [IO.Path]::PathSeparator
    $payload = kubectl.exe config view --raw --flatten --merge -o json
    if ($LASTEXITCODE) { throw 'Could not merge the disjoint Kind API identities.' }
} finally {
    $env:KUBECONFIG = $previousKubeconfig
}
$view = $payload | Out-String | ConvertFrom-Json -AsHashtable
$view['current-context'] = "kind-$($plan.management)"
Write-KpcpAtomicJson $hostConfig $view
foreach ($entry in $view.clusters) {
    $name = $entry.name.Substring(5)
    $entry.cluster.server = "https://$($identities[$name].privateIP):6443"
}
Write-KpcpAtomicJson $podConfig $view
$images = Read-KpcpJson (Join-Path $plan.run 'images/images.json')
$settings = [ordered]@{ Context="kind-$($plan.management)"; SecondContext="kind-$($plan.target)"
    Kubeconfig=$hostConfig; ControllerKubeconfig=$podConfig; ControllerImage=$images.images.controller
    RunnerImage=$images.images.runner; HostEndpoint=$HostEndpoint
    PodEndpoint='http://host.docker.internal:4566'; SourceURL="http://fixture.$gitNamespace.svc.cluster.local:8080/fixture.git"
    SourceRevision=$plan.source; FinalSafetyPartialRevision=$plan.partial; FinalSafetySourceRevision=$plan.alternate
    FinalSafetyRunnerImage=$alternateRunner; FinalSafetyForeignJobImage=$gitImage
    FinalSafetyGitNamespace=$gitNamespace; FinalSafetyOwnerID=$plan.owner
}
if ($plan.lane -in 'Core','Recovery','Halter') {
    $settings.PodEndpoint='http://host.docker.internal:14566'
    $settings.TransportScopeFile=$plan.scope
    $settings.FinalSafetyFaultFile=$plan.fault
}
if ($plan.lane -eq 'Core') { $settings.TimeoutSeconds=4200 }
if ($plan.lane -eq 'Halter') {
    $release = Read-KpcpJson (Join-Path $plan.repo 'config/halter/release.json')
    $settings.HalterValkeyImage = $release.operandLinuxAMD64Image
    $settings.HalterStorageClass = 'kpcp-rawfile-retain'
    $settings.HalterDockerNodes = $identities[$plan.target].nodes
}
Write-KpcpAtomicJson $plan.config $settings
