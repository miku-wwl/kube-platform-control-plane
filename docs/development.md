# Development

Use Go matching [go.mod](../go.mod), Node.js and npm, and Python 3. The
guarded Windows lab also needs PowerShell 7.2+, Docker Desktop, Kind,
kubectl, Git, Helm, and Terraform 1.14.0.

## Local checks

Run from a clean checkout. Go's package wildcard can include Go files in
untracked scratch directories.

```sh
go test ./... -count=1
go test -race ./...
go vet ./...
go build ./...
npm --prefix web ci
npm --prefix web test
npm --prefix web run typecheck
npm --prefix web run build
terraform fmt -check -recursive config/terraform
terraform fmt -check -recursive test/fixtures/terraform
python scripts/check_markdown_links.py
python scripts/verify_release_evidence.py
```

In a checkout missing tags, fetch the accepted tag with
`git fetch origin tag v0.3.0-engineering-accepted`. The evidence verifier
validates the compact summary against the tag. `--check-source` also checks
the current Git revision against the frozen inputs and Halter patch.
Terraform validation uses `init -backend=false -input=false -lockfile=readonly`
and `validate` in the bootstrap and basic fixture modules.

The local console uses the supplied management kubeconfig and its active
context. For example, in separate PowerShell terminals:

```powershell
$env:AI_PROVIDER = 'deterministic'
go run ./cmd/platform-api
```

```powershell
npm --prefix web run dev
```

The API binds to `127.0.0.1:8090` and Vite to `127.0.0.1:5173`.
[API write boundaries](architecture.md#api-write-boundaries)

## Guarded E2E

Supply an existing licensed LocalStack on `127.0.0.1:4566`, named
`localstack-main` in the `desktop-linux` Docker context, with persistent
storage. The Windows Guard profile expects the Docker data root and the
LocalStack state bind on D:. The Guard checks capacity before bootstrapping
and before mutation, and requires unrelated Kind nodes to be settled.

Choose a private lab directory. Use the installed Guard or make one private
copy of the [bundled Guard and route probe](../scripts/guarded-e2e/infrastructure/).
Configure the D: paths and protected Kind cluster names using the
[host profile template](../scripts/guarded-e2e/infrastructure/host-profile.example.json).
Use the same Guard directory across lanes so they share a lease. Prewarm
dependencies before entering the guarded stages. The launcher records receipts
and a transcript in each private run directory.

```powershell
$lab = '<absolute private lab directory>'
$infra = Join-Path $lab 'guard-infra'
$mirror = Join-Path $lab 'provider-mirror'
$fixture = ./scripts/prepare-acceptance-fixture.ps1 -Destination (Join-Path $lab 'fixture') | ConvertFrom-Json
go mod download
go -C (Join-Path $infra 'pod-probe') mod download
npm --prefix web ci
terraform -chdir=config/terraform/localstack-bootstrap providers mirror -platform=windows_amd64 $mirror

$acceptance = @{
    FixtureRepository = $fixture.FixtureRepository
    SourceRevision = $fixture.SourceRevision
    PartialRevision = $fixture.PartialRevision
    AlternateRevision = $fixture.AlternateRevision
    ProviderMirror = $mirror
    InfrastructureDirectory = $infra
}
$core = Join-Path $lab 'core'
./scripts/run-guarded-kind-e2e.ps1 @acceptance -Lane Core -RunDirectory $core
```

| Lane | Live contracts |
| --- | --- |
| Core | Native S3 lock, Plan/Apply/Destroy, update/NoChange, approvals, artifact tamper cases, cluster/workspace isolation, takeover, fail-closed startup and runtime field ownership, and the full Recovery cases |
| Recovery | Focused E04/E05/F01/F02-F03 fault injection, saved recovery Plan and approval, concurrent approval, leader takeover, and convergence/deletion race |
| Halter | Independent application and volume isolation, real CSI resize, scaling, Pod/worker failover, rolling health, drift repair, retained-volume cleanup, and linked Terraform Destroy recovery |

Select `-Lane Recovery` with a new run directory for a focused regression.
Core always exercises these cases on its own fresh fixture. Each lane owns
its Kind identities and its LocalStack resources. Raw receipts and
kubeconfigs belong in the private run directory.

After the matching Core build completes, prepare the pinned Halter source
and Rawfile chart. The launcher requires the completed Core transcript,
coverage, static checks, startup and ownership receipts, and cleanup.
It verifies that the Halter lane uses the same build identities.

```powershell
$halter = Join-Path $lab 'halter-upstream'
git clone --branch v0.0.50 https://github.com/halter/valkey-cluster-operator.git $halter
go -C $halter mod download
helm pull rawfile-localpv --repo https://openebs.github.io/rawfile-localpv --version 0.15.3 --destination $lab
$chart = Join-Path $lab 'rawfile-localpv-0.15.3.tgz'
./scripts/run-guarded-kind-e2e.ps1 @acceptance -Lane Halter -RunDirectory (Join-Path $lab 'halter') `
    -CompletedCoreRun $core -HalterSourceRepository $halter -RawfileChart $chart
```

After a stopped or failed run, reconcile its Guard lease, owned Kubernetes
workloads, Terraform state, and cloud effects before taking further action.
The fresh-run launcher requires a new directory. Keep the complete tagged
release for reproducing its historical checkpoints.
[Deployment and recovery](deployment.md) · [Accepted release](release.md)
