# Development

Use the Go version in [go.mod](../go.mod), Node.js 24 with the pnpm version in [web/package.json](../web/package.json), Python 3 and
Terraform 1.17.2. Run the checks from a clean checkout so Go's package
wildcard covers repository packages.

## Local checks

```sh
go test ./... -count=1
go test -race ./...
go vet ./...
go build ./...
pnpm --dir web install --frozen-lockfile
pnpm --dir web exec playwright install chromium
pnpm --dir web typecheck
pnpm --dir web lint
pnpm --dir web test
pnpm --dir web build
terraform fmt -check -recursive
python scripts/check_markdown_links.py
```

For each of the [bootstrap](../config/terraform/localstack-bootstrap/) and
[S3 fixture](../test/fixtures/terraform/aws-compatible-basic/) modules, run
`terraform init -backend=false -input=false -lockfile=readonly` and
`terraform validate` in that directory. CRDs and Go deep copies are generated
from [`api/v1alpha1`](../api/v1alpha1/) with controller-gen v0.16.5.

Follow the [Console guide](console.md#run-locally) to run the loopback API,
Vite and the production preview.

## Container release

The [image workflow](../.github/workflows/container-images.yml) builds
Linux amd64 images for relevant pull requests and for manual verification.
SemVer release builds use an annotated `images/vMAJOR.MINOR.PATCH` source
tag for the backend or an `images/console-vMAJOR.MINOR.PATCH` or
`images/controller-vMAJOR.MINOR.PATCH` source tag for one component,
on a commit reachable from `main`. The workflow publishes the exact
tested image with the SemVer and full commit tags. It checks for existing
tags before pushing and attaches signed provenance and an SPDX SBOM.
Grype blocks Critical findings. Review the remaining severity levels in
the retained scan artifacts.

The [release inputs](../config/halter/release.json) identify the upstream
commit, compatibility patch, reviewed exporter and original Valkey
operand. The build also verifies the Go security dependency patch and
regenerates the checked-in deployment bundle from upstream.

Use the observed published digests to update the image lock, deployment and
EnvironmentClass. Run [Declarative deployment](../.github/workflows/deployment.yml)
on the pinned manifests before tagging the deployable version. That workflow
renders the three configurations, pulls the images anonymously and tests
them against separate temporary Kubernetes APIs on a GitHub-hosted runner.
GHCR initially makes new packages private. Package owners set
public visibility once, then verify anonymous access.
[GitHub package visibility](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility#configuring-visibility-of-packages-for-your-personal-account)

The Runner keeps an unpacked AWS 6.74.0 filesystem mirror. Build verification
checks the upstream archive against the committed lockfile. The offline
nonroot smoke checks that Terraform 1.17.2 links the read-only mirror into
each workspace and loads the provider with the lockfile held read-only.
A separate check generates a harmless Terraform 1.14.0 Plan and verifies
that the current CLI rejects applying it. The
[Runner release contracts workflow](../.github/workflows/runner-contract.yml)
uses an isolated hosted Kubernetes API and external LocalStack to verify
the new Runner against the original four Recovery chains. It downloads
the pinned test assertions from the historical tag and emits only a
sanitized receipt. The fixture restricts egress to its Git, emulator and
Kubernetes API routes. Maintainers can dispatch it from `main` with
`gh workflow run runner-contract.yml --ref main`.

## Reproduce the product lifecycle

Maintainers can run the browser lifecycle on the repository's hosted
runner. It anonymously pulls the pinned images and verifies signed
provenance and SBOM before starting a disposable management cluster,
target cluster and external LocalStack. The browser works against the
published Console and the real API. Tests check admission, exact
approval, ownership, stateful data-plane I/O, update, Recovery and
independent Destroy. The job uploads only sanitized receipts and
browser PNG captures. View run details and the commit under test.
[Hosted integration workflow](../.github/workflows/product-integration.yml)

~~~sh
gh workflow run product-integration.yml --ref main
gh run list --workflow product-integration.yml --limit 1
gh run watch "$RUN_ID" --exit-status
gh run download "$RUN_ID" --name product-acceptance
~~~

## Regression coverage

| Path | Coverage |
| --- | --- |
| [Controller](../internal/controller/) and [Runner](../cmd/terraform-runner/) | Exact approval and deduplication, Job and evidence identity, durable Recovery fence and finalizers, rejection of mismatched state or unsupported recovery effects |
| [Target, runtime and Terraform](../internal/) | Target identity verification, ownership and readiness, and saved-plan execution |
| [Live smoke](../e2e/) | Real S3 Plan/Apply/Destroy, rejection of a wrong plan digest, optional Halter readiness and pruning, and Kubernetes server-side apply ownership |
| [LocalStack integration](../internal/artifacts/localstack_test.go) | STS, artifact immutability and native state locking when explicitly enabled in an admitted lab |

## Guarded smoke

Use an already deployed, disposable Kind lab and its installed external
Infrastructure Guard. Supply the Guard's verified kubeconfig, probe and
LocalStack routes, and plan the host and storage budget for the selected
workload. Prepare the management and optional separate target with the
[deployment guide](deployment.md). For the lifecycle smoke, allocate a
private `kpcp-smoke-*` namespace for the backend ConfigMap and mock
credential Secret and an unused, manual-approval EnvironmentClass. Use the
[pinned fixture module](../test/fixtures/terraform/aws-compatible-basic/),
a fresh `kpcp-smoke-*` S3 bucket input, and the verified emulator routes.
Use `http://127.0.0.1:4566` for the host. The Pod endpoint uses the
deployment's emulator DNS name. Both the base name and its
`000000000000`-prefixed alias must resolve to LocalStack for Provider 6.
A Halter Class also needs the admitted second context and its live
`kube-system` UID in `spec.target.incarnationID`.

In the private E2E configuration accepted by the Guard, set `Kubeconfig`
(absolute path), `Context`, `HostEndpoint`, `PodEndpoint`, `SmokeNamespace`
and `SmokeClass`. Set `SecondContext` for Halter and for the field ownership
check. Use the same namespace and Class names as the prepared fixture.

Use the installed Guard's `Run` mode and a private stage file. Supply the
fixture via `-E2EConfigPath`, the stage via `-StageFile`, and the verified
cluster names, UID arguments and probe via the installed Guard's parameters.
Within that stage, run the desired test through the Guard mutation wrapper.

```powershell
Invoke-KpcpGuardedMutation -Name 'lifecycle-smoke' -Action {
    $env:KPCP_SMOKE = '1'
    go test ./e2e -run '^TestInfrastructureLifecycle$' -count=1 -v
    if ($LASTEXITCODE -ne 0) { throw 'Lifecycle smoke failed' }
}

Invoke-KpcpGuardedMutation -Name 'runtime-field-ownership' -Action {
    $env:KPCP_RUNTIME_FIELD_CHECK = '1'
    go test ./e2e -run '^TestRuntimeFieldOwnership$' -count=1 -v
    if ($LASTEXITCODE -ne 0) { throw 'Runtime ownership smoke failed' }
}
```

The tests check the active stage and stop signal before each explicit write.
They leave backend and Class ownership with the operator. Retain the fixture
after a stop or failed mutation and reconcile the lease, workload identities,
and Terraform state before cleanup. The successful Halter smoke leaves
its retained namespace and storage for the lab owner to review.

The complete fault-injection and stateful acceptance fixtures are in the
[accepted release](release.md).
