# Deployment and recovery

Use two supplied Kubernetes APIs. The management API stores KPCP resources
and runs the Controller and Terraform Jobs. The target API hosts Halter
and Valkey. The [image lock](../config/images.lock.json) records the
released Linux amd64 digests and their source revision.

## Install the management plane and target operator

Clone the KPCP repository at the deployment release and run from its root.
Set `MANAGEMENT` and `TARGET` to explicit kubeconfig contexts.

```sh
kubectl --context "$MANAGEMENT" apply --server-side -k config
kubectl --context "$TARGET" apply --server-side -k config/halter
kubectl --context "$MANAGEMENT" -n platform-system rollout status deployment/platform-control-plane
kubectl --context "$TARGET" wait --for=condition=Established crd/valkeyclusters.cache.halter.io
kubectl --context "$TARGET" -n valkey-cluster-operator-system rollout status deployment/valkey-cluster-operator-controller-manager
```

The default management deployment starts with Terraform execution disabled.
Use the [LocalStack overlay](../config/overlays/localstack/) to enable execution
with the published Runner. The overlay mounts the explicit target registry and
kubeconfig.

Use a Retain StorageClass on the target for Valkey. For Kind with the
local-path provisioner, apply the supplied [storage class](../config/halter/storage-kind.yaml).
A deployment that needs online expansion requires an installed capable CSI
driver and an explicit Retain StorageClass with expansion enabled. Set
the class name in the EnvironmentClass. The [accepted release](release.md)
records the separate OpenEBS Rawfile experiment.

## Configure external LocalStack and enroll a target

