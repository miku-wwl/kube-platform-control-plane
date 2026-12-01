# Deployment and recovery

KPCP deploys into a supplied management Kubernetes API. LocalStack is an
external service with host and Pod routes supplied by the operator. AWS
infrastructure owned by KPCP starts and ends with Terraform. The lab uses
dummy identity `000000000000` and a dummy secret value `test`.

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

Use a dedicated namespace ConfigMap with key `backend.hcl` and a separate
emulator credential Secret. Freeze the backend, module source, route profile
and credential Ref in the EnvironmentClass. Deploy the
[CRDs](../config/crd/bases/), [management RBAC](../config/rbac/), and a
site-specific copy of the [manager template](../config/manager/manager.yaml)
with the exact image, registry, artifact bucket and egress. The Leader Lease is
enabled in the replica deployment. Bind Pod network egress to the Git, emulator,
Kubernetes, DNS and required provider endpoints for the supplied environment.

## Target and application enrollment

Supply a private target registry through `PCP_TARGETS_FILE` and a trusted
`PCP_KUBECONFIG` with control-plane-reachable routes. Each identity uses
`provider: kubernetes`, its account/region, cluster name and actual
`kube-system` namespace UID. Its connection uses `authMode: kubeconfig-context`,
an explicit context name, and `endpoint: kubeconfig:<context>`. The Controller
checks the target identity against the live API before runtime mutation.

Install the [pinned Halter release](../config/halter/release.json) through the
[Kind installer](../scripts/install-halter-kind.ps1). Configure secure,
appropriately scoped target credentials and storage. In a new immutable
EnvironmentClass, select the reviewed runtime contract:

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
The supplied local-path StorageClass supports retention of PVC/PV data in the
target cluster. The guarded application experiment uses
[kpcp-rawfile-retain](../config/halter/rawfile-kind-values.yaml) with the pinned
OpenEBS Rawfile chart and separate loop-backed ext4 volumes. The CSI chart
runs on the dedicated target with snapshots and analytics disabled. Confirm
genuine resize using the mounted filesystem capacity, original Pod UID and
data reads. Retire test storage only after checking the exact claim and volume
identities. [OpenEBS volume resize](https://openebs.io/docs/main/user-guides/local-storage-user-guide/local-pv-rawfile/advanced-operations/rawfile-resize)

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
emulator lifecycle resource. [Architecture](architecture.md) · [Guarded E2E](development.md#guarded-e2e)
