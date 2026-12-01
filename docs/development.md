# Local development and verification

Run KPCP against dedicated Kind clusters and an externally managed LocalStack
gateway. The controllers use Kubernetes APIs, immutable OCI references and
explicit execution and target profiles. [Architecture](architecture.md)

## Prepare supplied dependencies

The tested workstation uses Docker Desktop in Linux-container mode, Kind with
the v1.36.4 node image, kubectl, Go, Git, Terraform CLI and Node.js. Use separate
kubeconfig files for the management and target APIs. Populate a private merged
kubeconfig for host tools and another for the Controller Pods from
`kind get kubeconfig --internal`. The internal configuration retains each API's
CA and uses the Kind node names.

The Windows host uses `http://127.0.0.1:4566`. The Kind node and Pod use
`http://host.docker.internal:4566` on the tested Docker Desktop installation.
Probe the configured route in the same execution network on other platforms.
Use the existing LocalStack health endpoint for read-only discovery and keep
a private record of the gateway container ID, start time and restart count.

```powershell
$node = 'kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed'
kind create cluster --name kpcp-dev --image $node --kubeconfig ./management.private.yaml
kind create cluster --name kpcp-valkey --image $node --config config/kind/halter-target.yaml --kubeconfig ./target.private.yaml
./scripts/build-kind-images.ps1 -Cluster kpcp-dev -WorkDirectory ./tmp/images
./scripts/install-halter-kind.ps1 -Cluster kpcp-valkey -Kubeconfig ./target.private.yaml -WorkDirectory ./tmp/halter -InstallRetainedLocalStorage
```

Keep kubeconfigs and application credentials outside source control. The Halter
installer applies the pinned CRD, RBAC and controller to the named target.
The optional local StorageClass uses the Kind local-path provisioner with a
Retain reclaim policy.

## Reproduce the guarded acceptance

Run from a clean release checkout with PowerShell 7.2+, Docker Desktop in Linux
container mode, Kind, kubectl, Git, Go, Helm, and Terraform 1.14.0. Use a
dedicated Windows workstation with enough memory and disk for the selected
topology. This Windows adapter expects Docker's VHDX and the LocalStack state
bind on D:. Start with an existing licensed, persistent LocalStack runtime named
`localstack-main` on the `desktop-linux` context with port 4566 bound to host
loopback. LocalStack readiness and license are prerequisites supplied by its
operator. [Deployment and recovery](deployment.md)

Use a private working directory outside the checkout. Copy the bundled
[Guard and Pod route probe](../scripts/guarded-e2e/infrastructure/) once to the
chosen private Guard directory. Put a `host-profile.local.json` in that
directory using [the template](../scripts/guarded-e2e/infrastructure/host-profile.example.json).
Set the two storage paths to the Docker Desktop data root and the existing
LocalStack state bind. List any Kind cluster names that must be protected.
Use the same Guard directory for every lane on that host so the lease and
receipts remain shared. The original acceptance used the installed workstation
Guard. The bundled copy uses a per-host profile, keeps the same budget floors,
and blocks admission while unrelated Kind nodes run.

Prepare the tools and dependencies before starting the offline build stages.
Keep the fixture, cache, and generated artifacts under the selected private
directory.

```powershell
$lab = '<absolute private lab directory>'
$infra = Join-Path $lab 'guard-infra'
$mirror = Join-Path $lab 'provider-mirror'
$fixture = ./scripts/prepare-acceptance-fixture.ps1 -Destination (Join-Path $lab 'fixture') | ConvertFrom-Json
go mod download
go -C (Join-Path $infra 'pod-probe') mod download
terraform -chdir=config/terraform/localstack-bootstrap providers mirror -platform=windows_amd64 $mirror
```

The fixture builder uses the locked basic module, adds one test bucket on a
partial-mutation branch, and creates a distinct alternate revision of the same
basic tree. Its three new commit IDs identify the reproduction run. The
release attestation preserves the Git identity of the original fixture.

```powershell
$acceptance = @{
    FixtureRepository = $fixture.FixtureRepository
    SourceRevision = $fixture.SourceRevision
    PartialRevision = $fixture.PartialRevision
    AlternateRevision = $fixture.AlternateRevision
    ProviderMirror = $mirror
    InfrastructureDirectory = $infra
}
$recovery = Join-Path $lab 'recovery'
$core = Join-Path $lab 'core'
./scripts/run-guarded-kind-e2e.ps1 @acceptance -Lane Recovery -RunDirectory $recovery
./scripts/run-guarded-kind-e2e.ps1 @acceptance -Lane Core -RunDirectory $core -CompletedRecoveryRun $recovery
```

Run each lane after the preceding Guard reports completion. The launcher
takes a lease for each lane, creates dedicated Kind identities, and binds the
target API routes, Git fixture, Controller and Runner manifests. The recovery
and Core lanes each use two Kind control-plane nodes. All fixture Terraform
uses the mirrored provider and the externally managed gateway.
Guarded jobs inherit the host's loopback deny proxy. Kubernetes Pod routes use an
IPv4-only Kind cluster and a default-deny forwarding chain for the experiment
Pod subnet. The chain permits the exact private Kubernetes API routes, local
Pod network and emulator gateway. A reserved-address request from the real
fixture Pod must increment the deny counter before a run is admitted. The
boundary covers ordinary non-host-network Pods on the owned test nodes.

Run `Recovery` for the four failure scenarios, Runner isolation and the
convergence race. Use `Core` for the native lock contract and the complete A–F
suite. After the same build completes Core Freeze, use the pinned local Halter
Git checkout and OpenEBS Rawfile v0.15.3 Helm chart for `Halter`. Verify the chart
against the digest in the CSI installer before the guarded run.
[Halter revision](../config/halter/release.json) · [Chart installer](../scripts/guarded-e2e/Install-Rawfile.ps1)