Supply a running LocalStack with separate reachable host and Pod endpoints.
Use the [bootstrap module](../config/terraform/localstack-bootstrap/) and
its lockfile in a private working directory to create separate artifact and
state buckets. Keep the bootstrap state private. Run Terraform 1.17.2 with
the module's fixed provider, loopback S3/STS/IAM endpoint, and dummy
emulator credentials. The bootstrap also routes S3 Control through
`localhost.localstack.cloud` on the same port. Check that
`000000000000.localhost.localstack.cloud` resolves to loopback before applying.
Select distinct names for the two buckets and each environment's test resource.
[LocalStack Terraform S3 Control routing](https://docs.localstack.cloud/aws/tutorials/s3-static-website-terraform/)

```sh
terraform init -input=false -lockfile=readonly
terraform plan -out bootstrap.plan -var 'endpoint=http://127.0.0.1:4566' \
  -var "artifact_bucket=$ARTIFACT_BUCKET" -var "state_bucket=$STATE_BUCKET"
terraform apply bootstrap.plan
```

Copy the [target registry example](../config/examples/targets.example.json)
to a private directory. Use a least-privilege kubeconfig whose selected API
route is reachable from the management Pods. Set the registry's cluster and
context names consistently with the EnvironmentClass and set its
`incarnationId` to the UID of `kube-system` on the actual target API.

```sh
kubectl --context "$TARGET" get namespace kube-system -o jsonpath='{.metadata.uid}'
kubectl --context "$MANAGEMENT" -n platform-system create secret generic kpcp-targets \
  --from-file=targets.json="$TARGETS_JSON" --from-file=kubeconfig="$TARGET_KUBECONFIG"
kubectl --context "$MANAGEMENT" -n platform-system create configmap kpcp-artifacts \
  --from-literal=PCP_ARTIFACT_ENDPOINT="$POD_LOCALSTACK_ENDPOINT" \
  --from-literal=PCP_ARTIFACT_REGION=us-east-1 \
  --from-literal=PCP_ARTIFACT_BUCKET="$ARTIFACT_BUCKET"
kubectl --context "$MANAGEMENT" -n platform-system create secret generic kpcp-localstack \
  --from-literal=AWS_ACCESS_KEY_ID=000000000000 --from-literal=AWS_SECRET_ACCESS_KEY=test
kubectl --context "$MANAGEMENT" apply --server-side -k config/overlays/localstack
kubectl --context "$MANAGEMENT" -n platform-system rollout status deployment/platform-control-plane
```

Use the verified emulator Pod route consistently in the backend, artifacts
configuration, execution profile and Terraform inputs. For the AWS 6.74.0
fixture, use a LocalStack DNS name whose account-prefixed alias also points
to the emulator. AWS S3 Control uses that alias to manage bucket tags.
Restrict Runner Pod egress to Kubernetes, LocalStack, Git and the required
registry routes. The
[manager network policy template](../config/manager/networkpolicy.yaml)
can be adapted to those endpoints and the deployment's actual CNI.

## Supply an EnvironmentClass

In a dedicated tenant namespace, create a `kpcp-backend` ConfigMap from a
private `backend.hcl` and a `kpcp-localstack` Secret with the same dummy
emulator credentials. The Class resolves these references in the
Environment's namespace. Each installation needs a distinct key prefix or
state bucket, and each managed Stack has its own workspace.

```hcl
bucket                      = "your-kpcp-state-bucket"
key                         = "your-installation/terraform.tfstate"
region                      = "us-east-1"
use_lockfile                = true
use_path_style              = true
skip_credentials_validation = true
skip_region_validation      = true
skip_requesting_account_id  = true
skip_metadata_api_check     = true
endpoints = {
  s3  = "http://localstack.example.invalid:4566"
  sts = "http://localstack.example.invalid:4566"
}
```

```sh
kubectl --context "$MANAGEMENT" -n "$TENANT" create configmap kpcp-backend --from-file=backend.hcl="$BACKEND_HCL"
kubectl --context "$MANAGEMENT" -n "$TENANT" create secret generic kpcp-localstack \
  --from-literal=AWS_ACCESS_KEY_ID=000000000000 --from-literal=AWS_SECRET_ACCESS_KEY=test
```

Copy the [EnvironmentClass example](../config/examples/environment-class.yaml).
Set the target UID and route, artifact bucket, owned environment bucket,
and Retain StorageClass for the site. The example pins the published Runner,
patched Halter operator and upstream Valkey operand. Both Terraform version
fields bind the new Class to 1.17.2. Match the Controller artifact configuration
and retain the source and image identities of existing Classes.

```sh
kubectl --context "$MANAGEMENT" apply --server-side -f "$ENVIRONMENT_CLASS"
kubectl --context "$MANAGEMENT" get environmentclass -o wide
```

Create a `PlatformEnvironment` selecting the Class. To enable Valkey, set
`spec.valkey.enabled` with the desired shard and replica counts. Choose enough
target nodes for the per-shard host anti-affinity. Wait for the saved Plan and
review its evidence before submitting a matched `ChangeApproval`. The
Controller and Runner preserve the same ownership and approval workflow.
[Architecture](architecture.md)

## Upgrade a Runner

Use a new versioned EnvironmentClass and a fresh Plan with independent
approval. A saved Plan from Terraform 1.14.0 or the AWS 5.100.0 lock remains
tied to its original Runner, source bundle, provider checksums and exact
approval. Never submit it to the new image. Close or assess uncertain
historical mutations under their recorded identity before admitting
new execution. Avoid editing an in-flight Stack to point at the new toolchain.

## Recovery of an uncertain deletion

When the InfraStack reports `RecoveryRequired`, review the original run,
Job, saved plan and durable evidence. Request normal Environment deletion
first. On the owned InfraStack, annotate the exact uncertain Apply Run UID.
An optional nonce after the slash requests another observation after a
failure or expiry. The annotation authorizes observation.

```sh
kubectl --context "$MANAGEMENT" -n "$TENANT" annotate infrastack "$STACK" \
  "platform.example.io/recovery-request=$UNCERTAIN_APPLY_UID/first"
```

Review the Recovery Plan and submit its exact ChangeApproval. A
NoChange recovery also requires a saved plan and independent approval.
The Runner rechecks backend lineage, serial, workspace, immutable report
and the supported S3 inventory. An inconsistent snapshot, unverifiable old
Job, unexpected resource or replaced identity keeps finalizers in place.

After emulator state loss, stop the old execution path and reconcile the
inventory through read-only APIs and sealed records. Preserve retained
state, workspaces and the original execution identity for existing stacks.
New environments need their own backend keys, runs, state lineages and
approvals.

Use normal application pruning and approved Terraform Destroy before
retiring management resources. Review retained storage by UID. Archive
the required state and evidence, then retire verified owned bootstrap
resources using the retained Terraform state. LocalStack remains external.
