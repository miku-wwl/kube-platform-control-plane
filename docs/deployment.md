# Deployment and recovery

KPCP deploys into a supplied management Kubernetes API. LocalStack is an
external service with host and Pod routes supplied by the operator. AWS
infrastructure owned by KPCP starts and ends with Terraform. The lab uses
dummy identity `000000000000` and a dummy secret value `test`.

## Build the deployment images

From a clean checkout, build the Controller and Runner for the supplied
cluster architecture. Push to a registry reachable from the cluster and
use the resulting `name@sha256:...` references in the manager deployment
and EnvironmentClass. Use registry paths you own.

```sh
docker buildx build --platform linux/amd64 --push -t "$REGISTRY/kpcp-controller:$VERSION" .
docker buildx build --platform linux/amd64 --push -f runner.Dockerfile -t "$REGISTRY/kpcp-runner:$VERSION" .
docker buildx imagetools inspect "$REGISTRY/kpcp-controller:$VERSION"
docker buildx imagetools inspect "$REGISTRY/kpcp-runner:$VERSION"
```

## Backend and artifact storage

Copy [the bootstrap module](../config/terraform/localstack-bootstrap/) and
its lockfile into a private persistent working directory. Use fresh names for
the artifact and state buckets and retain the bootstrap state when the
deployment is active. The bootstrap provider has explicit S3, STS and IAM
loopback endpoints and the dummy account allowlist.

```powershell
$env:AWS_EC2_METADATA_DISABLED = 'true'
terraform init -input=false -lockfile=readonly
terraform plan -out bootstrap.plan -var 'endpoint=http://127.0.0.1:4566' -var "artifact_bucket=$artifactBucket" -var "state_bucket=$stateBucket"
terraform apply bootstrap.plan
```

Each installation needs a distinct state bucket or backend key prefix, and each
managed stack sharing a backend needs its own workspace. The emulator demo's
module inputs include a fixed bucket name. Allocate distinct resource names
in each test Class. Preserve the original backend and workspaces for existing
stacks. Use S3 native locking and path style on the Pod-facing endpoint.

```hcl
bucket                       = "your-kpcp-state-bucket"
key                          = "your-installation/terraform.tfstate"
region                       = "us-east-1"
use_lockfile                 = true
use_path_style               = true
skip_credentials_validation  = true
skip_region_validation       = true
skip_requesting_account_id   = true
skip_metadata_api_check      = true
endpoints = {
  s3  = "http://host.docker.internal:4566"
  sts = "http://host.docker.internal:4566"
}
```

In the management cluster, use a dedicated tenant namespace ConfigMap with key
`backend.hcl` and a separate emulator credential Secret. The Class references
both objects in the Environment's namespace. Use the
[API types](../api/v1alpha1/types.go) and [S3 fixture inputs](../test/fixtures/terraform/aws-compatible-basic/)
to supply the immutable module revision, backend, Runner digest, execution
profile, target and manual approval policy.

Apply the [CRDs](../config/crd/bases/), [manager namespace](../config/manager/namespace.yaml)
and [management RBAC](../config/rbac/). Prepare a site-specific copy of the
[manager deployment](../config/manager/manager.yaml) with the built image
and the target registry and kubeconfig mounts. Enable execution with
`PCP_ENABLE_TERRAFORM_EXECUTION=true` in the prepared lab. Set the artifact
endpoint, region and bucket through `PCP_ARTIFACT_ENDPOINT`,
`PCP_ARTIFACT_REGION` and `PCP_ARTIFACT_BUCKET` when using a shared store.
The replicas coordinate through a Leader Lease. Set management and Runner
egress for the actual Git, emulator, Kubernetes, DNS and provider routes.

## Target and application enrollment

