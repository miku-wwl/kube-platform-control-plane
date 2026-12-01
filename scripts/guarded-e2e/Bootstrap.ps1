#Requires -Version 7.2
$ErrorActionPreference = 'Stop'
$plan = Read-KpcpJson (Join-Path (Get-Location).ProviderPath 'inputs.json')
if ($plan.management -cne $env:KPCP_INFRA_CLUSTER -or $plan.target -cne $env:KPCP_INFRA_SECOND_CLUSTER -or
    $plan.config -cne $env:KPCP_E2E_CONFIG) { throw 'Bootstrap identity differs from the guard lease.' }
function Check-Native([string]$Operation) {
    if ($LASTEXITCODE) { throw "$Operation failed with exit $LASTEXITCODE." }
}
$docker = @('--context','desktop-linux')
$kindImage = 'kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed'
$gitImage = 'alpine/git:2.45.2@sha256:16ad8e788e1d3b0c30f18da8dde5c0ace3b187445a62d8af893b003ca1e70592'
$gitPlatformImage = 'alpine/git@sha256:22ab341ead80d18c1be6836c16f4263eeb1bd7e87414f4263884c6726761be29'
$gitTag = "docker.io/library/kpcp-guard-git:$($plan.owner)"
$probeImage = "docker.io/library/kpcp-guard-probe:$($plan.owner)"
$fixtureImage = "docker.io/library/kpcp-guard-source:$($plan.owner)"
$probeDirectory = Join-Path $plan.run 'probe'
$fixtureDirectory = Join-Path $plan.run 'fixture'
$gitNamespace = 'guard-source'

Invoke-KpcpGuardedMutation -Name 'prepare-offline-probe' -Action {
    $null = New-Item -ItemType Directory -Path $probeDirectory
    foreach ($file in 'Dockerfile','main.go','go.mod','go.sum','probe-pod.yaml') {
        Copy-Item -LiteralPath (Join-Path $plan.infra "pod-probe/$file") -Destination $probeDirectory
    }
    $env:GOPROXY='off'; $env:GOSUMDB='off'; $env:GOTOOLCHAIN='local'
    if (Test-Path -LiteralPath 'D:\DevCache\go-mod') { $env:GOMODCACHE='D:\DevCache\go-mod' }
    if (Test-Path -LiteralPath 'D:\DevCache\go-build') { $env:GOCACHE='D:\DevCache\go-build' }
    $env:GOOS='linux'; $env:GOARCH='amd64'; $env:CGO_ENABLED='0'
    go.exe -C $probeDirectory build -mod=readonly -trimpath -ldflags '-s -w' -o probe .
    Check-Native 'Offline route probe build'
    docker.exe @docker build --network none --pull=false --load --tag $probeImage $probeDirectory
    Check-Native 'Probe image build'
}
Invoke-KpcpGuardedMutation -Name 'prepare-fixed-git-source' -Action {
    $null = New-Item -ItemType Directory -Path $fixtureDirectory
    $gitRoot = Join-Path $fixtureDirectory 'fixture.git'
    git.exe -c protocol.file.allow=always clone --bare --no-local $plan.fixture $gitRoot
    Check-Native 'Copy of the existing test-only Git refs'
    foreach ($rev in @($plan.source,$plan.partial,$plan.alternate) | Where-Object { $_ }) {
        git.exe -C $gitRoot cat-file -e "$rev^{commit}"
        Check-Native "Pinned fixture $rev"
    }
    git.exe -C $gitRoot remote remove origin
    Check-Native 'Remove the source path from the test image context'
    git.exe -C $gitRoot update-server-info
    Check-Native 'Index immutable refs for the fixture server'
    go.exe -C $plan.repo build -mod=readonly -trimpath -ldflags '-s -w' -o (Join-Path $fixtureDirectory 'fixture-http') ./test/tools/fixture-http
    Check-Native 'Build the minimal read-only Git fixture server'
    @(
        'FROM scratch'
        'COPY fixture-http /fixture-http'
        'COPY fixture.git /srv/fixture.git'
        'ENTRYPOINT ["/fixture-http"]'
    ) | Set-Content -LiteralPath (Join-Path $fixtureDirectory 'Dockerfile') -Encoding utf8NoBOM
    docker.exe @docker pull --platform linux/amd64 $gitPlatformImage
    Check-Native 'Pinned Git init image'
    docker.exe @docker image tag $gitPlatformImage $gitTag
    Check-Native 'Private cache alias for the fixed Git init image'
    docker.exe @docker build --network none --pull=false --load --tag $fixtureImage $fixtureDirectory
    Check-Native 'Fixed Git fixture image'
}

