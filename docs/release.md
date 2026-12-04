# Engineering acceptance

[`v0.3.0-engineering-accepted`](https://github.com/miku-wwl/kube-platform-control-plane/tree/v0.3.0-engineering-accepted)
pins `6e4af7139b11c1528e56f49636cf3b0224b3171c`. These live results
apply to that release. The tag contains the complete reports, original
test drivers, experiment receipts and detailed evidence.

| Gate | Result | Accepted coverage |
| --- | --- | --- |
| Pre-2.6 | PASS | Exact approval, immutable evidence, native S3 locking, isolation, takeover, update and destroy |
| Phase 2.6 Recovery | PASS | E04, E05, F01 and F02/F03, with fresh observation, an immutable Plan, independent approval and normal finalization |
| Core Control Plane Freeze | GO | 76 frozen inputs, measured Controller and Runner OCI digests, four live startup rejections and clean teardown |
| Phase 3 Halter | PASS | Valkey data plane, shard/replica scaling, Pod and worker recovery, rollout, drift, online CSI expansion and linked Destroy recovery |
| Independent review and final engineering acceptance | VERIFIED / GO | Candidate identity, receipts, runtime state and cleanup cross-checked |

The Phase 3 business steps finished. The original process returned FAIL when
a deferred cleanup callback used a canceled context. The corrected callback
passed on the same fixture. The final result combines the business receipts,
focused callback rerun and completed Guard teardown.

- [Full acceptance report](https://github.com/miku-wwl/kube-platform-control-plane/blob/v0.3.0-engineering-accepted/docs/KPCP-continuation-acceptance.md)
- [28 experiment records and 30-item decision](https://github.com/miku-wwl/kube-platform-control-plane/blob/v0.3.0-engineering-accepted/docs/KPCP-continuation-evidence.json)
- [Source and build attestation with Recovery and cleanup receipts](https://github.com/miku-wwl/kube-platform-control-plane/blob/v0.3.0-engineering-accepted/docs/evidence/release-attestation.json)
- [Historical Phase 2.5 decisions](https://github.com/miku-wwl/kube-platform-control-plane/blob/v0.3.0-engineering-accepted/docs/phase2.5/qa/PHASE25_FINAL_FREEZE.md)

## Product integration

The product overlay composes the Console and Go API image, an updated
Controller with an opt-in Terraform capacity binding and metadata-only
EnvironmentClass finalization, and the original
0.3.4 Runner and Halter digests. Product integration results are
identified by their own Actions commit, digest pins and receipts.
[Product pins](../config/product.lock.json) ·
[Hosted integration workflow](../.github/workflows/product-integration.yml)

### Product v0.4.0 acceptance

One hosted run exercised the published Console, Controller, Runner and
Halter against separate Kubernetes APIs and an isolated external LocalStack.
A browser-created Environment completed its exact Saved Plan Apply, a
separately approved capacity update, and independent Destroy. The update
advanced the state serial from 2 to 3 on the same lineage. Halter reported
current-generation KPCPReady and Valkey accepted writes and reads with three
bound claims. Destroy removed the owned application and emulator buckets
through normal finalizers while retaining the three claims for review.

The representative E04 fault withheld the terminal result of an actual
mutation. The Console showed its Indeterminate outcome and blocked
runtime. The recovery used a fresh, separately approved Plan on the same
workspace and lineage. The receipt binds the original and recovery Run,
Job, Plan, approval and terminal identities. Both environments finalized,
Terraform removed the fixture bootstrap buckets, and both hosted
Kubernetes clusters retired. The public bundle includes ten original
browser captures and hashes for the underlying evidence.
[Successful hosted acceptance](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/47258459273) ·
[Product release and downloads](https://github.com/miku-wwl/kube-platform-control-plane/releases/tag/v0.4.0)

### Integration findings

The first hosted acceptance exposed an incomplete Controller egress list
in the fixture. Diagnostic runs then established that assigning the
EnvironmentClass finalizer with a full typed update reserialized duration
literals such as `60s` and `15m`. Kubernetes rejected the updated spec at
the immutability boundary. Controller 0.3.6 patches only metadata with
an optimistic resource-version check, including when removing a finalizer.
The integration job retains the actual server-side rejection of the
changed spec and checks that normal admission preserves both literals.
[First hosted run](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/47232112869) ·
[Live diagnosis with Controller 0.3.5](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/47249475425)

The hosted driver now takes terminal Run and Pod observations from
Kubernetes watches and independently verifies the immutable S3 terminal
result. That preserves test evidence across normal cascading finalization.
The public run history retains the earlier driver failures.
[Destroy observation race](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/47253946615) ·
[First complete Destroy and original E04 observation](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/47256994991)

### Security and support scope

The component images use the existing Critical gate. Console 2.1.1 and
Controller 0.3.6 each passed their build, scan and signing workflows.
The hosted product workflow independently scans the pinned Runner and
Halter digests against its current vulnerability database.
[Console build](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/47229762189) ·
[Controller build](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/47249474664) ·
[Reused image scan records](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/47233369613)

The first product rescan counted zero Critical rows in both reused
images. Runner had 9 High, 18 Medium and 2 Unknown rows. Three High rows
report one BusyBox issue in three subpackages. The advisory describes
the OpenRC service configuration of the BusyBox HTTP daemon. The
Runner starts as a Go executable, with no OpenRC boot or HTTP listener
in the accepted profile. Six High rows cover three OpenSSL advisories
across two APKs. The upstream severity is Low for those issues. They
involve QUIC peers, CMS/PKCS7 with CRL checking, and DANE-enabled TLS
clients. The accepted emulator route uses explicit HTTP, Go clients,
pinned module sources and restricted egress. The installed packages
remain older than the Alpine fixes.
[CVE record](https://www.cve.org/CVERecord?id=CVE-2026-140044) ·
[OpenSSL advisories](https://www.openssl-library.org/news/vulnerabilities-3.5/index.html) ·
[Alpine 3.24 security data](https://secdb.alpinelinux.org/v3.24/main.json)

The remaining Runner rows include Terraform module-fetching, Git,
OpenSSL, BusyBox, Go and OpenTelemetry dependencies. The product test
uses a reviewed, commit-pinned module, a read-only provider mirror and
approved local Git and emulator routes. These findings matter when
operators expand source or network trust. Halter had 2 Medium and
3 Low rows for WebSocket and OpenTelemetry dependencies. Its pinned
compatibility and dependency patches stay in the deployment. The
product scope uses Kubernetes reconciliation and Valkey TCP with no
public console or metrics ingress.

## Earlier container builds

The [v0.3.4 source release record](https://github.com/miku-wwl/kube-platform-control-plane/blob/v0.3.4/docs/release.md)
preserves the earlier builds, including the 0.3.1 Runner publication hold and
the later Terraform and Provider migration. Their OCI source tags remain
[images/v0.3.1](https://github.com/miku-wwl/kube-platform-control-plane/tree/images/v0.3.1)
and [images/v0.3.2](https://github.com/miku-wwl/kube-platform-control-plane/tree/images/v0.3.2).

## Container distribution 0.3.4

The [backend image lock](../config/images.lock.json) pins three signed
Linux amd64 images built from
[`images/v0.3.4`](https://github.com/miku-wwl/kube-platform-control-plane/tree/images/v0.3.4).
Runner keeps Terraform 1.17.2 and AWS Provider 6.74.0. The build verifies the
Alpine OpenSSL 3.5.9-r2 package signatures and SHA-256 and uses
`klauspost/compress` 1.20.2. The scan found zero Critical in all three images.
Runner retained 10 High and 16 Medium rows. The High rows cover five
OpenSSL advisories across two APKs. Alpine lists two of those advisories
as fixed in the installed 3.5.9-r2 packages. Alpine lists fixes for the
remaining three in 3.5.10-r0. The release record retains every Grype finding.
The 0.3.3 Runner build failed when the APK index did not offer the required
OpenSSL packages.
[0.3.4 image build, scan and signing](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/46789829612) ·
[0.3.3 build record](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/46789396101) ·
[Go dependency advisory](https://pkg.go.dev/vuln/GO-2026-6865) ·
[Alpine 3.24 security data](https://secdb.alpinelinux.org/v3.24/main.json)

The 0.3.4 deployment check anonymously pulled all three images, verified the
signed source and SBOM attestations, and deployed the declared digests to two
ephemeral Kubernetes APIs. The Controller and Halter rolled out, the Runner
reported Terraform 1.17.2, and the live Valkey cluster reported current-generation
`KPCPReady=True`. The test deleted both clusters.
[0.3.4 deployment smoke](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/46790589055)

An earlier AWS Provider 6 bootstrap used the public AWS S3 Control endpoint
with mock credentials and received HTTP 403. The later hosted lab explicitly routes
S3 Control to LocalStack and runs its host tests in a private network namespace
with two loopback bridges. The live native S3 lock and artifact integrity checks
passed within that boundary.
[Original bootstrap failure](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/46787889638) ·
[Isolated S3 contract run](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/46791005292)

The first complete 0.3.4 Recovery run passed F01, F02/F03, E04 and E05.
Each scenario produced a fresh saved Plan, received independent approval
and closed through normal finalizers. The test destroyed the fixture
buckets and the workflow deleted the isolated infrastructure. Receipt
export then failed on the serialized Artifact Ref field name. The run
preserves both the test results and the export error.
[Recovery business run and first export](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/46819939320)

The corrected rerun used the same released Controller and Runner digests.
All four chains passed again. The receipt records each fresh Plan digest,
approval and Job UID, the original uncertain Run and Job, and the
workspace and state lineage, serial and digest. It also records 2, 1, 1
and 2 absent owned buckets for F01, F02/F03, E04 and E05 respectively.
GitHub uploaded the sanitized receipt after teardown completed.
[Verified Recovery rerun](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/46821822632) ·
[0.3.4 release assets](https://github.com/miku-wwl/kube-platform-control-plane/releases/tag/v0.3.4)

## Maintained branch

`main` carries the product, deployment tools and ongoing regression checks.
Default CI covers the Go and frontend suites, build and analysis, Terraform
fixtures, Markdown links and secret scanning. [Guarded smoke](development.md#guarded-smoke)
adds live lifecycle, approval, runtime ownership and basic Halter checks on
a supplied lab. The full historical E2E, fault injection and evidence
verifier remain at the tag. Each acceptance record identifies its own build
and run.

## Known limitations

- The deployed Console supports a trusted local operator via Kubernetes
  port-forward. Shared and multi-tenant Console access require separate
  authentication and authorization.
- Recovery covers the tracked Terraform S3 inventory in the accepted Kind
  and LocalStack environment. Production AWS/EKS, cloud IAM and other
  provider inventories need separate validation.
- The OpenEBS Rawfile CSI and Halter failure domain was a single physical
  host. Cross-host storage failover needs its own topology and validation.
- External LocalStack, Kubernetes enrollment, CSI and retained volumes are
  infrastructure operated by the deployment owner.
