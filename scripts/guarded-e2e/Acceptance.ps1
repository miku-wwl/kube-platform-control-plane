#Requires -Version 7.2
$ErrorActionPreference = 'Stop'
Assert-KpcpSafeBoundary
$plan = Read-KpcpJson (Join-Path (Get-Location).ProviderPath 'inputs.json')
$images = Read-KpcpJson (Join-Path $plan.run 'images/images.json')
if ($plan.config -cne $env:KPCP_E2E_CONFIG -or !$images.workingSourceSHA256) { throw 'The accepted source or run identity is missing.' }
$env:KPCP_E2E_EVIDENCE_DIR = Join-Path $plan.run 'receipts'
$env:KPCP_TEST_STORAGE_DIR = Join-Path $plan.run 'storage'
$env:KPCP_TEST_PROVIDER_MIRROR = $plan.mirror
$env:KPCP_SOURCE_SHA = $images.workingSourceSHA256
$env:KPCP_TEST_LOCALSTACK_ENDPOINT = 'http://127.0.0.1:4566'
$env:GOPROXY='off'; $env:GOSUMDB='off'; $env:GOTOOLCHAIN='local'
$env:KPCP_RECOVERY_ONLY=''
$env:KPCP_HALTER_ONLY=''
$env:KPCP_RUNTIME_FIELD_CHECK=''
$env:KPCP_FINAL_SAFETY=''
$filter = '^TestLifecycle$'
$timeout = '72m'
switch ($plan.lane) {
    'Core' {
        Invoke-KpcpGuardedMutation -Name 'localstack-native-lock-and-artifact-lifecycle' -Action {
            go.exe -C $plan.repo test ./internal/artifacts -run '^TestLocalStackIntegration$' -v -count=1 -timeout 8m |
                Tee-Object -FilePath (Join-Path $plan.run 'native-lock.log')
            if ($LASTEXITCODE) { throw 'The guarded LocalStack native lock regression failed.' }
        }
        if (!$plan.target -or $plan.target -ceq $plan.management) { throw 'Core requires an independent target.' }
        $env:KPCP_FINAL_SAFETY='1'
    }
    'Recovery' {
        $env:KPCP_RECOVERY_ONLY='1'
        $filter='^TestLifecycle$/^FinalSafety$'
        $timeout='38m'
    }
    'Halter' {
        $env:KPCP_HALTER_ONLY='1'
        $filter='^TestLifecycle$/^HalterComposition$'
        $timeout='38m'
    }
    default { throw 'Unknown guarded E2E lane.' }
}
$testBinary = Join-Path $plan.run 'acceptance.test.exe'
Invoke-KpcpGuardedMutation -Name "go-$($plan.lane)-acceptance" -Action {
    go.exe -C $plan.repo test -c -o $testBinary ./e2e
    if ($LASTEXITCODE) { throw 'The live acceptance driver did not compile.' }
    $driver = [ordered]@{
        sha256=(Get-FileHash -LiteralPath $testBinary).Hash.ToLowerInvariant()
        filter=$filter; go=(go.exe version); imagesSourceSHA256=$images.workingSourceSHA256
    }
    Write-KpcpAtomicJson (Join-Path $plan.run 'acceptance-driver.json') $driver
    Push-Location (Join-Path $plan.repo 'e2e')
    try {
        $testArguments = @("-test.run=$filter",'-test.v','-test.count=1',"-test.timeout=$timeout")
        & $testBinary @testArguments |
            Tee-Object -FilePath (Join-Path $plan.run 'acceptance.log')
        $testExit = $LASTEXITCODE
        if (Test-KpcpStopRequest) {
            $clusters = Read-KpcpJson (Join-Path $plan.run 'clusters.json')
            $settled = @()
            foreach ($name in @($plan.management,$plan.target | Where-Object { $_ })) {
                $kube = @('--kubeconfig',$clusters[$name].kubeconfig,'--context',"kind-$name",'--request-timeout=12s')
                $objects = kubectl.exe @kube get jobs,pods,deployments -A -o json
                if ($LASTEXITCODE) { throw "Cannot prove the stopped workloads for $name." }
                $unfinished = @(($objects | Out-String | ConvertFrom-Json -AsHashtable).items | Where-Object {
                    ($_.kind -eq 'Job' -and ($_.status.active -gt 0 -or (!$_.spec.suspend -and !($_.status.conditions | Where-Object {
                        $_.type -in 'Complete','Failed' -and $_.status -eq 'True' })))) -or
                    ($_.kind -eq 'Pod' -and $_.status.phase -in 'Running','Pending','Unknown' -and
                        (($_.metadata.name,@($_.spec.containers.image) -join ' ') -match '(?i)terraform|kpcp.*runner|tf-runner')) -or
                    ($_.kind -eq 'Deployment' -and $_.metadata.labels.'app.kubernetes.io/name' -like 'kpcp-*-controller' -and $_.spec.replicas -gt 0)
                })
                if ($unfinished.Count) { throw "Unfinished workloads in $name keep the Guard lease active." }
                $settled += $name
            }
            Write-KpcpAtomicJson (Join-Path $plan.run 'cooperative-stop.json') @{settled=$settled;testExit=$testExit}
            return
        }
        if ($testExit) { throw "The guarded $($plan.lane) E2E failed. Keep the lease and fixture identities for reconciliation." }
    } finally {
        Pop-Location
    }
}
if ($plan.lane -eq 'Core') {
    Invoke-KpcpGuardedMutation -Name 'verify-target-startup-on-controller-image' -Action {
        $startupArguments = @('-test.run=^TestTargetStartupRejectsInvalidBinding$','-test.v','-test.count=1','-test.timeout=3m')
        & $testBinary @startupArguments | Tee-Object -FilePath (Join-Path $plan.run 'target-startup.log')
        if ($LASTEXITCODE) { throw 'The exact Controller image did not pass target startup rejection.' }
    }
    Invoke-KpcpGuardedMutation -Name 'verify-runtime-field-ownership' -Action {
        $env:KPCP_RUNTIME_FIELD_CHECK='1'
        $ownershipArguments = @('-test.run=^TestRuntimeFieldOwnership$','-test.v','-test.count=1','-test.timeout=2m')
        & $testBinary @ownershipArguments | Tee-Object -FilePath (Join-Path $plan.run 'runtime-ownership.log')
        if ($LASTEXITCODE) { throw 'The isolated target API did not preserve runtime field ownership.' }
    }
}