Supply a private target registry through `PCP_TARGETS_FILE` and a trusted
`PCP_KUBECONFIG` with control-plane-reachable routes. Each identity uses
`provider: kubernetes`, its account/region, cluster name and actual
`kube-system` namespace UID. Its connection uses `authMode: kubeconfig-context`,
an explicit context name, and `endpoint: kubeconfig:<context>`. The Controller
checks the target identity against the live API before runtime mutation.

For a supplied Kind target, use the [Kind installer](../scripts/install-halter-kind.ps1)
to build and load the [pinned Halter release](../config/halter/release.json),
install its CRDs and configure the operator. Use a private work directory.
Add `-InstallRetainedLocalStorage` for the supplied Kind local-path class.

```powershell
./scripts/install-halter-kind.ps1 -Cluster $target -Kubeconfig $targetConfig -WorkDirectory $privateDirectory -InstallRetainedLocalStorage
```

Supply scoped target credentials. In a new immutable EnvironmentClass,
select the reviewed runtime contract.

```yaml
spec:
  dataRetentionPolicy: Retain
  runtimeProfile:
    operatorManifestRef: halter/valkey-cluster-operator@015921f26abe77fdb95ee78e5ea1bd452283f51f
    valkeyImage: ghcr.io/halter/valkey-server:9.1.3@sha256:daca57a01f02742c187801b6e71bae729e1b7f92118a5da045f0f18bfa9eeef8
    valkeyStorageClass: kpcp-local-retain
    valkeyStorageSize: 1Gi
```

An Environment can select that Class with `spec.valkey.enabled: true`,
`shards` and `replicas`. The target namespace embeds the Environment UID. KPCP
creates and prunes the domain CR through ResourceSet ownership. The Halter
Controller reconciles the workload and storage requirements in the target.
The supplied [local-path StorageClass](../config/halter/storage-kind.yaml)
retains PVC/PV data inside the Kind target. With externally installed OpenEBS
Rawfile CSI, choose an explicit `Retain` StorageClass with expansion enabled
for deployments that need online resize. The reviewed Rawfile chart, loop
devices and expansion receipts are recorded in the [historical release](release.md).

## Recovery of an uncertain deletion

When the InfraStack reports `RecoveryRequired`, review the original run, job,
saved plan and durable evidence. Request normal Environment deletion first. On
the owned InfraStack, annotate the exact uncertain Apply Run UID. An optional
nonce after the slash explicitly requests another observation after a failure
or expiry. The annotation alone authorizes observation.

```powershell
kubectl --kubeconfig $management --context $context -n $namespace annotate infrastack $stack "platform.example.io/recovery-request=$uncertainApplyUID/first"
```

Review the new Recovery Plan and submit its exact ChangeApproval through the
standard endpoint or Kubernetes API. A NoChange recovery still has a saved
plan and independent approval. The Runner rechecks backend lineage, serial,
workspace, immutable report and the supported inventory. An inconsistent
snapshot, unavailable old Job, untracked resource or replaced execution
identity leaves finalizers in place. The supported path closes deletion of
tracked AWS-compatible S3 bucket infrastructure. Existing evidence without a
state observation is held for manual review. A legacy Class Mode Stack keeps
its existing Runner name and role binding when the Controller upgrades.
A missing, foreign-owned or mismatched legacy Runner identity requires
operator investigation. Verify the recorded account and its ownership before
changing a recovery environment. Take account of the execution
incarnation during recovery. After an emulator state-loss incident, leave
the old Controller stopped and reconcile inventory through read-only APIs and
sealed historical records. A new empty emulator account supplies no proof
of an old Terraform transaction. Fresh Recovery in the new environment uses
new Jobs, backend keys, state lineages and approvals.

Use normal runtime prune and approved Terraform Destroy before removing
management resources. Archive required state and evidence, then empty only
the installation's verified artifact/state bucket data and destroy the two
bootstrap buckets using the retained Terraform state. The bootstrap has no
emulator lifecycle resource. [Architecture](architecture.md) · [Guarded smoke](development.md#guarded-smoke)
