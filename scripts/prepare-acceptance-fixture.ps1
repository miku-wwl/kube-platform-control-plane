#Requires -Version 7.2
[CmdletBinding()]
param([Parameter(Mandatory)][string]$Destination)

$ErrorActionPreference = 'Stop'
$root = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).ProviderPath
$fixture = Join-Path $root 'test/fixtures/terraform'
$target = [IO.Path]::GetFullPath($Destination)
if (Test-Path -LiteralPath $target) { throw 'Select a new directory for the test-only Git fixture.' }
$null = New-Item -ItemType Directory -Path $target

function Invoke-FixtureGit {
    git.exe -C $target -c core.autocrlf=false -c commit.gpgSign=false `
        -c 'user.name=KPCP Test Fixture' -c 'user.email=kpcp-fixture@example.invalid' @args
    if ($LASTEXITCODE) { throw "Fixture Git command failed: $($args[0])." }
}

$files = @('.terraform.lock.hcl', 'kpcp-module.json', 'main.tf', 'variables.tf')
foreach ($file in $files) {
    Copy-Item -LiteralPath (Join-Path $fixture "aws-compatible-basic/$file") -Destination $target
}
Invoke-FixtureGit init --initial-branch=main --template= | Out-Host
Invoke-FixtureGit add -- @files
Invoke-FixtureGit commit -m 'Declare the fixed test S3 bucket' | Out-Host
$source = Invoke-FixtureGit rev-parse HEAD

Invoke-FixtureGit switch -c partial | Out-Host
Copy-Item -LiteralPath (Join-Path $fixture 'aws-compatible-partial/extra.tf') -Destination $target
Invoke-FixtureGit add -- extra.tf
Invoke-FixtureGit commit -m 'Add a second bucket for partial mutation tests' | Out-Host
$partial = Invoke-FixtureGit rev-parse HEAD

Invoke-FixtureGit switch -c alternate $source | Out-Host
Invoke-FixtureGit commit --allow-empty -m 'Use identical module bytes under a distinct revision' | Out-Host
$alternate = Invoke-FixtureGit rev-parse HEAD
Invoke-FixtureGit switch main | Out-Host

[pscustomobject]@{
    FixtureRepository = $target
    SourceRevision = $source
    PartialRevision = $partial
    AlternateRevision = $alternate
} | ConvertTo-Json
