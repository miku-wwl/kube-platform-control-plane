# Kube Platform Control Plane

KPCP runs approved Terraform changes from Kubernetes. A Go Controller binds
an operator's decision to a saved Plan, its inputs and its execution identity.
A short-lived Runner executes that Plan. If the result is uncertain, the
Controller keeps the environment fenced while an operator reviews fresh state
and cloud observations.

A PlatformEnvironment can also compose Halter Valkey on a separate enrolled
Kubernetes API. The React and TypeScript console provides intent, approval and
evidence views.

```mermaid
flowchart LR
    Env[PlatformEnvironment] --> Stack[InfraStack]
    Stack --> Plan[Plan Runner Job]
    Plan --> Evidence[(Immutable evidence)]
    Evidence --> Approval[ChangeApproval]
    Approval --> Apply[Saved-plan Apply Runner Job]
    Apply --> Runtime[ResourceSet on enrolled target]
    Runtime --> Halter[Halter Valkey]
    Apply -->|Uncertain outcome| Recovery[Observe and plan recovery]
    Recovery --> Approval
```

- **Exact approval and immutable evidence.** The approval binds the Plan Run
  UID, artifact digests and execution context. Durable Job and terminal
  records support leader takeover.
- **Target and workspace isolation.** Each Environment owns its Runner
  identity and runtime objects. The Controller verifies the enrolled
  Kubernetes API incarnation before remote writes.
- **Fenced recovery and safe finalization.** Recovery verifies the original
  Job and current cloud effects, then requires a fresh approval. Runtime
  cleanup settles before Terraform Destroy.
- **Stateful applications.** KPCP owns the Halter declaration and observes
  current-generation readiness. Halter manages Valkey slots, replication,
  rollout and storage.

## Deploy

Use `kubectl` with Kustomize and Kubernetes credentials for the management
and target clusters. The manifests pin the Linux amd64 images by digest.

```sh
kubectl --context "$MANAGEMENT" apply --server-side -k config
kubectl --context "$TARGET" apply --server-side -k config/halter
```

For release `0.3.1`, see the
[image lock](config/images.lock.json) and the public GHCR packages.
The Controller and patched Halter are independently deployable. The Runner
release is held by dependency security findings. Terraform execution requires
an approved Runner pinned by digest.
[Controller](https://github.com/miku-wwl/kube-platform-control-plane/pkgs/container/kpcp-controller) ·
[Patched Halter](https://github.com/miku-wwl/kube-platform-control-plane/pkgs/container/kpcp-halter)

The [deployment guide](docs/deployment.md) covers external LocalStack,
target credentials, retained storage, and the EnvironmentClass. The
[development guide](docs/development.md) covers the optional Console and API,
local checks, and image releases.

[Architecture and API contracts](docs/architecture.md) ·
[Release acceptance and known limitations](docs/release.md)

## Engineering acceptance

The tagged release passed Pre-2.6, Phase 2.6 Recovery, and Phase 3, with a
Core Freeze GO, independent review and final engineering GO. The accepted
lab used Docker Desktop and Kind, external LocalStack for the S3 lifecycle,
and Halter Valkey with OpenEBS Rawfile CSI for the stateful lane. The full
reports, original receipts, detailed evidence and historical E2E drivers
are in [`v0.3.0-engineering-accepted`](https://github.com/miku-wwl/kube-platform-control-plane/tree/v0.3.0-engineering-accepted).

`main` is the maintained product branch, with offline CI and a small,
explicitly Guard-admitted live smoke suite. Production AWS/EKS, cloud IAM
and cross-host storage recovery require separate validation.

[License](LICENSE)
