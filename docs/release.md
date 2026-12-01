# KPCP engineering release

**Final engineering acceptance is GO.** The accepted scope is a local Kubernetes
control plane with a separately managed LocalStack endpoint, a reviewed Terraform
S3 fixture, and the Halter/OpenEBS stateful application lane. The [full acceptance
report](KPCP-continuation-acceptance.md) includes the 30-item status matrix,
the resource ledger, and the measured history of interrupted attempts.

## Documentation

| Topic | Reference |
| --- | --- |
| Architecture, API, ownership, and controller contracts | [Architecture](architecture.md) |
| Local tooling and live test entry points | [Development guide](development.md) |
| Bootstrap, target enrollment, and recovery | [Deployment guide](deployment.md) · [Recovery guide](deployment.md#recovery-of-an-uncertain-deletion) |
| Full local reproduction | [Guarded reproduction](development.md#reproduce-the-guarded-acceptance) |
| Stateful ownership, upstream decisions, and open gaps | [Halter gap analysis](halter-gap-analysis.md) |
| Public evidence and exact run identities | [Evidence index](KPCP-continuation-evidence.json) · [Release attestation](evidence/release-attestation.json) |

## Pre-2.6 acceptance

**PASS.** The accepted Controller/Runner pair proved exact saved-plan approval,
terminal and artifact checks, upload interruption, execution-context drift
rejection, concurrent approvals, Kubernetes leader takeover, independent target
identities, workspace isolation, infrastructure update, and ordinary destroy.
The guarded A–F regression includes negative cases for stale or mismatched
approvals, external Jobs, a wrong emulator account, and incomplete evidence.
[Core run receipts](evidence/core-runs.json)

## Phase 2.6 Recovery acceptance

**PASS.** Each chain recovered using a fresh observation, an immutable plan, an
independent approval, and the exact saved plan. The control plane held the
mutation fence and reconciled actual cloud effects and state before finalization.

| Case | Observed condition | Recovery Plan | Outcome |
| --- | --- | --- | --- |
| E04 | Apply succeeded with missing terminal evidence | ChangesPresent | Apply succeeded and owned test infrastructure was disposed |
| E05 | Apply partially completed | ChangesPresent | Apply succeeded and owned test infrastructure was disposed |
| F01 | Destroy partially completed | ChangesPresent | Apply succeeded, owned buckets were absent, and finalizers settled |
| F02/F03 | Destroy succeeded with missing terminal evidence and controller takeover | NoChange | Apply succeeded and finalizers settled |

The release attestation binds each Plan, approval, Apply, and actual Job UID to
the archived terminal and saved-plan digest.
[Recovery receipts](evidence/release-attestation.json) · [Recovery architecture](architecture.md#uncertain-mutation-recovery)

## Core Control Plane Freeze

**GO.** Guard run `20261201-181743-06dfde24` sealed the candidate after the live
regression, four real startup rejections, eleven static checks, evidence
archival, and normal cleanup. That cleanup reverified 486 artifacts and
36 terminal state documents, destroyed two bootstrap buckets through a saved
Terraform plan, and removed two dedicated Kind nodes.

| Built identity | Recorded value |
| --- | --- |
| Frozen source manifest SHA-256 | `ed8dd4779302f6115954004556efa3aceb5620f4f1728ff18c4c60664a2c7a74` |
| Controller OCI manifest | `sha256:5223fc0342fb2735bf396d06f589652fa308463d72e34b5568314166417914c9` |
| Runner OCI manifest | `sha256:0fec4de40e010cf29527172195bdd687684ff58191608456bd3ec2226a623852` |

The fingerprint hashes the exact Windows build-input manifest. That manifest
contains SHA-256 digests for 76 build inputs, each computed over the bytes
seen by the build. The release commit identifies a Git tree and includes
publication files such as this document. The verifier checks that the tree
matches the frozen input content, allowing only LF/CRLF checkout conversion.
The evaluated Halter patch has its own digest. Git's release commit SHA, the
build-input manifest SHA-256, and OCI image digests identify different objects.
The published digests identify the local test images. Rebuilding from the
release can produce new OCI identifiers. Record those for a fresh acceptance
run. [Frozen input manifest](evidence/source-files.json) · [Verification tool](../scripts/verify_release_evidence.py)

## Phase 3 Halter acceptance

**PASS.** The candidate Controller managed the original Valkey application
without replaying its original Terraform Apply. A separate application exercised
the candidate Runner, workspace and same-name key isolation, then completed
ordinary deletion.

- Valkey moved from 3 to 4 and back to 3 shards. Replicas increased from one
  per shard to two and returned to one. The sample data set of 12 keys remained
  readable, with 16,384 slots assigned and readiness tied to the current generation.
- A primary Pod was replaced. A temporarily paused Kind worker led to replica
  promotion on another worker, and the 12 keys were read during and after the
  interruption. The resource rollout reached a 350 ms sampled peak of one
  unavailable Pod after the Halter patch introduced planned primary handoffs.
  Halter reconciled observed eviction-policy drift and the keys remained intact.
- The original Rawfile CSI test expanded six PVCs from 1 GiB to 2 GiB and
  measured the larger filesystem inside the same Pod. The candidate resumed
  those same volumes, verified the mounted filesystem and read the original keys.
  The original Retain behavior was observed before explicit test-volume reclamation.
- Application deletion fenced Terraform Destroy until its Kubernetes lifecycle
  settled. Injected loss of terminal evidence led to a new NoChange plan,
  independent approval and a verified recovery Apply. Normal cleanup reclaimed
  16 continuation test volumes, two bootstrap buckets, and five owned Kind nodes.
  The Guard released its lease after archiving 81 artifacts and three terminal
  state documents.

The original `TestHalterContinuation` business steps completed in
`20261201-231930-e7c0e416`. Its deferred cleanup callback received a canceled
context and the process reported **FAIL**. The fix uses a bounded independent
context for owned, idempotent test cleanup. It changes the test driver. The
targeted `TestHalterRetiredMarker` passed against the same retired fixture in
`20261201-233523-376e0eab`. The final cleanup lease
`20261202-031554-51ce0e3e` completed normally. The release conclusion combines
the completed business receipts, corrected callback test, and final cleanup.
The original test result, selected log lines, and both log digests remain in
the public attestation. [Halter run receipts](evidence/halter-runs.json) · [Test-only cleanup code](../e2e/halter_lifecycle_test.go)

## Independent engineering review

**VERIFIED.** The final review verified all 76 frozen inputs and rechecked
managed field ownership, Runner identity, approval and terminal binding,
recovery idempotency, leader takeover, mock endpoint boundaries, stateful
lifecycle receipts, and cleanup. The archived stateful Destroy terminal names
the approved saved plan and actual Job. The review compared exact historical
node identities and the identity of the externally managed LocalStack runtime
before and after the controlled experiments.
[Independent review and original receipt digests](evidence/release-attestation.json)

The release bundles 28 recorded experiments, including earlier failed and
interrupted attempts, in separately hashed JSON files. The current decision
points to the sealed candidate and guarded continuation receipts. The historical
results retain their own build and run identities.
[Baseline receipts](evidence/baseline-runs.json) · [Recovery run receipts](evidence/recovery-runs.json)

## Known limitations

- LocalStack supplied the tested cloud API. Credentials, endpoint isolation,
  and Terraform recovery were validated in that environment with the reviewed
  S3 module. Production IAM, actual AWS/EKS, and arbitrary provider recovery
  need separate validation.
- The worker failure exercise and retained local CSI volumes share a single
  physical host. The evidence supports controlled Pod/worker recovery and
  node-local storage behavior. Cross-host availability and disaster recovery
  require a separate topology.
- Reproduction of the Windows live lanes needs Docker Desktop, dedicated Kind
  clusters, the host profile and budgets, explicit local credentials and
  licensed persistent LocalStack, the Terraform mirror, and pinned dependencies.
  Default CI covers static checks and unit tests.
- Historical MiniStack/Minikube cases and original F04 evidence retain their
  recorded dispositions. Current acceptance uses new owned fixtures and a
  separate LocalStack workflow.
  [Historical engineering report](engineering-evolution.md) · [Phase 2.5 freeze record](phase2.5/qa/PHASE25_FINAL_FREEZE.md)
- The public evidence contains selected diagnostics, resource identities, and
  hashes. Raw logs, State, saved plans, certificates, account credentials,
  unredacted workspace routes, local data and images remain with the local
  evidence archive.

The Halter compatibility patch applies to the pinned MIT-licensed revision.
The separate Rawfile CSI package is Apache-2.0 and the pinned versions and image
identities are recorded in the configuration.
[Halter upstream license](../config/halter/LICENSE-upstream) ·
[Halter release inputs](../config/halter/release.json) ·
[Rawfile v0.15.3 license](https://github.com/openebs/rawfile-localpv/blob/v0.15.3/LICENSE)
