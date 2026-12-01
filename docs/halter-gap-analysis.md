# Halter gap analysis

Reviewed upstream Git history and pinned source snapshots available on
2026-11-30 NZDT. Application experiments and remaining gaps are tracked in the
[final engineering acceptance report](KPCP-continuation-acceptance.md).

## Valkey Cluster Operator

Source `015921f26abe77fdb95ee78e5ea1bd452283f51f` at tag `v0.0.50`.
The operand is the published Halter Valkey 9.1.3 image pinned by OCI digest.
The operator is built from the exact tag with the project's compatibility
patch and upstream CRD/RBAC. The build records the archive revision, patch
hash and measured image digest. [Release inputs](../config/halter/release.json)
[Upstream tree](https://github.com/halter/valkey-cluster-operator/tree/015921f26abe77fdb95ee78e5ea1bd452283f51f)

| Upstream mechanism | KPCP decision |
| --- | --- |
| Domain CRD and StatefulSet ownership | Compose `cache.halter.io/v1alpha1` in an Environment-specific target namespace. KPCP tracks the CR UID. Halter owns workload reconciliation and Kubernetes owns child garbage collection. |
| Cluster members, shards and slots | Reuse discovery, CLUSTER MEET, dead-member handling and the upstream resharding planner. KPCP expresses desired counts and observes completion. |
| Replica shrink and failover | Keep the operator's primary transfer and safe shrink flow. The November change selects a retained replica before reducing a shard's StatefulSet. |
| Pod readiness, affinity and rolling updates | Reuse the replication-aware probe, required per-shard host anti-affinity, full Pod set check and one-at-a-time delete logic. The platform condition remains fenced until the primary/replica topology, slot distribution and required rollout are settled for the current generation. |
| Configuration and image identity | Reuse configuration drift repair, restart gating and version-aware managed defaults. The November fix preserves default configuration when the image uses a tag plus digest. |
| Storage and authentication | Reuse the operator's PVC templates, storage measurement/resize paths and domain authentication mechanics. The local class requires a Retain StorageClass. The test profile leaves password management to the domain operator and lab admission. |
| Tests | Review the upstream health, shrink, config, StatefulSet and Valkey parsing/resharding tests. KPCP's additional runtime checks are scoped to target identity, ownership and observed data. |

`ValkeyClusterStatus` exposes `conditions`, `cluster_nodes` and `storageSize`.
The upstream `Available` path does not populate `observedGeneration`.
`Available=True` can coexist with an update still rolling. The compatibility
patch publishes `KPCPReady` only after the reconciled UID and generation match
the current object and upstream health, slot and rollout checks complete.
It also handles omitted optional resource requirements exposed by the real
composition experiment. KPCP requires the exact current condition and periodically
refreshes it through ResourceSet. [CRD and status](https://github.com/halter/valkey-cluster-operator/blob/015921f26abe77fdb95ee78e5ea1bd452283f51f/api/v1alpha1/valkeycluster_types.go)
[Upstream reconcile](https://github.com/halter/valkey-cluster-operator/blob/015921f26abe77fdb95ee78e5ea1bd452283f51f/internal/controller/valkeycluster_controller.go)
[Compatibility patch](../config/halter/readiness.patch)

A StatefulSet ordinal can hold either replication role after failover. The
compatibility patch checks the selected Pod's live role after the cluster health
gate. When a replicated primary is next for replacement, Halter requests a
planned handoff to a live replica, waits for the next healthy reconciliation,
and checks the selected Pod's UID and resourceVersion at deletion.
[Valkey planned failover](https://valkey.io/commands/cluster-failover/)

Recent engineering changes support concrete decisions. The October complete
Pod-set gate avoids starting the next disruption while a replica is absent,
and a previously unreachable member can be re-met. Per-shard host anti-affinity
and replication sync checks complement StatefulSet readiness. The November
replica shrink and tag-plus-digest changes directly affect this composed runtime.
[Complete Pod-set and membership patch](https://github.com/halter/valkey-cluster-operator/commit/07d78aa97009435fb1b30d066076b4e208bf8efd)
[Replication and affinity patch](https://github.com/halter/valkey-cluster-operator/commit/c5f90cf49693333ed7baa12e2ef04603b2252a1b)
[Replica shrink](https://github.com/halter/valkey-cluster-operator/commit/c9e9a435bda96830c96631bad478246fcbe5bc47)
[Tag-plus-digest defaults](https://github.com/halter/valkey-cluster-operator/commit/8933c2b7fc3cc37ff7204b2bbe30910f9bde3cff)

Kind local-path retains the PVC/PV backing data inside the cluster's node
volumes. A node's container filesystem remains a single-host boundary.
Online disk expansion needs an actual expandable filesystem. The guarded
phase uses reviewed OpenEBS Local PV Rawfile v0.15.3 with an isolated ext4
pool, loop devices, and a Retain expansion StorageClass. The test writes
bounded bytes to one owned `/data` mount to cross Halter's threshold, confirms
the CSI capacity and filesystem size increase on the same Pod UID, and reads
the same Valkey keys again. Its live outcome belongs to the continuation
acceptance record. [CSI expansion contract](https://kubernetes-csi.github.io/docs/volume-expansion.html)
[OpenEBS Rawfile expansion](https://openebs.io/docs/main/user-guides/local-storage-user-guide/local-pv-rawfile/advanced-operations/rawfile-resize)

The upstream StatefulSet requires the Valkey metrics sidecar to become Ready.
The guarded image setup binds its template tag to the reviewed Linux amd64
manifest and verifies the container runtime resolves that exact image on every
target node. This keeps the documented egress rules active during cluster
initialization and restarts. [Pinned release](../config/halter/release.json)

## terraform-resource

Source `eca3c5e7aa3ff88914a85d9ee75cba826e18753c`. The repository models
Concourse `check/in/out` with Terraform execution, backend and legacy storage
variants, fixture-based tests, and workspace-specific Plan transport. Its August
commits propagate a configurable lock timeout and supply a 300-second default.
Recent pipelines isolate pull credentials and use Concourse ID tokens.
[Terraform action](https://github.com/halter/terraform-resource/blob/eca3c5e7aa3ff88914a85d9ee75cba826e18753c/src/terraform-resource/terraform/action.go)
[CLI implementation](https://github.com/halter/terraform-resource/blob/eca3c5e7aa3ff88914a85d9ee75cba826e18753c/src/terraform-resource/terraform/client.go)
[Lock timeout change](https://github.com/halter/terraform-resource/commit/79ebb2701311c2e696215844b8d40f562dadaa38)

- **Adopted** — fixed modules and CLI versions, workspace isolation, lock timing,
  typed Terraform input/output, persisted saved plans and state lineage/serial.
- **Strengthened** — Kubernetes run/job identity, immutable exact approval,
  artifact hashes, backend and credential freezing, and observation-based
  recovery with its own approval.
- **Decision** — the Concourse resource supports optional immediate Destroy
  after failed Apply, inline import, backend migration and workspace removal.
  KPCP requires explicit recovery and retention policy for those effects.
  The Concourse resource is a reference implementation with its own calling
  contract.
- **Further work** — extend the recovery inventory beyond S3, represent planned
  imports as individually reviewed actions, and audit claims when workspaces
  are retired. No Concourse integration claim is made.

## terraform-provider-kubepatch

Source `c3cbf0139475182129a28fa414fa8ce529fe982c`. The provider selects
JSON, merge or strategic patches against explicit resource endpoints.
Recent code adds a cluster-scoped CRD endpoint. `Read` records Terraform state
without observing drift, and `Delete` performs no reverse patch.
[Provider source](https://github.com/halter/terraform-provider-kubepatch/blob/c3cbf0139475182129a28fa414fa8ce529fe982c/internal/provider/patch_resource.go)
[Provider tests](https://github.com/halter/terraform-provider-kubepatch/blob/c3cbf0139475182129a28fa414fa8ce529fe982c/internal/provider/patch_resource_test.go)
[Cluster-scoped change](https://github.com/halter/terraform-provider-kubepatch/commit/769ba48adca0dfebc1f8a8fd4d1172c47ebb6bfa)

- **Adopted** — separate target API, namespace and resource identity, and
  narrow ownership of the desired Kubernetes fields.
- **Strengthened** — KPCP uses a dedicated field manager, SSA conflict
  detection, UID/runtime inventory, guarded creation, durable intent and
  UID/resourceVersion preconditions on prune.
- **Decision** — direct Kubernetes clients let ResourceSet reconcile drift
  and wait on finalizers independently of Terraform. Kubepatch remains
  appropriate for the reviewed Concourse workflow's one-shot patches.
- **Further work** — exercise narrower target RBAC, multi-CNI egress and stronger
  server-side ownership fencing across disconnected management replicas.
