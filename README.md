# Kube Platform Control Plane

KPCP runs approved Terraform changes from Kubernetes. An operator reviews one immutable plan,
and a short-lived Runner executes that saved plan with the same source, inputs, credentials,
backend, and target. When the outcome of a mutation is uncertain, KPCP preserves the
environment and gathers fresh evidence before it accepts another approval.

The project uses Go, Kubernetes, Terraform, and a React/TypeScript console. The accepted
development environment uses Docker Desktop, Kind, and an existing external LocalStack
gateway. For stateful workloads, KPCP composes the Halter Valkey Cluster Operator with
OpenEBS Rawfile CSI.

## Engineering status

| Gate | Result | Verification |
| --- | --- | --- |
| Pre-2.6 | **PASS** | Exact approval, immutable receipts, isolation across targets and workspaces, update, and destroy |
| Phase 2.6 Recovery | **PASS** | Four executed Apply and Destroy recovery chains with controller takeover |
| Core Control Plane Freeze | **GO** | Frozen source and measured Controller/Runner OCI identities |
| Phase 3 Halter composition | **PASS** | Live Valkey lifecycle, scaling, failover, rolling update, drift repair, CSI expansion, and cleanup |
| Independent review and final acceptance | **VERIFIED / GO** | Source, test identities, recovery terminals, and cleanup receipts cross-checked |

The detailed report includes the 30-item matrix, the original Phase 3 callback failure,
and its successful guarded rerun on the same retired fixture.
[Engineering release](docs/release.md) ·
[Full acceptance report](docs/KPCP-continuation-acceptance.md) ·
[Machine-readable evidence](docs/KPCP-continuation-evidence.json)

## How it works

```mermaid
flowchart LR
    User[Operator or Console] --> Env[PlatformEnvironment]
    Env --> Class[EnvironmentClass and target binding]
    Class --> Stack[InfraStack controller]
    Stack --> Plan[Plan Runner Job]
    Plan --> Evidence[(Plan and terminal evidence)]
    User --> Approval[ChangeApproval]
    Evidence --> Approval
    Approval --> Apply[Saved-plan Apply Runner Job]
    Apply --> State[(Terraform workspace state)]
    Apply --> Runtime[ResourceSet on the enrolled target]
    Runtime --> Halter[Halter Operator]
    Halter --> Valkey[Valkey cluster and CSI volumes]
    Apply -->|Uncertain outcome| Recovery[Observe and prepare recovery plan]
    Recovery --> Approval
```

- **Exact approval.** A ChangeApproval binds the Plan Run UID, digest, report, and effective
  execution context. The Runner executes the saved plan after rechecking those bindings.
- **Immutable evidence.** Source bundles, plan artifacts, terminal records, and Job UIDs let
  restarted controllers establish what ran and whether it settled.
- **Recovery and ownership.** A mutation fence holds the finalizer while the controller
  reconciles state and observable cloud effects. A new recovery plan and separate approval
  govern deletion in the reviewed S3 module.
- **Target isolation.** Targets are bound to the Kubernetes API incarnation and credentials.
  Independent namespaces, workspaces, and Runner identities keep one environment's
  reconciliation and finalization from changing its neighbors.
- **Stateful lifecycle.** ResourceSet owns the application declaration. Halter owns the
  Valkey cluster, slots, replication, and rollout. KPCP uses current-generation readiness
  and observes Retain storage before starting infrastructure teardown.

[Architecture and invariants](docs/architecture.md) ·
[API and controller contracts](docs/architecture.md#api-write-boundaries) ·
[Halter gap analysis](docs/halter-gap-analysis.md)

## Quick start

Use Go matching [go.mod](go.mod), Node.js and npm for [the console](web/), Terraform 1.14.0
for the locked fixture checks, and Python 3 for documentation and evidence verification.
From a clean checkout:

```sh
go test ./... -count=1
go vet ./...
go build ./...
npm --prefix web ci
npm --prefix web test
npm --prefix web run typecheck
npm --prefix web run build
terraform fmt -check -recursive
python scripts/check_markdown_links.py
python scripts/verify_release_evidence.py
```

For a live installation, supply a management API, enrolled target API, a pinned Git module,
OCI images, and an operator-managed LocalStack endpoint. Deployment tooling can build
images for dedicated Kind clusters. The LocalStack operator owns the emulator and its data.
[Development and testing](docs/development.md) · [Deployment](docs/deployment.md) ·
[Guarded reproduction](docs/development.md#reproduce-the-guarded-acceptance)

The console uses a loopback API and Vite development server. Set the management kubeconfig
and context as described in the development guide.

```sh
go run ./cmd/platform-api
npm --prefix web run dev
```

## Scope and history

Acceptance covers the local Kind topology and the reviewed Terraform S3 lifecycle through
external LocalStack. The Halter worker and CSI experiments share one physical failure
domain. Production AWS/EKS, cloud IAM and cross-host storage availability require their own
validation. Default [GitHub Actions CI](.github/workflows/ci.yml) runs static and unit checks.
The guarded live lanes run separately.

The earlier Podman, Minikube, and MiniStack experiments, including the original Phase 2.5
F04 chains, remain available as dated engineering records.
[Known limitations and history](docs/release.md#known-limitations) · [License](LICENSE)