$identities = [ordered]@{}
foreach ($name in $plan.management,$plan.target) {
    $one = Join-Path $plan.run "$name.yaml"
    $kindConfig = Join-Path $plan.run "$name.kind.yaml"
    $nodes = @('  - role: control-plane')
    if ($name -ceq $plan.target -and $plan.lane -eq 'Halter') {
        $nodes += @('  - role: worker','  - role: worker','  - role: worker')
    }
    @('kind: Cluster','apiVersion: kind.x-k8s.io/v1alpha4','networking:','  apiServerAddress: "127.0.0.1"',
        '  ipFamily: ipv4','  podSubnet: "10.244.0.0/16"','nodes:') + $nodes |
        Set-Content -LiteralPath $kindConfig -Encoding utf8NoBOM
    Invoke-KpcpGuardedMutation -Name "create-$name" -Action {
        kind.exe create cluster --name $name --config $kindConfig --image $kindImage --kubeconfig $one --wait 120s
        Check-Native "Create dedicated Kind cluster $name"
    }
    $k = @('--kubeconfig',$one,'--context',"kind-$name",'--request-timeout=12s')
    $uid = kubectl.exe @k get namespace kube-system -o 'jsonpath={.metadata.uid}'
    Check-Native 'Read kube-system UID'
    $nodeIds = [ordered]@{}
    $members = @(kind.exe get nodes --name $name)
    Check-Native 'Read owned Kind nodes'
    if ($members.Count -ne $nodes.Count -or !$uid) { throw 'Kind node count or API identity differs.' }
    foreach ($member in $members) {
        $nodeIds[$member] = docker.exe @docker inspect --format '{{.Id}}' $member
        Check-Native 'Read Kind node ID'
    }
    $privateIP = docker.exe @docker inspect --format '{{(index .NetworkSettings.Networks "kind").IPAddress}}' "$name-control-plane"
    Check-Native 'Read the admitted private API route'
    if ($privateIP -notmatch '^(?:10\.|172\.(?:1[6-9]|2[0-9]|3[01])\.|192\.168\.)') { throw 'Kind private route is invalid.' }
    $identities[$name] = [ordered]@{ uid=$uid; kubeconfig=$one; privateIP=$privateIP; nodes=$nodeIds }
    Write-KpcpAtomicJson (Join-Path $plan.run 'clusters.json') $identities

    Invoke-KpcpGuardedMutation -Name "prepare-$name" -Action {
        kind.exe load docker-image --name $name $probeImage
        Check-Native 'Load the restricted route probe'
        kubectl.exe @k create namespace guard-probe
        Check-Native 'Create the route probe namespace'
        (Get-Content -LiteralPath (Join-Path $probeDirectory 'probe-pod.yaml') -Raw).Replace(
            'docker.io/library/kpcp-infra-localstack-probe:1',$probeImage) |
            kubectl.exe @k -n guard-probe create -f -
        Check-Native 'Create the restricted route probe'
        kubectl.exe @k -n guard-probe wait --for=condition=Ready pod/localstack-probe --timeout=60s
        Check-Native 'Wait for the restricted route probe'
        if ($name -ceq $plan.management) {
            kind.exe load docker-image --name $name $fixtureImage $gitTag
            Check-Native 'Load the exact Git images'
            $gitDigest = ($gitImage -split '@')[1]
            docker.exe @docker exec "$name-control-plane" ctr -n k8s.io images tag --force $gitTag "docker.io/alpine/git@$gitDigest"
            Check-Native 'Register the Git init digest inside Kind'
            kubectl.exe @k apply -f (Join-Path $plan.repo 'config/crd/bases')
            Check-Native 'Install current platform CRDs'
            kubectl.exe @k create namespace $gitNamespace
            Check-Native 'Create the owned Git source namespace'
            @"
apiVersion: apps/v1
kind: Deployment
metadata:
  name: fixture
  namespace: $gitNamespace
spec:
  replicas: 1
  selector:
    matchLabels: {app: kpcp-fixed-git}
  template:
    metadata:
      labels: {app: kpcp-fixed-git}
    spec:
      automountServiceAccountToken: false
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        seccompProfile: {type: RuntimeDefault}
      containers:
      - name: git
        image: $fixtureImage
        imagePullPolicy: Never
        ports: [{containerPort: 8080}]
        readinessProbe: {tcpSocket: {port: 8080}}
        securityContext:
          allowPrivilegeEscalation: false
          readOnlyRootFilesystem: true
          capabilities: {drop: [ALL]}
---
apiVersion: v1
kind: Service
metadata:
  name: fixture
  namespace: $gitNamespace
  labels:
    platform.example.io/qa-run: $($plan.owner)
spec:
  selector: {app: kpcp-fixed-git}
  ports: [{port: 8080, targetPort: 8080}]
"@ | kubectl.exe @k create -f -
            Check-Native 'Install the immutable fixture server'
            kubectl.exe @k -n $gitNamespace rollout status deployment/fixture --timeout=75s
            Check-Native 'Wait for the immutable fixture server'
        }
    }
}
Invoke-KpcpGuardedMutation -Name 'build-and-load-exact-platform-images' -Action {
    & (Join-Path $plan.repo 'scripts/build-kind-images.ps1') -Cluster $plan.management -WorkDirectory (Join-Path $plan.run 'images')
}
$alternateRunner = $null
if ($plan.lane -eq 'Core') {
    $buildReceipt = Read-KpcpJson (Join-Path $plan.run 'images/images.json')
    $tag = "docker.io/library/kpcp-runner-identity:$($buildReceipt.workingSourceSHA256.Substring(0,16))"
    $metadata = Join-Path $plan.run 'images/alternate-runner-build.json'
    $record = Join-Path $plan.run 'images/alternate-runner.json'
    Invoke-KpcpGuardedMutation -Name 'prepare-runner-identity-negative' -Action {
        $flags = @('--platform','linux/amd64','--load','--provenance=false','--metadata-file',$metadata,
            '--label',"io.kpcp.source.sha256=$($buildReceipt.workingSourceSHA256)",'--label','io.kpcp.test.variant=runner-identity',
            '-f',(Join-Path $plan.repo 'runner.Dockerfile'),'-t',$tag,$plan.repo)
        docker.exe @docker buildx build @flags
        Check-Native 'Runner identity-drift fixture image'
        $manifest = (Read-KpcpJson $metadata).'containerimage.digest'
        if ($manifest -cnotmatch '^sha256:[0-9a-f]{64}$') { throw 'Alternate Runner digest was not recorded.' }
        $reference = "docker.io/library/kpcp-runner-identity@$manifest"
        if ($manifest -eq ($buildReceipt.images.runner -split '@')[1]) { throw 'The alternate Runner must differ by OCI identity.' }
        kind.exe load docker-image --name $plan.management $tag
        Check-Native 'Load the independently pinned Runner identity'
        docker.exe @docker exec "$($plan.management)-control-plane" ctr -n k8s.io images tag --force $tag $reference | Out-Null
        Check-Native 'Register the alternate Runner manifest'
        Write-KpcpAtomicJson $record @{reference=$reference;platformSourceSHA256=$buildReceipt.workingSourceSHA256}
    }
    $alternateRunner = (Read-KpcpJson $record).reference
}
& (Join-Path $PSScriptRoot 'Protect-ExperimentEgress.ps1')
& (Join-Path $PSScriptRoot 'Write-ExperimentConfig.ps1') -Plan $plan -Identities $identities `
    -HostEndpoint $env:KPCP_INFRA_HOST_LOCALSTACK -AlternateRunner $alternateRunner
Write-KpcpAtomicJson $env:KPCP_INFRA_BOOTSTRAP_RECEIPT ([ordered]@{
    runId=$env:KPCP_INFRA_RUN_ID; primary=$plan.management; primaryUid=$identities[$plan.management].uid
    secondary=$plan.target; secondaryUid=$identities[$plan.target].uid
})