```powershell
$halter = Join-Path $lab 'halter-upstream'
git clone --branch v0.0.50 https://github.com/halter/valkey-cluster-operator.git $halter
helm pull rawfile-localpv --repo https://openebs.github.io/rawfile-localpv --version 0.15.3 --destination $lab
$chart = Join-Path $lab 'rawfile-localpv-0.15.3.tgz'
./scripts/run-guarded-kind-e2e.ps1 @acceptance -Lane Halter -RunDirectory (Join-Path $lab 'halter') `
    -CompletedCoreRun $core -HalterSourceRepository $halter -RawfileChart $chart
```

Halter uses one management control plane and one target control plane with
three workers. After full admission, the Guard imports the reviewed Linux
amd64 manifests, makes the bounded Rawfile loop device paths available to the
test workers and installs the CSI driver and Halter operator. The test observes
the mounted filesystem and PVCs across expansion and node loss.

Every launched Guard writes its own admission, monitoring and lease receipts.
The run folder holds the exact source and image identities, test receipts and
bootstrap state. The acceptance driver checks its Guard stop request before
each new test mutation. The stage verifies Job, Runner Pod and Controller
quiescence before acknowledging a cooperative stop. After an abnormal exit,
reconcile the lease, Kubernetes Jobs, Terraform state and actual cloud
effects before taking further action. A completed bootstrap with zero business
objects can be re-admitted by its exact cluster UIDs.

## Run the local console

Point the standard `KUBECONFIG` environment variable at a private management
kubeconfig whose current context is the supplied management cluster. Keep the
unauthenticated API and the Vite proxy on loopback. Run these in separate
terminals after the API server and platform CRDs are available.

```powershell
$env:AI_PROVIDER = 'deterministic'
go run ./cmd/platform-api
```

```powershell
npm --prefix web ci
npm --prefix web run dev
```

The console lists environments, shows plan and approval state, and submits
typed intents. It uses explicit human submission and an independently verified
ChangeApproval for execution. The API can use advisory model providers with
backend-only credentials in opt-in configurations.
[API write boundaries](architecture.md#api-write-boundaries)

## Test matrix

The guarded static stage enumerates project Go packages from tracked
and unignored Go source paths. Run the same source directories from the
repository root for a local check.

```powershell
$packages = @('./api/...','./cmd/...','./e2e','./internal/...','./test/tools/...')
go test -count=1 @packages
go test -race @packages
go vet @packages
go build './api/...' './cmd/...' './internal/...' './test/tools/...'
npm --prefix web ci
npm --prefix web test
npm --prefix web run typecheck
npm --prefix web run build
terraform fmt -check -recursive
python scripts/check_markdown_links.py
python scripts/verify_release_evidence.py
```

The opt-in S3 integration verifies STS identity, conditional artifact writes
and native Terraform lock contention across isolated workspaces. It creates
the test bucket through the bootstrap Terraform module and destroys it after
passing. Set `KPCP_TEST_STORAGE_DIR` to a private absolute path on a drive with
space for Terraform's provider extraction and ephemeral files. Failed runs retain
bootstrap files, state and their provider cache for inspection. Successful cleanup
keeps the Terraform state and contract and removes the fixture's provider cache.
Run the baseline, recovery and application lanes sequentially with the Guard
holding each lease through its cleanup boundary.

```powershell
$env:KPCP_TEST_LOCALSTACK_ENDPOINT = 'http://127.0.0.1:4566'
go test ./internal/artifacts -run '^TestLocalStackIntegration$' -v -count=1 -timeout 8m
```

For the installed lanes set `KPCP_E2E_CONFIG` to an absolute file with
`Kubeconfig`, `Context`, `ControllerImage`, `ControllerKubeconfig`,
`RunnerImage`, `HostEndpoint`, `PodEndpoint`, `SourceURL`,
`SourceRevision`, and optionally `SourcePath` and `SecondContext`.
Controller/Runner contents are bound by the OCI manifest digests returned from
the build script. The Git source must serve the complete fixed Terraform module
over HTTP(S), pinned to a full commit. The project fixture at
`test/fixtures/terraform/aws-compatible-basic` works with the corresponding
`SourcePath`. A dedicated management API with no other KPCP environments is
required. A second target must have a different kube-system UID and credentials.
Use `KPCP_E2E_EVIDENCE_DIR` for private receipts and logs.

```powershell
go test ./e2e -run '^TestLifecycle$' -v -count=1 -timeout 44m
```

The optional recovery lane uses `KPCP_RECOVERY_ONLY=1` with the
`TestLifecycle/FinalSafety` selector. Set the fixture config's
`TransportScopeFile` and `FinalSafetyFaultFile` to new absolute paths and use
the relay on the Pod-facing endpoint. The relay permits only the run's bucket
namespace and STS caller identity. Supply `FinalSafetyPartialRevision` with a
committed full module that also contains the existing
[partial-mutation fixture](../test/fixtures/terraform/aws-compatible-partial/extra.tf).
The test runs partial Apply/Destroy and terminal loss against the external
gateway. A failed run keeps its evidence and ownership boundaries.

```powershell
go run ./test/tools/localstack-fault --listen 127.0.0.1:14566 --scope-file <scope-path> --fault-file <fault-path>
```

The `KPCP_HALTER_ONLY=1` lane uses the `TestLifecycle/HalterComposition`
selector with an independent `SecondContext` where the pinned Operator and
`kpcp-local-retain` StorageClass are installed. It exercises application data,
shard and replica counts, Pod recovery, rolling resources, configuration and
normal deletion. The reports record each experiment's observed result.
