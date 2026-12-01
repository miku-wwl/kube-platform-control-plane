"""Verify main's compact acceptance summary against the immutable release tag."""

import argparse
from hashlib import sha256
import json
from pathlib import Path
import subprocess


ROOT = Path(__file__).resolve().parent.parent
TAG = "v0.3.0-engineering-accepted"
TAG_REF = "refs/tags/" + TAG
ACCEPTED = "6e4af7139b11c1528e56f49636cf3b0224b3171c"


def git(*args):
    return subprocess.check_output(["git", *args], cwd=ROOT)


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def digest(data):
    return sha256(data).hexdigest()


def summary_from_tag():
    tag_commit = git("rev-parse", "--verify", TAG_REF + "^{commit}").decode().strip()
    require(tag_commit == ACCEPTED, "The acceptance tag points to the wrong commit.")
    index = json.loads(git("show", f"{ACCEPTED}:docs/KPCP-continuation-evidence.json"))
    decision = index["decision"]["statusMatrix"]
    attestation_path = "evidence/release-attestation.json"
    attestation = git("show", f"{ACCEPTED}:docs/{attestation_path}")
    require(index["releaseAttestation"] == {"path": attestation_path, "sha256": digest(attestation)},
            "The tagged attestation differs from its original evidence index.")
    evidence = json.loads(attestation)
    freeze = evidence["coreFreeze"]
    phase3 = evidence["phase3"]
    manifest = git("show", f"{ACCEPTED}:docs/evidence/source-files.json")
    inputs = json.loads(manifest)
    require(len(inputs) == evidence["frozenSource"]["fileCount"] == 76
            and digest(manifest) == freeze["workingSourceSHA256"] == phase3["sourceSHA256"],
            "The tagged source manifest differs from the Core and Halter records.")

    experiments = set()
    for receipt in index["runEvidenceFiles"]:
        content = git("show", f"{ACCEPTED}:docs/{receipt['path']}")
        names = [row["name"] for row in json.loads(content)["experiments"]]
        require(digest(content) == receipt["sha256"] and names == receipt["experiments"]
                and len(names) == receipt["experimentCount"] and experiments.isdisjoint(names),
                f"Tagged experiment file differs: {receipt['path']}")
        experiments.update(names)
    require(len(experiments) == 28 and len(decision) == 30, "The tagged evidence inventory is incomplete.")

    results = {key: decision[key] for key in (
        "PRE_2_6", "PHASE_2_6", "CORE_CONTROL_PLANE_FREEZE", "PHASE_3", "FINAL_ENGINEERING_ACCEPTANCE"
    )}
    results["INDEPENDENT_ENGINEERING_REVIEW"] = phase3["independentReview"]["result"]
    summary = {
        "schemaVersion": 1,
        "acceptedRelease": {"tag": TAG, "commit": ACCEPTED},
        "results": results,
        "evidence": {
            "experiments": len(experiments),
            "statusItems": len(decision),
            "frozenInputs": len(inputs),
            "sourceManifest": "sha256:" + digest(manifest),
            "attestation": "sha256:" + digest(attestation),
        },
        "images": {
            "controller": freeze["images"]["controller"].split("@")[-1],
            "runner": freeze["images"]["runner"].split("@")[-1],
            "halter": phase3["operator"]["manifestDigest"],
        },
        "phase3Cleanup": {
            "businessStepsCompleted": phase3["originalBusinessTest"]["businessBodyCompleted"],
            "originalTestResult": phase3["originalBusinessTest"]["testResult"],
            "callbackFailure": phase3["originalBusinessTest"]["failureMessage"],
            "callbackRerun": phase3["cleanupCallbackRerun"]["testResult"],
            "finalGuardRun": phase3["finalCleanupGuard"],
        },
    }
    return summary, inputs, phase3["compatibilityPatchSHA256"]


def verify_input(path, expected, read):
    blob = read(path)
    lf = blob.replace(b"\r\n", b"\n")
    require(expected in {digest(blob), digest(lf), digest(lf.replace(b"\n", b"\r\n"))},
            f"Current source differs from the frozen build input: {path}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    rev = parser.add_mutually_exclusive_group()
    rev.add_argument("--index", action="store_true", help="verify the staged summary")
    rev.add_argument("--ref", default="HEAD", help="Git revision with the compact summary")
    parser.add_argument("--check-source", action="store_true",
                        help="also compare the selected Git tree to the frozen inputs and Halter patch")
    args = parser.parse_args()
    git_ref = "" if args.index else git("rev-parse", "--verify", "--end-of-options", args.ref + "^{commit}").decode().strip()

    def read(path):
        return git("show", f"{git_ref}:{path}")

    expected, inputs, patch = summary_from_tag()
    require(json.loads(read("docs/acceptance.json")) == expected, "The compact acceptance summary differs from the tag.")
    if args.check_source:
        for row in inputs:
            verify_input(row["path"], row["sha256"], read)
        verify_input("config/halter/readiness.patch", patch, read)
    print("Verified compact summary against the accepted release, 28 experiments and 30 historical statuses.")
    if args.check_source:
        print("Verified 76 frozen build inputs and the evaluated Halter patch against the selected Git tree.")


if __name__ == "__main__":
    main()
