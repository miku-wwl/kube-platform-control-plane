# KPCP Console V2

The Console queries the existing Platform API and submits typed intent. It
covers environments, class configuration, plan review, exact approvals,
Recovery and Halter Valkey readiness. It defaults to English and stores
language and appearance preferences on the device.

## Product access

The Console image serves the React production build and the Go API on
the same loopback listener. The server falls back to the SPA for client
routes such as `/environments/{namespace}/{name}/plan/{run}`. API and asset
routes keep their own response semantics. The product serves fonts locally
and uses deterministic drafting.

The trusted operator accesses the pod through a loopback-only
Kubernetes port-forward. The server checks the loopback host and origin
and requires JSON for intent writes. Kubernetes grants the Console
ServiceAccount only the operations described below. The application
supports one local trusted operator. Shared console access, session
authentication and multi-user authorization have no supported deployment
profile. The sidebar release shortcut opens the v0.3.4 backend record.
The product lock records the deployed Console and Controller versions.
[Product deployment](deployment.md#start-the-local-console) ·
[Product pins](../config/product.lock.json)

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

Run the [frontend checks in the development guide](development.md#local-checks).
After building, run `pnpm --dir web preview`.

Vite preview exercises the built files and deep URL refresh locally. The
recommended class uses the repository image lock, release EnvironmentClass
example and Halter manifest. Replace the example target incarnation, mock
credential reference, artifact bucket and emulator routes with the lab
values described in the deployment guide.

For production-style local development, set `PCP_WEB_ROOT` to the
built `web/dist` directory. The same Go handler then serves the SPA and API
at `127.0.0.1:8090`. Leave this variable unset when using the Vite proxy.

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

The Console V2 release preserves the browser results, source reuse review,
visual comparisons and API receipts for its tagged commit. The browser run
used the existing Go handlers with an isolated, in-memory Kubernetes
fixture. [Backend and container acceptance](release.md) records the separate
live infrastructure tests.

[Console V2 release](https://github.com/miku-wwl/kube-platform-control-plane/releases/tag/console/v2.0.0) ·
[GitHub Actions CI](https://github.com/miku-wwl/kube-platform-control-plane/actions/workflows/ci.yml)
