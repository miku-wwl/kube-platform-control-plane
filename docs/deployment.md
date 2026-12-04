# Deployment and recovery

Use two supplied Kubernetes APIs. The management API stores KPCP resources
and runs the Controller, Terraform Jobs and the Console with its Platform
API. The target API hosts Halter and Valkey. The two image locks record
the Linux amd64 digests and their individual source revisions.
[Product pins](../config/product.lock.json) · [Backend pins](../config/images.lock.json)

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
The product overlay enables execution with the published Runner, mounts the
enrolled target registry and kubeconfig, and adds the Console. The
backend-only LocalStack overlay is also available.
[Product overlay](../config/overlays/product/) · [Backend-only overlay](../config/overlays/localstack/)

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
The target principal needs to read that namespace, reconcile the approved
runtime kinds, and get the selected StorageClass to verify its Retain
policy. Check the target worker Pods' API route so Halter and the storage
provisioner can reconcile on any eligible node.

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
```

Use the verified emulator Pod route consistently in the backend, artifacts
configuration, execution profile and Terraform inputs. For the AWS 6.74.0
fixture, use a LocalStack DNS name whose account-prefixed alias also points
to the emulator. AWS S3 Control uses that alias to manage bucket tags.
Restrict Runner Pod egress to the required Kubernetes, LocalStack and
module routes. Allow the Controller to reach the enrolled target and
the artifact route. Restrict these policies to the site's CNI, Service
DNAT behavior and private endpoint IPs.
[Manager network policy](../config/manager/networkpolicy.yaml)

## Start the local Console

The Console artifact reader uses a private IPv4 route to the same emulator
bucket. Set `CONSOLE_ARTIFACT_ENDPOINT` to a literal RFC 1918 HTTP address
with a port and set `CONSOLE_ARTIFACT_IP` to that same address. When the
Controller or Runner uses the emulator's DNS name for S3 Control, keep
that DNS route in its own configuration. The Console also needs the
Kubernetes API Service or endpoint IP and port for reads and writes.
Copy the egress template, replace its documentation-only addresses and
apply it before waiting for readiness.
[Console egress template](../config/examples/console-egress.yaml)

~~~sh
kubectl --context "$MANAGEMENT" -n platform-system create configmap kpcp-console-settings \
  --from-literal=artifactEndpoint="$CONSOLE_ARTIFACT_ENDPOINT" \
  --from-literal=artifactIP="$CONSOLE_ARTIFACT_IP"
kubectl --context "$MANAGEMENT" apply --server-side -f "$CONSOLE_EGRESS_POLICY"
kubectl --context "$MANAGEMENT" apply --server-side -k config/overlays/product
kubectl --context "$MANAGEMENT" -n platform-system rollout status deployment/platform-control-plane
kubectl --context "$MANAGEMENT" -n platform-system rollout status deployment/kpcp-console
kubectl --context "$MANAGEMENT" -n platform-system port-forward \
  --address=127.0.0.1 service/kpcp-console 8090:8090
~~~

Open [the Console](http://127.0.0.1:8090). The pod listener and the
operator's port-forward both use loopback. The API ServiceAccount can
write Environment intent, create exact ChangeApprovals, and manage
Classes and templates. Give port-forward access only to a trusted
operator. Keep this listener off Ingress, NodePort and LoadBalancer.
Shared Console authentication and tenancy require a separate deployment
design. [Console access and API boundaries](console.md#product-access)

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

In the Console, open **New environment**, select the Ready Class and
tenant namespace, then enter a name and capacity. Enable Valkey at
creation and choose the shards and replicas with enough eligible nodes
for per-shard anti-affinity. Review the saved Plan and record its exact
approval. Wait for Apply and observe the **Applications** view. Deleting
the Environment by name uses normal application pruning followed by its
own Destroy plan and approval.

Capacity changes update the desired count. A Class can opt into passing
that count to a Terraform module with `spec.inputs.node_count:
"kpcp:environment-node-count"`. The pinned module must declare the
numeric `node_count` input and the module contract must list it. Use
a new Class version for that module revision. The example backend
module manages one bucket. The hosted product fixture exercises an
actual capacity-dependent S3 inventory and independently approves the
resulting Plan. [Architecture](architecture.md) ·
[Hosted lifecycle fixture](../e2e/product/lab.sh)

## Upgrade a Runner

Use a new versioned EnvironmentClass and a fresh Plan with independent
approval. A saved Plan from Terraform 1.14.0 or the AWS 5.100.0 lock remains
tied to its original Runner, source bundle, provider checksums and exact
approval. Never submit it to the new image. Close or assess uncertain
historical mutations under their recorded identity before admitting
new execution. Avoid editing an in-flight Stack to point at the new toolchain.

## Reapply or roll back

Reapply the same product overlay to converge the declaration. Restart the
Console independently to reload settings. Its session is local to the
browser. Kubernetes keeps the Environment, approval and run state. For a
Console rollback, render the intended previous Console digest and reapply
only that Deployment. Preserve the ServiceAccount, RBAC and NetworkPolicy.

Before reverting a Controller, finish or reconcile pending mutations and
review the EnvironmentClasses against its input bindings. Keep a Class with
an active opt-in capacity binding on a compatible Controller. Preserve the
Runner digest, provider lockfile, source closure, workspace and original
evidence associated with every pending Plan. Use a new Plan and approval when
changing that execution identity.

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
