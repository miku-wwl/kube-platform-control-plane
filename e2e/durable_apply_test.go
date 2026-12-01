package e2e

import (
	"encoding/json"
	"fmt"
	"path"
	"testing"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	"github.com/miku-wwl/kube-platform-control-plane/internal/artifacts"
	batchv1 "k8s.io/api/batch/v1"
)

// The Kubernetes Run and Job can disappear together during normal finalization.
// Their exact identities are observed before consulting the immutable result.
func (h *finalSafetyHarness) verifySuccessfulApply(t *testing.T, apply platform.TerraformRun, job batchv1.Job) {
	t.Helper()
	var terminal struct {
		Operation  string `json:"operation"`
		RunUID     string `json:"terraformRunUID"`
		JobUID     string `json:"jobUID"`
		PlanRef    string `json:"planRef"`
		PlanDigest string `json:"planDigest"`
		Outcome    string `json:"executionOutcome"`
		ExitCode   *int   `json:"terraformExitCode"`
	}
	if apply.UID == "" || job.UID == "" || string(job.UID) != apply.Status.JobUID || !hasOwnerUID(job.OwnerReferences, apply.UID) {
		t.Fatal("the Apply must have an independently observed, owned Job")
	}
	key := path.Join("runs", string(apply.UID), "terminal-result.json")
	h.await(t, "durable exact saved-plan Apply terminal", func() (bool, error) {
		ref, raw, err := h.store.GetVerifiedByKey(h.ctx, key)
		if artifacts.IsNotFound(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if err := json.Unmarshal(raw, &terminal); err != nil {
			return false, err
		}
		if terminal.RunUID != string(apply.UID) || terminal.JobUID != string(job.UID) ||
			terminal.Operation != "Apply" || terminal.PlanRef != apply.Spec.PlanRef ||
			terminal.PlanDigest != apply.Spec.PlanDigest || terminal.Outcome != "Succeeded" ||
			terminal.ExitCode == nil || *terminal.ExitCode != 0 {
			return false, fmt.Errorf("the durable terminal did not prove the approved saved-plan Apply")
		}
		recordGateEvidence(t, h.namespace, apply.Name+"-durable-verified-terminal", map[string]any{
			"apply": apply, "job": job, "ref": ref, "terminal": terminal,
		})
		return true, nil
	})
}
