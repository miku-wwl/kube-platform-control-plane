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

## Deploy KPCP Product v0.4.0

Use the product source tag and the published Linux amd64 images.
The product overlay installs the Controller and the Console
with its Go Platform API on the management cluster. The browser and API
share a single origin. The target cluster runs the pinned Halter operator
and Valkey. Supply two Kubernetes contexts, an external LocalStack endpoint,
and a target StorageClass. Follow the deployment guide to create the
installation settings and the first EnvironmentClass.
[Product release and acceptance assets](https://github.com/miku-wwl/kube-platform-control-plane/releases/tag/v0.4.0) ·
[Deployment guide](docs/deployment.md)

~~~sh
kubectl --context "$TARGET" apply --server-side -k config/halter
kubectl --context "$MANAGEMENT" apply --server-side -k config/overlays/product
kubectl --context "$MANAGEMENT" -n platform-system port-forward \
  --address=127.0.0.1 service/kpcp-console 8090:8090
~~~

Open [the Console](http://127.0.0.1:8090) on the machine running the
port-forward. This deployment supports one trusted local operator. The
port-forward uses the operator's Kubernetes credentials and the Console
uses a dedicated ServiceAccount for its bounded Kubernetes operations.

[Product image lock](config/product.lock.json) ·
[Runner and Halter source lock](config/images.lock.json) ·
[Architecture and API contracts](docs/architecture.md) ·
[Hosted integration workflow](.github/workflows/product-integration.yml) ·
[Release acceptance and known limitations](docs/release.md)

## Console V2

Console V2 was rebuilt from the full shadcn-admin source at
`0b401cae16ef309cf79a1fe1638f46c4778f06fa`. It uses React, TypeScript, Vite,
Tailwind, Radix UI and TanStack Router, Query and Table. Operators can browse
environments, draft intent, manage classes, approve an exact Terraform Plan,
and inspect fenced Recovery and Halter Valkey state.
[Pinned upstream source](https://github.com/satnaing/shadcn-admin/tree/0b401cae16ef309cf79a1fe1638f46c4778f06fa)

| Environment inventory | Exact Plan review |
| --- | --- |
| ![Console environment inventory dashboard](docs/images/console-dashboard.png) | ![Console Plan evidence and approval](docs/images/console-plan-review.png) |

The captures show the published Console in the hosted product acceptance.
The environment and Plan came from Kubernetes and Terraform. Use Node.js
24 and `pnpm --dir web install --frozen-lockfile` for local development.
[Hosted product acceptance](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/47258459273)
[Local setup, same-origin API and limits](docs/console.md) ·
[GitHub Actions CI](https://github.com/miku-wwl/kube-platform-control-plane/actions/workflows/ci.yml)

[Console V2 release](https://github.com/miku-wwl/kube-platform-control-plane/releases/tag/console/v2.0.0) ·
[Visual report with all 12 comparisons (PDF)](https://github.com/miku-wwl/kube-platform-control-plane/releases/download/console/v2.0.0/console-v2-visual-review.pdf) ·
[Full gallery and evidence (ZIP)](https://github.com/miku-wwl/kube-platform-control-plane/releases/download/console/v2.0.0/console-v2-visual-review.zip)

## Engineering acceptance

The tagged release passed Pre-2.6, Phase 2.6 Recovery, and Phase 3, with a
Core Freeze GO, independent review and final engineering GO. The accepted
lab used Docker Desktop and Kind, external LocalStack for the S3 lifecycle,
and Halter Valkey with OpenEBS Rawfile CSI for the stateful lane. The full
reports, original receipts, detailed evidence and historical E2E drivers
are in [`v0.3.0-engineering-accepted`](https://github.com/miku-wwl/kube-platform-control-plane/tree/v0.3.0-engineering-accepted).

`main` is the maintained product branch, with offline CI and a small,
explicitly Guard-admitted live smoke suite. Shared Console access, production AWS/EKS, cloud IAM and cross-host
storage recovery require separate validation.

[License](LICENSE)
