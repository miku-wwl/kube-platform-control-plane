#Requires -Version 7.2
$ErrorActionPreference='Stop'
Assert-KpcpSafeBoundary
& (Join-Path $PSScriptRoot 'Prepare-HalterCandidate.ps1')
& (Join-Path $PSScriptRoot 'Prepare-RunnerMirror.ps1')
& (Join-Path $PSScriptRoot 'Continue-HalterCandidate.ps1')
