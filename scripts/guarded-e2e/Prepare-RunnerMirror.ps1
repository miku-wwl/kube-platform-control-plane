#Requires -Version 7.2
$ErrorActionPreference = 'Stop'
Assert-KpcpSafeBoundary
$cwd = (Get-Location).ProviderPath
$plan = Read-KpcpJson (Join-Path $cwd 'inputs.json')
$clusters = Read-KpcpJson (Join-Path $cwd 'clusters.json')
$cfg = Read-KpcpJson $plan.config
$checkpointPath = if ($plan.lane -ceq 'Halter') { $plan.halterCheckpoint } else { $plan.coreCheckpoint }
$checkpoint = Read-KpcpJson $checkpointPath
$ns = $checkpoint.namespace
$mirrorName = "kpcp-closure-mirror-$($plan.owner)"
$mount = "/run/$mirrorName"
$volume = 'kpcp-reviewed-provider-mirror'
$providerPath = '/opt/kpcp/terraform-providers'
$node = "$($plan.management)-control-plane"
$docker = @('--context','desktop-linux')
$api = @('--kubeconfig',$cfg.Kubeconfig,'--context',$cfg.Context,'--request-timeout=10s')
if ($plan.management -cne $env:KPCP_INFRA_CLUSTER -or $plan.owner -cnotmatch '^[a-f0-9]{8}$' -or
    $ns -cnotmatch '^kpcp-[0-9]{15,20}$' -or $cfg.RunnerImage -cnotmatch '^docker\.io/library/kpcp-runner@sha256:[a-f0-9]{64}$') {
    throw 'The mirror requires the exact admitted management API and reviewed image.'
}
$uid = kubectl.exe @api get namespace $ns -o 'jsonpath={.metadata.uid}'
if ($LASTEXITCODE -or $uid -cne $checkpoint.namespaceUID) { throw 'The mirror namespace identity changed.' }
$id = docker.exe @docker inspect --format '{{.Id}}' $node
if ($LASTEXITCODE -or $id -cne $clusters[$plan.management].nodes[$node]) { throw 'The mirror node identity changed.' }
$alternate = if ($plan.lane -ceq 'Halter') { $checkpoint.upgrade.runnerImage } else { $cfg.FinalSafetyRunnerImage }
if ($alternate -cnotmatch '^docker\.io/library/kpcp-runner(?:-identity)?@sha256:[a-f0-9]{64}$' -or $alternate -ceq $cfg.RunnerImage) {
    throw 'The candidate needs the retained alternate Runner digest.'
}
$layerProof = @{}
foreach ($ref in @($cfg.RunnerImage,$alternate)) {
    $digest = ($ref -split '@',2)[1]
    $manifest = docker.exe @docker exec $node ctr -n k8s.io content get $digest | ConvertFrom-Json -AsHashtable
    if ($LASTEXITCODE -or !$manifest.layers) { throw 'The exact locally imported Runner manifest is unavailable.' }
    $layerProof[$ref] = @($manifest.layers.digest)
}
if (($layerProof[$cfg.RunnerImage] -join '|') -cne ($layerProof[$alternate] -join '|')) {
    throw 'The alternate Runner filesystem layers differ from the locked package source.'
}
$lock = Join-Path $plan.repo 'test/fixtures/terraform/aws-compatible-basic/.terraform.lock.hcl'
$lockHashes = @([regex]::Matches((Get-Content -LiteralPath $lock -Raw),'"zh:([a-f0-9]{64})"') | ForEach-Object { $_.Groups[1].Value })
$cacheScript = @'
set -eu
root=$1
image=$2
job=$3
lock_hashes=$4
test ! -e "$root"
mkdir -m 0700 "$root"
mount -t tmpfs -o size=1000m,nosuid,nodev,mode=0755 tmpfs "$root"
mkdir -p "$root/mirror" "$root/probe"
ctr -n k8s.io run --rm --read-only --mount "type=bind,src=$root/mirror,dst=/cache,options=rbind:rw" "$image" "$job-unpack" /bin/sh -ec '
    zip=/opt/kpcp/terraform-providers/registry.terraform.io/hashicorp/aws/terraform-provider-aws_5.100.0_linux_amd64.zip
    test -r "$zip"
    archive=$(sha256sum "$zip"); archive=${archive%% *}
    case " $1 " in *" $archive "*) ;; *) exit 19 ;; esac
    dir=/cache/registry.terraform.io/hashicorp/aws/5.100.0/linux_amd64
    mkdir -p "$dir"
    unzip -q "$zip" -d "$dir"
    test -x "$dir/terraform-provider-aws_v5.100.0_x5"
    binary=$(sha256sum "$dir/terraform-provider-aws_v5.100.0_x5"); binary=${binary%% *}
    printf "archive=%s\nbinary=%s\n" "$archive" "$binary"
