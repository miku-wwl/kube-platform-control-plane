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
[digests in the image lock](../config/images.lock.json). The OCI source
tag is [`images/v0.3.1`](https://github.com/miku-wwl/kube-platform-control-plane/tree/images/v0.3.1).
These builds have their own image identities. The historical tag above
retains the original accepted builds and results.

The Controller and Halter jobs passed the Critical vulnerability gate.
The Terraform 1.14.0/AWS 5.100.0 Runner passed offline installation,
read-only lockfile and provider validation. Its image scan found Critical
findings in the Alpine base and the pinned vendor binaries, so the release
workflow held the package and the image lock records the Runner as pending.
The default management deployment leaves execution disabled.
[Container build and scan results](https://github.com/miku-wwl/kube-platform-control-plane/actions/runs/46753959599)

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
