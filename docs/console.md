# KPCP Console V2

The Console queries the existing Platform API and submits typed intent. It
covers environments, class configuration, plan review, exact approvals,
Recovery and Halter Valkey readiness. It defaults to English and stores
language and appearance preferences on the device.

## Run locally

Use Node.js 24 and the pnpm version in [web/package.json](../web/package.json).
Run the following commands from the repository root.

~~~sh
pnpm --dir web install --frozen-lockfile
go run ./cmd/platform-api
# In a separate terminal
pnpm --dir web dev
~~~

Open [the local Console](http://127.0.0.1:5173). Vite proxies the same-origin
`/api` path to the Go server at `127.0.0.1:8090`. Use the management kubeconfig
for an authorized lab and follow the [deployment guide](deployment.md).
Set `AI_PROVIDER=deterministic` for advisory drafts without an external
AI service.

~~~sh
pnpm --dir web exec playwright install chromium
pnpm --dir web typecheck
pnpm --dir web lint
pnpm --dir web test
pnpm --dir web build
pnpm --dir web preview
~~~

Vite preview exercises the built files and deep URL refresh locally. The
recommended class uses the repository image lock, release EnvironmentClass
example and Halter manifest. Replace the example target incarnation, mock
credential reference, artifact bucket and emulator routes with the lab
values described in the deployment guide.

For a static deployment, serve `web/dist` from the web root. Route `/api` to
the Go Platform API ahead of static route handling. Return `index.html` for
client routes without a corresponding file, including
`/environments/{namespace}/{name}/plan/{run}`. Keep the API and Console on
the same origin. Shared deployments need authentication and access control
at the gateway.

## API boundaries

- Environment creation requires a Ready EnvironmentClass and an existing
  namespace. AI drafts can populate the manual form. Creation is a separate
  action.
- Capacity updates send the environment UID, generation and desired node
  count. Deletion asks for the resource name and sends its UID.
- The Class specification is immutable. Copy a Class to create a new
  version. Saved templates can be reused to populate new Class forms.
- Approval records six exact Plan fields. The UI re-reads the Environment
  and Plan before submitting the binding. The controller decides whether the
  matching saved Plan may proceed.
- Recovery and Halter views report current API evidence. Job UIDs, state
  lineage and serial, primary roles, Pods, PVCs and slots are outside that
  read model. Valkey configuration is available at environment creation.
  Environment updates change node count.

[Platform API write boundaries](architecture.md#api-write-boundaries)

## Source

`src/routes` holds the TanStack Router definitions, `src/features` holds
product pages, and `src/domain` holds API, release and form contracts. The
shell, providers, shadcn/ui components, design tokens and table controls come
from [shadcn-admin](https://github.com/satnaing/shadcn-admin/tree/0b401cae16ef309cf79a1fe1638f46c4778f06fa).
The original MIT terms are included in the
[frontend notices](../web/THIRD_PARTY_NOTICES.md).

## Console release and acceptance

Console V2's browser acceptance covers the Go HTTP API on an isolated,
in-memory Kubernetes fixture. The cases cover the six approval fields,
changed and expired plans, resource identity checks, Class and template
management, and the production SPA fallback. Loading and outage states
use explicit browser mocks. The Console release includes the 94/100
visual assessment, 12 paired images and machine-readable evidence.

The historical Pre-2.6, Phase 2.6 and Phase 3 results and the released
v0.3.4 container identity are tracked separately. Console V2 republishes
the client and its own acceptance evidence. GitHub Actions records CI
for each source commit.
[Console V2 release](https://github.com/miku-wwl/kube-platform-control-plane/releases/tag/console/v2.0.0) ·
[Engineering and container acceptance](release.md) ·
[GitHub Actions CI](https://github.com/miku-wwl/kube-platform-control-plane/actions/workflows/ci.yml)