' sh "$lock_hashes"
chmod -R a-w "$root/mirror"
'@
Invoke-KpcpGuardedMutation -Name 'prepare-verified-terraform-provider-mirror' -Action {
    $seed = ($cacheScript + "`n# End of mirror setup") | docker.exe @docker exec -i $node sh -s -- $mount $cfg.RunnerImage $mirrorName ($lockHashes -join ' ')
    if ($LASTEXITCODE) { throw 'The local Runner provider archive did not unpack into the guarded mirror.' }
    $seed | Set-Content -LiteralPath (Join-Path $plan.run 'provider-mirror-seed.txt') -Encoding utf8NoBOM
    $archive = @($seed | Where-Object { $_ -match '^archive=[a-f0-9]{64}$' })
    $binary = @($seed | Where-Object { $_ -match '^binary=[a-f0-9]{64}$' })
    if ($archive.Count -ne 1 -or $binary.Count -ne 1) { throw 'The unpacked mirror lacks package and binary digests.' }
    $probeConfig = Join-Path $plan.run 'provider-probe.tf'
    @'
terraform {
  required_providers {
    aws = { source = "hashicorp/aws", version = "5.100.0" }
  }
}
'@ | Set-Content -LiteralPath $probeConfig -Encoding utf8NoBOM
    $probeFiles = @{'main.tf'=$probeConfig;'.terraform.lock.hcl'=$lock}
    foreach ($filename in $probeFiles.Keys) {
        $bytes = [Convert]::ToBase64String([IO.File]::ReadAllBytes($probeFiles[$filename]))
        docker.exe @docker exec $node sh -ec 'printf %s "$1" | base64 -d > "$2"' sh $bytes "$mount/probe/$filename"
        if ($LASTEXITCODE) { throw 'Could not write the reviewed input into the node-local tmpfs.' }
    }
    $probe = @'
set -eu
cd /probe
terraform init -backend=false -input=false -no-color -lockfile=readonly >&2
selected=.terraform/providers/registry.terraform.io/hashicorp/aws/5.100.0/linux_amd64
test -L "$selected"
test "$(readlink "$selected")" = /opt/kpcp/terraform-providers/registry.terraform.io/hashicorp/aws/5.100.0/linux_amd64
printf 'workspaceKiB=%s\n' "$(du -sk .terraform | cut -f1)"
'@
    $smoke = docker.exe @docker exec $node ctr -n k8s.io run --rm --read-only `
        --mount "type=bind,src=$mount/mirror,dst=$providerPath,options=rbind:ro" `
        --mount "type=bind,src=$mount/probe,dst=/probe,options=rbind:rw" `
        $cfg.RunnerImage "$mirrorName-probe" /bin/sh -ec $probe
    if ($LASTEXITCODE -or ($smoke -join "`n") -notmatch 'workspaceKiB=([0-9]+)' -or [int]$Matches[1] -gt 1024) {
        throw 'Terraform did not install the locked provider through the read-only symlink.'
    }
    $workspaceKiB = [int]$Matches[1]
    $excel = @"
