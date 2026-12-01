package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	tf "github.com/miku-wwl/kube-platform-control-plane/internal/terraform"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func recoveryApproval(plan platform.TerraformRun, name string) *platform.ChangeApproval {
	return &platform.ChangeApproval{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: plan.Namespace},
		Spec: platform.ChangeApprovalSpec{
			PlanRunRef: corev1.LocalObjectReference{Name: plan.Name}, PlanRunUID: string(plan.UID),
			PlanDigest: plan.Status.PlanDigest, ExecutionContextDigest: plan.Spec.ExecutionContextDigest,
			EffectivePlanInputDigest: plan.Status.EffectivePlanInputDigest,
			PlanReportRef:            plan.Status.PlanReportRef, PlanReportDigest: plan.Status.PlanReportDigest,
		},
	}
}

func (h *finalSafetyHarness) rejectRecoveryApproval(t *testing.T, stack *platform.InfraStack, plan platform.TerraformRun) {
	t.Helper()
	foreign := recoveryApproval(plan, stack.Name+"-foreign-identity")
	foreign.Spec.ExecutionContextDigest = "sha256:" + strings.Repeat("a", 64)
	if err := h.kube.Create(h.ctx, foreign); err != nil {
		t.Fatal(err)
	}
	// The controller re-reads approvals once per lifecycle reconciliation.
	// Compare the current condition and execution list over multiple cycles.
	for deadline := time.Now().Add(4 * time.Second); ; {
		for _, run := range h.runs(t, stack.Name) {
			if run.Spec.Operation == "Apply" && run.Spec.PlanRunUID == string(plan.UID) {
				t.Fatal("a different recovery execution identity authorized an Apply")
			}
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(400 * time.Millisecond)
	}
	recordGateEvidence(t, h.namespace, "recovery-foreign-context-rejected", map[string]any{
		"planUID": plan.UID, "approvalUID": foreign.UID, "actual": plan.Spec.ExecutionContextDigest, "supplied": foreign.Spec.ExecutionContextDigest,
	})
}

func (h *finalSafetyHarness) expireRecoveryPlan(t *testing.T, stack *platform.InfraStack, plan platform.TerraformRun) {
	t.Helper()
	// Advance only the expiry clock of a test-owned, not-yet-approved Plan.
	// The approved bytes, original Job and real backend remain unchanged.
	if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(&plan), &plan); err != nil {
			return err
		}
		plan.Status.PlanExpiresAt = &metav1.Time{Time: time.Now().Add(-time.Second)}
		return h.kube.Status().Update(h.ctx, &plan)
	}); err != nil {
		t.Fatal(err)
	}
	approval := h.approve(t, plan, stack.Name+"-expired-recovery-approval")
	h.await(t, "expired recovery remains fenced even with an exact approval", func() (bool, error) {
		if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(stack), stack); err != nil {
			return false, err
		}
		for _, run := range h.runs(t, stack.Name) {
			if run.Spec.Operation == "Apply" && run.Spec.PlanRunUID == string(plan.UID) {
				return false, fmt.Errorf("expired recovery was admitted")
			}
		}
		for _, condition := range stack.Status.Conditions {
			if condition.Reason == "RecoveryRequired" && strings.Contains(condition.Message, "expired") {
				return true, nil
			}
		}
		return false, nil
	})
	recordGateEvidence(t, h.namespace, "recovery-expiry-rejected", map[string]any{
		"planUID": plan.UID, "approvalUID": approval.UID, "forcedExpiry": plan.Status.PlanExpiresAt, "stack": stack,
	})
}

func (h *finalSafetyHarness) rejectCorruptRecoveryEvidence(t *testing.T, stack *platform.InfraStack, plan platform.TerraformRun) platform.TerraformRun {
	t.Helper()
	bad := h.putTampered(t, plan.Status.PlanReportRef, []byte(`{"test":"corrupted recovery report"}`))
	approval := h.approve(t, plan, stack.Name+"-artifact-negative")
	var denied platform.TerraformRun
	h.await(t, "recovery with altered evidence rejected before Job creation", func() (bool, error) {
		for _, run := range h.runs(t, stack.Name) {
			if run.Spec.Operation != "Apply" || run.Spec.PlanRunUID != string(plan.UID) {
				continue
			}
			if run.Status.JobRef != nil || run.Status.MutationMayHaveOccurred {
				return false, fmt.Errorf("corrupted recovery report admitted a Job")
			}
			if run.Status.ExecutionOutcome == "Rejected" {
				denied = run
				return true, nil
			}
		}
		return false, nil
	})
	recordGateEvidence(t, h.namespace, "recovery-artifact-rejected", map[string]any{
		"planUID": plan.UID, "approvalUID": approval.UID, "originalDigest": plan.Status.PlanReportDigest, "tamperedDigest": bad, "run": denied,
	})
	return denied
}

