# Kube Platform Control Plane

KPCP runs approved Terraform changes from Kubernetes. A Controller binds an
operator's decision to an immutable plan. A short-lived Runner executes that
plan with the approved source, inputs, credentials, backend, and target. If a
mutation's result is uncertain, KPCP keeps the environment fenced until it can
reconcile state and observable cloud effects.

The Go control plane and React/TypeScript console run against supplied
Kubernetes APIs. The accepted lab uses Docker Desktop, Kind, and externally
managed LocalStack. The stateful lane composes Halter Valkey with OpenEBS
Rawfile CSI.

## How it works

```mermaid
flowchart LR
    Env[PlatformEnvironment] --> Stack[InfraStack]
    Stack --> Plan[Plan Runner Job]
    Plan --> Evidence[(Immutable evidence)]
    Evidence --> Approval[ChangeApproval]
    Approval --> Apply[Saved-plan Apply Runner Job]
    Apply --> Runtime[ResourceSet on enrolled target]
    Runtime --> Halter[Halter Valkey and CSI]
    Apply -->|Uncertain outcome| Recovery[Observe and plan recovery]
    Recovery --> Approval
```

- **Exact approval and immutable evidence.** A ChangeApproval binds the Plan
  Run UID, artifact digests, and execution context. Job UIDs and durable
  terminal records let a replacement Controller reconstruct what ran.
- **Target and workspace isolation.** The live Kubernetes API incarnation
  and explicit credentials select the target. Each Environment owns its
  Runner identity, runtime objects, and Terraform workspace.
- **Fenced recovery and safe finalization.** The Controller rechecks the
  original Run and Job before issuing a fresh recovery Plan for tracked S3
  infrastructure. Application cleanup settles before Terraform Destroy.
- **Stateful applications.** KPCP owns the Halter declaration and observes
  current-generation readiness. Halter owns slots, replication, rollout,
  and workload storage.

[Architecture and API contracts](docs/architecture.md) ·
[Recovery workflow](docs/deployment.md#recovery-of-an-uncertain-deletion) ·
[Halter integration](docs/halter-gap-analysis.md)

## Quick start

Use the Go version in [go.mod](go.mod), Node.js with npm, and Python 3.
With Make installed, the usual checks are:

```sh
npm --prefix web ci
make build
make test
make lint
```

[Development](docs/development.md#local-checks) lists equivalent commands and
the console setup. [Deployment](docs/deployment.md) covers a supplied
management API, target registry, backend, and immutable images. Run Core,
Recovery, or Halter through the [same guarded E2E launcher](docs/development.md#guarded-e2e).

## Acceptance

Pre-2.6, Phase 2.6 Recovery, and Phase 3 passed on the tagged release. Core
Freeze and final engineering acceptance were GO, with an independent review.
The tag contains the full implementation, evidence, and original test records.
[Acceptance and scope](docs/release.md) · [Acceptance summary](docs/acceptance.json) ·
[Accepted release on GitHub](https://github.com/miku-wwl/kube-platform-control-plane/tree/v0.3.0-engineering-accepted)

The live evidence covers the reviewed S3 lifecycle on LocalStack and a
single-host Kind/Rawfile topology. Production AWS/EKS, cloud IAM, and
cross-host storage recovery require their own validation.
[Known limitations](docs/release.md#known-limitations) · [License](LICENSE)
