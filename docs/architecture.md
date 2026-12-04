# Architecture

KPCP separates infrastructure execution from runtime reconciliation. A
PlatformEnvironment selects an immutable EnvironmentClass. The Controller
materializes an InfraStack for Terraform and a ResourceSet for owned objects
on the enrolled target.

```mermaid
flowchart TD
    Class[EnvironmentClass] --> Env[PlatformEnvironment]
    Env --> Stack[InfraStack]
    Stack --> Plan[TerraformRun Plan]
    Plan --> Approval[ChangeApproval]
    Approval --> Apply[TerraformRun Apply]
    Apply --> Discovery[Verified target discovery]
    Discovery --> Set[ResourceSet]
    Set --> Target[Enrolled target]
    Target --> Ready[Current-generation Environment ready]
```

## Product request path

~~~mermaid
flowchart LR
    Browser[Local browser] -->|Kubernetes port-forward| Console[Console and Go API]
    Console -->|Intent, approval, status| Management[(Management Kubernetes API)]
    Console -->|Verified Plan view| Artifacts[(External emulator artifacts)]
    Management --> Controller
    Controller --> Jobs[Terraform Runner Jobs]
    Jobs -->|State, native locks, resources| Emulator[External LocalStack]
    Jobs --> Artifacts
    Controller -->|Enrolled target API| Halter[Halter and Valkey]
~~~

The Console image reads Kubernetes through its dedicated ServiceAccount and
uses the immutable artifact store to render the selected Plan. The Controller
owns execution admission, convergence and recovery. Terraform acquires the
native S3 state lock. Deployment separates the
management and target API identities even on a single physical host.
[Runtime access and setup](deployment.md#start-the-local-console)

## Controller and Runner

| Component | Responsibility |
| --- | --- |
| EnvironmentClass Controller | Validates versioned configuration, reports readiness and usage, and protects referenced classes |
| PlatformEnvironment Controller | Creates the owned InfraStack and ResourceSet, scopes Runner RBAC to the Environment UID, and coordinates finalizers |
| InfraStack Controller | Serializes intent, workspace changes, approval, and destruction |
| TerraformRun Controller | Admits execution against immutable inputs, owns the Job, and records or reconstructs terminal state |
| Runner | Validates approved inputs, executes Terraform, and publishes immutable artifacts and terminal evidence |
| ResourceSet Controller | Resolves the enrolled API, records ownership, applies intent, and prunes exact owned objects |
| Console API | Validates and records operator intent and approvals, and reads resources and evidence |

Go Controllers use a Kubernetes Leader Lease. Durable state records what was
intended and which exact Job executed it. A new leader reconciles that state
and the live Job rather than treating a temporary absence as permission to
repeat an execution.

## Execution and evidence

1. The Controller snapshots the pinned module, typed inputs, backend,
   execution identity, credentials version, and workspace. Plan runs use the
   explicit emulator endpoints and state locking in the accepted profile.
2. The Runner publishes the saved plan, report, source and backend closures,
   and terminal evidence with content digests. Immutable artifact writes
   reject replacement of an existing key.
3. A ChangeApproval binds the Plan Run UID, plan digest, report, and effective
   execution context. A fresh or expired Plan, a mismatched digest, or changed
   target, backend, or credential identity requires its own decision.
4. Apply rechecks those bindings and runs the saved plan. Job UID,
   operation, and terminal evidence must agree before reconciliation advances.

InfrastructureExecutionIdentity authorizes the cloud operation.
RuntimeTargetIdentity and TargetConnectionProfile select the Kubernetes
client. KPCP checks the target against its live `kube-system` namespace UID
and uses explicit per-target credentials. The target identity used for runtime
comes from verified discovery associated with Apply.

Each Environment owns a physical ServiceAccount, Role, and RoleBinding for
its Runner. Existing Class-mode stacks preserve the recorded identity after
ownership and permissions are validated. The finalizer holds the Runner
identity through the stack's deletion and recovery.

## Uncertain-mutation recovery

A missing or invalid terminal record keeps a mutation fenced. Recovery starts
with an operator request naming the original uncertain Apply UID. The
Controller verifies terminal Job ownership and performs fresh observation in
the same backend and workspace from the frozen source and inputs. A new
ChangeApproval binds both the recovery Plan and its observation.

The Runner checks state lineage, serial, digest, current cloud effects, and
the supported inventory. An already completed Destroy uses a separately
approved NoChange Plan. A changed identity, unsupported inventory, lost
lineage, or missing Job evidence leaves the fence and finalizers in place.
[Recovery workflow](deployment.md#recovery-of-an-uncertain-deletion)

## Runtime and Halter ownership

ResourceSet journals its owned resources before remote writes and records
their API incarnation, UID and owner. Creation is create-only. For an
existing owned resource the Controller can migrate its own managed fields
into server-side Apply with a resource-version precondition. A field owned
by another manager can still produce a conflict.

Halter reconciles `cache.halter.io/v1alpha1` ValkeyCluster workloads,
including slot placement, replication, rollout and storage. The deployment
pins upstream v0.0.50, the patched Operator image and a Valkey image digest. The compatibility patch
publishes `KPCPReady` for the current generation after topology, slots and
rollout settle. It checks the live role before replacing a replicated primary
and waits for a healthy handoff.
[Release inputs](../config/halter/release.json) ·
[Patch](../config/halter/readiness.patch) · [Upstream MIT license](../config/halter/LICENSE-upstream)

ResourceSet tracks the domain CR by UID. The Retain contract preserves
the application namespace, claims and volumes when the declaration is
pruned. Infrastructure Destroy waits for application finalization. The live
Rawfile expansion configuration and the full Halter design review are in
the [accepted release](release.md).

## API write boundaries

| Request | Effect |
| --- | --- |
| `POST /api/drafts` | Generates and validates typed intent for review |
| `POST /api/classes/validate` | Validates a Class using a Kubernetes dry run |
| Class and template create/delete | Records a versioned Class or an identified template |
| Environment create/update/delete | Writes PlatformEnvironment intent |
| `POST /api/terraform-runs/{namespace}/{name}/approve` | Records an exact ChangeApproval for the selected plan |
| Read routes | Return controller conditions, plan and timeline information |

The Console listens on loopback and validates the request host, origin
and write content type. Kubernetes authorization restricts the separate
Console ServiceAccount. Its permissions exclude Secrets, Job creation,
privileged subresources and approval changes after creation. A
model-generated draft is advisory and requires explicit submission.
Terraform execution remains a Controller responsibility.

## Code map

- [API types](../api/v1alpha1/) and [CRDs](../config/crd/bases/)
- [Reconcilers](../internal/controller/) and [runtime ownership](../internal/runtime/)
- [Runner](../cmd/terraform-runner/) and [Terraform contracts](../internal/terraform/)
- [Console API](../internal/console/) and [React UI](../web/)
- [Development and regression tests](development.md)