func (h *finalSafetyHarness) rejectDriftedRecoveryState(t *testing.T, stack *platform.InfraStack, plan platform.TerraformRun, report tf.RecoveryPlanReport) platform.TerraformRun {
	t.Helper()
	if plan.Spec.Workspace == "" || plan.Spec.Workspace == "default" || report.Recovery == nil {
		t.Fatal("state fault requires an isolated, observed workspace")
	}
	bucket := h.namespace + "-state"
	key := "env:/" + plan.Spec.Workspace + "/" + h.namespace + "/state.tfstate"
	object, err := h.storage.GetObject(h.ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]json.RawMessage
	err = json.NewDecoder(io.LimitReader(object.Body, 2<<20)).Decode(&state)
	closeErr := object.Body.Close()
	var lineage string
	var serial uint64
	if err != nil || closeErr != nil || object.ETag == nil ||
		json.Unmarshal(state["lineage"], &lineage) != nil || json.Unmarshal(state["serial"], &serial) != nil ||
		lineage != report.Recovery.State.Lineage || serial != report.Recovery.State.Serial {
		t.Fatal("the isolated workspace did not match the approved observation")
	}
	// A conditional write emulates a competing state update without modifying
	// the managed resource inventory or reading/writing any other test state.
	state["serial"] = json.RawMessage(fmt.Sprint(serial + 1))
	updated, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	cloudBefore := h.cloudState(t, stack, true)
	if _, err := h.storage.PutObject(h.ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(key), Body: bytes.NewReader(updated), IfMatch: object.ETag,
	}); err != nil {
		t.Fatal(err)
	}
	approval := h.approve(t, plan, stack.Name+"-state-negative")
	var denied platform.TerraformRun
	h.await(t, "recovery exact approval rejects a changed native state before Terraform Apply", func() (bool, error) {
		for _, run := range h.runs(t, stack.Name) {
			if run.Spec.Operation != "Apply" || run.Spec.PlanRunUID != string(plan.UID) {
				continue
			}
			if run.Status.MutationMayHaveOccurred || run.Status.ExecutionOutcome == "Indeterminate" || run.Status.ExecutionOutcome == "Succeeded" {
				return false, fmt.Errorf("state drift was not rejected before mutation")
			}
			if run.Status.ExecutionOutcome == "Failed" && run.Status.MutationClassification == "FailedPreMutation" && run.Status.JobUID != "" {
				denied = run
				return true, nil
			}
		}
		return false, nil
	})
	terminalKey := fmt.Sprintf("runs/%s/terminal-result.json", denied.UID)
	_, raw, err := h.store.GetVerifiedByKey(h.ctx, terminalKey)
	if err != nil || !strings.Contains(string(raw), "fresh backend or cloud observation differs from the approved recovery Plan") {
		t.Fatal("the runner did not record a state comparison rejection", err)
	}
	cloudAfter := h.cloudState(t, stack, true)
	for name, prior := range cloudBefore {
		if cloudAfter[name] != prior {
			t.Fatalf("the stale state recovery changed bucket %s", name)
		}
	}
	recordGateEvidence(t, h.namespace, "recovery-state-drift-rejected", map[string]any{
		"planUID": plan.UID, "approvalUID": approval.UID, "originalSerial": serial, "injectedSerial": serial + 1,
		"lineage": lineage, "jobUID": denied.Status.JobUID, "runUID": denied.UID, "cloudBefore": cloudBefore, "cloudAfter": cloudAfter,
	})
	return denied
}

func (h *finalSafetyHarness) concurrentRecoveryApprovals(t *testing.T, plan platform.TerraformRun, name string) (*platform.ChangeApproval, *platform.ChangeApproval) {
	t.Helper()
	requireGuardedTestBoundary(t)
	first := recoveryApproval(plan, name+"-recovery-approval")
	second := recoveryApproval(plan, name+"-duplicate-approval")
	start := make(chan struct{})
	done := make(chan error, 2)
	for _, approval := range []*platform.ChangeApproval{first, second} {
		go func(a *platform.ChangeApproval) {
			<-start
			done <- h.kube.Create(h.ctx, a)
		}(approval)
	}
	close(start)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	return first, second
}
