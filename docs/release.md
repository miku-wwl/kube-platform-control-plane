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

## Container distribution 0.3.1

The Linux amd64 Controller and patched Halter images are published with
SemVer and full source revision tags. The manifests use the
[0.3.1 digests](https://github.com/miku-wwl/kube-platform-control-plane/blob/bfa126957e6f096489cc7af091d150262dfee507/config/images.lock.json). The OCI source
tag is [`images/v0.3.1`](https://github.com/miku-wwl/kube-platform-control-plane/tree/images/v0.3.1).
These builds have their own image identities. The historical tag above
retains the original accepted builds and results.

The Controller and Halter jobs passed the Critical vulnerability gate.
The Terraform 1.14.0/AWS 5.100.0 Runner passed offline installation,
read-only lockfile and provider validation. Its image scan found Critical
findings in the Alpine base and the pinned vendor binaries, so the release
workflow held the Runner package. The historical 0.3.1 image tags are retained.
The default management deployment leaves execution disabled until explicitly configured.
[Container build and scan results](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/46753959599)

## Container distribution 0.3.2

The [0.3.2 image lock](https://github.com/miku-wwl/kube-platform-control-plane/blob/2b92fd257182876bc6af3811ab95c022d40c8580/config/images.lock.json) pins the Linux amd64 Controller,
Runner and patched Halter manifests. The image source tag is
[`images/v0.3.2`](https://github.com/miku-wwl/kube-platform-control-plane/tree/images/v0.3.2).
The release workflow builds the images, checks Critical findings, and signs
build provenance and SPDX SBOMs. The 0.3.2 scans reported zero Critical
findings for all three images. The Runner scan also reported 19 High and
18 Medium findings. The High rows cover OpenSSL subpackages and a
Go compression dependency. [Container release run](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/46785694597)

The deployment check pulled the three digests anonymously, verified both
attestations against the image source revision, and ran the images in two
isolated Kubernetes APIs. The Controller and Halter Deployments rolled
out, the Runner reported Terraform 1.17.2, and Halter reported
`KPCPReady=True` for the current generation. Both clusters were deleted
after verification. [Deployment smoke](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/46786354431)

Runner 0.3.2 uses Terraform 1.17.2, the signed AWS 6.74.0 lockfile, Alpine
3.24 and zlib 1.4-r0. The original 28 Critical rows covered 17 advisories.
OpenSSL subpackage pairs and shared Go modules in separate binaries account
for repeated rows. The original Alpine branch had no listed Brotli fix.
Alpine 3.24 lists Brotli 1.2.1-r0. The zlib package match cites a
GDAL-specific original advisory, and the build uses Alpine's fixed package.
Go module presence alone does not prove runtime reachability. Upgrading
the vendor binaries and OS avoided a reachability waiver.
[Original scan](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/46753959599) ·
[Alpine 3.24 security data](https://secdb.alpinelinux.org/v3.24/main.json) ·
[Alpine CVE-2026-4738](https://security.alpinelinux.org/vuln/CVE-2026-4738)

## Container distribution 0.3.4

The [current image lock](../config/images.lock.json) pins three signed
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

- Recovery covers the tracked Terraform S3 inventory in the accepted Kind
  and LocalStack environment. Production AWS/EKS, cloud IAM and other
  provider inventories need separate validation.
- The OpenEBS Rawfile CSI and Halter failure domain was a single physical
  host. Cross-host storage failover needs its own topology and validation.
- External LocalStack, Kubernetes enrollment, CSI and retained volumes are
  infrastructure operated by the deployment owner.