Object{spec: Object.spec{
 volumes: [Object.spec.volumes{name: '$volume', hostPath: Object.spec.volumes.hostPath{path: '$mount/mirror', type: 'Directory'}}],
 containers: [Object.spec.containers{name: 'terraform-runner', volumeMounts: [Object.spec.containers.volumeMounts{name: '$volume', mountPath: '$providerPath', readOnly: true}]}]
}}
"@
    $labels = @{'platform.example.io/qa-run'=$plan.owner}
    $admission = 'admissionregistration.k8s.io/v1'
    $policy = [ordered]@{ apiVersion=$admission; kind='MutatingAdmissionPolicy'; metadata=@{name=$mirrorName; labels=$labels}; spec=@{
        failurePolicy='Fail'; reinvocationPolicy='Never'
        matchConstraints=@{
            namespaceSelector=@{matchLabels=@{'platform.example.io/e2e'=$ns}}
            resourceRules=@(@{apiGroups=@('');apiVersions=@('v1');operations=@('CREATE');resources=@('pods')})
        }
        matchConditions=@(
            @{name='exact-lab-namespace';expression="request.namespace == '$ns'"},
            @{name='owned-job';expression="has(object.metadata.ownerReferences) && object.metadata.ownerReferences.exists(o, o.kind == 'Job' && has(o.controller) && o.controller)"},
            @{name='run-label';expression="has(object.metadata.labels) && 'platform.example.io/terraform-run-uid' in object.metadata.labels"},
            @{name='pinned-runner';expression="object.spec.containers.exists(c, c.name == 'terraform-runner' && c.image in ['$($cfg.RunnerImage)', '$alternate'] && c.command == ['terraform-runner'])"}
        )
        mutations=@(@{patchType='ApplyConfiguration';applyConfiguration=@{expression=$excel}})
    }}
    $binding = [ordered]@{apiVersion=$admission;kind='MutatingAdmissionPolicyBinding';metadata=@{name=$mirrorName;labels=$labels};spec=@{policyName=$mirrorName}}
    foreach ($object in @($policy,$binding)) {
        $object | ConvertTo-Json -Depth 20 -Compress | kubectl.exe @api create -f -
        if ($LASTEXITCODE) { throw 'Could not bind the test-only provider mirror.' }
    }
    $pod = @{apiVersion='v1';kind='Pod';metadata=@{name="mirror-admission-$($plan.owner)"; namespace=$ns;
        labels=@{'platform.example.io/terraform-run-uid'='provider-mirror-dry-run'};
        ownerReferences=@(@{apiVersion='batch/v1';kind='Job';name='provider-mirror-dry-run';uid='0078a002-5345-42ba-9d98-0b13ec21fbab';controller=$true})};
        spec=@{restartPolicy='Never';containers=@(@{name='terraform-runner';image=$cfg.RunnerImage;command=@('terraform-runner')})}}
    $selected=$null
    for($attempt=0;$attempt -lt 15;$attempt++) {
        $reply=$pod | ConvertTo-Json -Depth 16 -Compress | kubectl.exe @api create --dry-run=server -f - -o json
        if ($LASTEXITCODE) { throw 'Server rejected the in-scope Runner admission probe.' }
        $selected=$reply | ConvertFrom-Json
        if ($selected.spec.volumes.name -ccontains $volume) { break }
        Start-Sleep -Milliseconds 500
    }
    $bindingMount=@($selected.spec.containers[0].volumeMounts | Where-Object name -CEQ $volume)
    if ($bindingMount.Count -ne 1 -or !$bindingMount[0].readOnly -or $bindingMount[0].mountPath -cne $providerPath) {
        throw 'Kubernetes did not apply the exact read-only mirror volume.'
    }
    $pod.metadata.namespace='default'
    $outside=$pod | ConvertTo-Json -Depth 16 -Compress | kubectl.exe @api create --dry-run=server -f - -o json | ConvertFrom-Json
    if ($LASTEXITCODE -or $outside.spec.volumes.name -ccontains $volume) { throw 'The mirror policy modified another namespace.' }
    $pod.metadata.namespace=$ns
    $pod.spec.containers[0].command=@('/bin/sh')
    $other=$pod | ConvertTo-Json -Depth 16 -Compress | kubectl.exe @api create --dry-run=server -f - -o json | ConvertFrom-Json
    if ($LASTEXITCODE -or $other.spec.volumes.name -ccontains $volume) { throw 'The mirror policy modified a non-Runner command.' }
    Write-KpcpAtomicJson (Join-Path $plan.run 'provider-mirror.json') @{
        namespace=$ns; namespaceUID=$uid; managementNode=$node; nodeID=$id; policy=$mirrorName; mount=$mount;
        image=$cfg.RunnerImage; alternate=$alternate; sameFilesystemLayers=$layerProof[$cfg.RunnerImage]; lockfileSHA256=(Get-FileHash -LiteralPath $lock).Hash;
        upstreamArchiveSHA256=$archive[0].Substring(8); binarySHA256=$binary[0].Substring(7);
        actualSymlink=$true; pluginWorkspaceKiB=$workspaceKiB; dryRunScoped=$true
    }
}
