# Engineering acceptance

The [accepted Git tag](https://github.com/miku-wwl/kube-platform-control-plane/tree/v0.3.0-engineering-accepted)
pins commit `6e4af7139b11c1528e56f49636cf3b0224b3171c`. These results refer
to that release. The current repository carries the standard regression
harness and this summary. The tag carries the complete evidence and
historical variants.

| Gate | Accepted result | Coverage |
| --- | --- | --- |
| Pre-2.6 | PASS | Exact approval, immutable evidence, native locking, target and workspace isolation, takeover, update and destroy |
| Phase 2.6 Recovery | PASS | E04, E05, F01 and F02/F03 with fresh observation, immutable recovery Plan, independent approval and normal finalizers |
| Core Control Plane Freeze | GO | 76 frozen inputs, exact Controller/Runner OCI identities, four real startup rejections, static verification and clean teardown |
| Phase 3 Halter | PASS | Isolated Valkey applications, shard/replica scaling, Pod and worker recovery, rolling health, configuration drift, CSI expansion and linked Destroy recovery |
| Independent review and final engineering acceptance | VERIFIED / GO | Candidate, receipts, run identity, state and cleanup cross-checked |

The guarded Valkey candidate read 12 keys across fault and recovery steps
with all 16,384 slots assigned. The corrected rollout reached one
unavailable Pod at the 350 ms sample interval. Phase 3 reclaimed 16 test PVs
and closed the two bootstrap buckets and five dedicated Kind nodes.

The Phase 3 business steps finished. The original process returned FAIL
when a deferred cleanup callback used a canceled context. The corrected
callback passed against the same retired fixture. The final result combines
the business receipts, focused rerun, and completed Guard teardown.

The [machine-readable summary](acceptance.json) identifies the tag and
frozen hashes. The tag contains [28 experiment records and the 30-item decision](https://github.com/miku-wwl/kube-platform-control-plane/blob/v0.3.0-engineering-accepted/docs/KPCP-continuation-evidence.json),
the [full acceptance report](https://github.com/miku-wwl/kube-platform-control-plane/blob/v0.3.0-engineering-accepted/docs/KPCP-continuation-acceptance.md),
and the [original attestation with Recovery and cleanup receipts](https://github.com/miku-wwl/kube-platform-control-plane/blob/v0.3.0-engineering-accepted/docs/evidence/release-attestation.json).

## Known limitations

- The accepted environment uses Kind and external LocalStack. The recovery
  contract covers the reviewed Terraform S3 module. Production AWS/EKS,
  cloud IAM and arbitrary-provider recovery need separate validation.
- The CSI and Valkey failure domain is one physical host. Cross-host
  storage failover and disaster recovery need another topology.
- Standard CI verifies builds, tests and evidence integrity. Live E2E
  requires the guarded Windows lab in the [development guide](development.md#guarded-e2e).
- The original Phase 2.5 F04 cases retain their disposition in the tag.
  [Historical freeze record](https://github.com/miku-wwl/kube-platform-control-plane/blob/v0.3.0-engineering-accepted/docs/phase2.5/qa/PHASE25_FINAL_FREEZE.md)
