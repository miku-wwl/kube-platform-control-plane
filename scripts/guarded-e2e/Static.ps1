#Requires -Version 7.2
$ErrorActionPreference='Stop'
Assert-KpcpSafeBoundary
$plan=Read-KpcpJson (Join-Path (Get-Location).ProviderPath 'inputs.json')
$env:KPCP_E2E_CONFIG=''
$env:KPCP_TEST_LOCALSTACK_ENDPOINT=''
$env:KPCP_DEEPSEEK_LIVE=''
$env:GOTOOLCHAIN='local'
$env:GOPROXY='off'
$parallelism = '2'
$env:GOMAXPROCS='2'
$buildPackages = @('./api/...','./cmd/...','./internal/...','./test/tools/...')
$packages = $buildPackages + './e2e'
$checks=[ordered]@{
    'go-test'=(@('go.exe','test','-p',$parallelism,'-count=1') + $packages)
    'go-race'=(@('go.exe','test','-race','-p',$parallelism,'-count=1') + $packages)
    'go-vet'=(@('go.exe','vet','-p',$parallelism) + $packages)
    'go-build'=(@('go.exe','build','-p',$parallelism) + $buildPackages)
    'console-tests'=@('npm.cmd','--prefix','web','test')
    'console-typecheck'=@('npm.cmd','--prefix','web','run','typecheck')
    'console-build'=@('npm.cmd','--prefix','web','run','build')
    'terraform-bootstrap-format'=@('terraform.exe','fmt','-check','-recursive','config/terraform')
    'terraform-fixture-format'=@('terraform.exe','fmt','-check','-recursive','test/fixtures/terraform')
    'markdown-links'=@('python','scripts/check_markdown_links.py')
    'git-whitespace'=@('git.exe','-c','core.safecrlf=false','diff','--check')
}
$results=[ordered]@{}
Push-Location $plan.repo
try {
    foreach ($name in $checks.Keys) {
        Assert-KpcpSafeBoundary
        $command=$checks[$name]
        $arguments=@($command | Select-Object -Skip 1)
        $output=Join-Path $plan.run "$name.static.log"
        $executable=$command[0]
        [IO.File]::WriteAllBytes($output,[byte[]]::new(0))
        & $executable @arguments 2>&1 | Tee-Object -FilePath $output
        $code=$LASTEXITCODE
        $results[$name]=[ordered]@{exitCode=$code;logSHA256=(Get-FileHash -LiteralPath $output).Hash}
        Write-KpcpAtomicJson (Join-Path $plan.run 'static-checks.json') $results
        if ($code) { throw "$name failed with exit $code." }
    }
} finally { Pop-Location }
