"""Validate the public acceptance bundle against a Git tree or the staged index."""

import argparse
import hashlib
import json
from pathlib import Path, PurePosixPath
import re
import subprocess


ROOT = Path(__file__).resolve().parent.parent


def git(*args):
    return subprocess.check_output(["git", *args], cwd=ROOT)


def sha256(content):
    return hashlib.sha256(content).hexdigest()


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def check_bundle(read, check_source):
    index = json.loads(read("docs/KPCP-continuation-evidence.json"))
    decision = index["decision"]
    report = read("docs/KPCP-continuation-acceptance.md").decode("utf-8")
    matrix_text = report.rsplit("## 最终状态矩阵", 1)[-1]
    matrix_entries = re.findall(r"^(\w+)\s*=\s*(\w+)\s*$", matrix_text, re.M)
    matrix = decision["statusMatrix"]
    require(len(matrix) == len(matrix_entries) == 30 and dict(matrix_entries) == matrix,
            "The final Markdown and evidence status matrices differ.")
    require(decision["acceptance"] == matrix["FINAL_ENGINEERING_ACCEPTANCE"] == "GO",
            "The evidence index does not record the accepted release.")

    experiments = set()
    for file in index["runEvidenceFiles"]:
        path = file["path"]
        require(re.fullmatch(r"evidence/[a-z-]+\.json", path), "Invalid receipt bundle path.")
        content = read("docs/" + path)
        require(sha256(content) == file["sha256"], f"Receipt bundle digest differs: {path}")
        names = [entry["name"] for entry in json.loads(content)["experiments"]]
        require(names == file["experiments"] and len(names) == file["experimentCount"]
                and len(set(names)) == len(names) and experiments.isdisjoint(names),
                f"Receipt inventory differs: {path}")
        experiments.update(names)
    require({"core-closure-2", "halter-final"} <= experiments, "The accepted live run receipts are absent.")

    attestation = index["releaseAttestation"]
    require(attestation["path"] == "evidence/release-attestation.json", "Invalid attestation path.")
    content = read("docs/" + attestation["path"])
    require(sha256(content) == attestation["sha256"], "The release attestation digest differs.")
    data = json.loads(content)
    source = data["frozenSource"]
    require(source["path"] == "evidence/source-files.json", "Invalid frozen manifest path.")
    manifest = read("docs/" + source["path"])
    rows = json.loads(manifest)
    fingerprint = sha256(manifest)
    require(fingerprint == source["sha256"] == data["coreFreeze"]["workingSourceSHA256"]
            and source["fileCount"] == len(rows) == 76 and len({row["path"] for row in rows}) == 76,
            "The source manifest or Core Freeze identity differs.")
    freeze = data["coreFreeze"]
    halter = data["phase3"]
    review = halter["independentReview"]
    require(freeze["result"] == "GO" and halter["sourceSHA256"] == review["candidate"] == fingerprint
            and review["result"] == "VERIFIED"
            and review["coreFreezeSHA256"].lower() == data["privateCoreFreezeReceiptSHA256"]
            and review["guardRunId"] == halter["finalCleanupGuard"] == decision["phase3Final"]["guardRunId"],
            "The Core and Halter records are bound to different candidates or cleanup runs.")
    require(halter["originalBusinessTest"]["businessBodyCompleted"]
            and halter["originalBusinessTest"]["testResult"] == "FAIL"
            and halter["originalBusinessTest"]["failureMessage"] == "context canceled"
            and halter["cleanupCallbackRerun"]["testResult"] == "PASS",
            "The original test failure and supplemental callback result must both be retained.")
    require({case["case"] for case in data["fourRecoveryChains"]} == {"E04", "E05", "F01", "F02/F03"}
            and all(case["applyOutcome"] == "Succeeded" and case["ownedBucketsAbsent"]
                    for case in data["fourRecoveryChains"]), "The Recovery receipt inventory is incomplete.")

    if check_source:
        for row in rows:
            path = PurePosixPath(row["path"])
            require(not path.is_absolute() and ".." not in path.parts and "\\" not in row["path"],
                    "Invalid path in the frozen source manifest.")
            blob = read(row["path"])
            lf = blob.replace(b"\r\n", b"\n")
            # The original manifest measured a Windows checkout and Git can store LF.
            fingerprints = {sha256(blob), sha256(lf), sha256(lf.replace(b"\n", b"\r\n"))}
            require(row["sha256"] in fingerprints, f"Frozen source content differs: {path}")
        patch = read("config/halter/readiness.patch")
        patch_lf = patch.replace(b"\r\n", b"\n")
        require(halter["compatibilityPatchSHA256"] in {
            sha256(patch), sha256(patch_lf), sha256(patch_lf.replace(b"\n", b"\r\n")),
        }, "The shipped Halter patch differs from the evaluated patch.")
        require(halter["upstream"] == json.loads(read("config/halter/release.json"))
                and halter["rawfileImageDigests"] == json.loads(read("config/halter/rawfile-images.json")),
                "The pinned upstream and Rawfile identities differ.")

    binding = f", {len(rows)} frozen inputs and the evaluated Halter patch" if check_source else ""
    print(f"Verified 30 statuses, {len(experiments)} experiment records{binding}.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    tree = parser.add_mutually_exclusive_group()
    tree.add_argument("--index", action="store_true", help="verify the staged release before committing")
    tree.add_argument("--ref", default="HEAD", help="verify a published release Git revision")
    parser.add_argument("--integrity-only", action="store_true", help="verify evidence links and digests without checking current source")
    args = parser.parse_args()
    revision = "" if args.index else git("rev-parse", "--verify", "--end-of-options", args.ref + "^{commit}").decode().strip()
    check_bundle(lambda path: git("show", f"{revision}:{path}"), not args.integrity_only)


if __name__ == "__main__":
    main()
