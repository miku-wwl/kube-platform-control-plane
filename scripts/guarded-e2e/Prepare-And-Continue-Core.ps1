#Requires -Version 7.2
$ErrorActionPreference='Stop'
Assert-KpcpSafeBoundary
& (Join-Path $PSScriptRoot 'Prepare-RunnerMirror.ps1')
Assert-KpcpSafeBoundary
& (Join-Path $PSScriptRoot 'Continue-Core.ps1')
