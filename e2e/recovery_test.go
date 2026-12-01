package e2e

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	"github.com/miku-wwl/kube-platform-control-plane/internal/artifacts"
	tf "github.com/miku-wwl/kube-platform-control-plane/internal/terraform"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (h *finalSafetyHarness) recoverEnvironments(t *testing.T) {
	if len(h.environments) == 0 {
		t.Skip("no mutation-fault environments in this explicit lane")
	}
	fixtures := []string{"f-partial-infra", "f-terminal-infra", "e-ambiguous-infra", "e-partial-infra"}
	runners := map[string]corev1.ServiceAccount{}
	for _, name := range fixtures {
		env := h.environments[name]
		if env == nil {
			t.Fatalf("missing mutation fixture %s", name)
		}
		runner := h.ownedRecoveryRunner(t, name, env)
		if previous, ok := runners[runner.Name]; ok {
			t.Fatalf("runner %s is shared by distinct environments: %+v", runner.Name, previous.OwnerReferences)
		}
		runners[runner.Name] = runner
	}
	for _, name := range fixtures {
		env := h.environments[name]
		if !t.Run(env.Name, func(t *testing.T) { h.recoverEnvironment(t, name, env) }) {
			h.clean = false
		} else if name == "f-partial-infra" {
			key := "f-terminal-infra"
			survivor := h.ownedRecoveryRunner(t, key, h.environments[key])
			if survivor.UID != runners[survivor.Name].UID {
				t.Fatal("closing F01 removed or replaced F02's runner identity")
			}
			recordGateEvidence(t, h.namespace, "recovery-runner-ownership", map[string]any{
				"firstClosedStack": name, "runnerNamesAndOwnersBefore": runners, "survivingRunner": survivor,
			})
		}
	}
}

func (h *finalSafetyHarness) ownedRecoveryRunner(t *testing.T, stackName string, env *platform.PlatformEnvironment) corev1.ServiceAccount {
	t.Helper()
	var stack platform.InfraStack
	if err := h.kube.Get(h.ctx, client.ObjectKey{Namespace: h.namespace, Name: stackName}, &stack); err != nil {
		t.Fatal(err)
	}
	var runner corev1.ServiceAccount
	if err := h.kube.Get(h.ctx, client.ObjectKey{Namespace: h.namespace, Name: stack.Spec.RunnerServiceAccountName}, &runner); err != nil {
		t.Fatal(err)
	}
	if !hasOwnerUID(runner.OwnerReferences, env.UID) || runner.UID == "" {
		t.Fatalf("runner %s does not belong to environment UID %s", runner.Name, env.UID)
	}
	return runner
}

func (h *finalSafetyHarness) recoverEnvironment(t *testing.T, name string, env *platform.PlatformEnvironment) {
	t.Helper()
	var stack platform.InfraStack
	key := client.ObjectKey{Namespace: h.namespace, Name: name}
	if err := h.kube.Get(h.ctx, key, &stack); err != nil {
		t.Fatal(err)
	}
	var uncertain platform.TerraformRun
	before := 0
	for _, run := range h.runs(t, stack.Name) {
		if run.Spec.Operation == "Apply" {
			before++
			if run.Status.ExecutionOutcome == "Indeterminate" {
				uncertain = run
			}
		}
	}
	if uncertain.UID == "" || !stack.Spec.MutationFence {
		t.Fatal("expected an original uncertain Run behind the durable fence")
	}
	plan, report := h.requestRecoveryPlan(t, &stack, &uncertain, "qa")
	priorAttempts := map[string]bool{}
	if env.Name == "f-terminal" {
		h.rejectRecoveryApproval(t, &stack, plan)
		h.expireRecoveryPlan(t, &stack, plan)
		plan, report = h.requestRecoveryPlan(t, &stack, &uncertain, "after-expiry")
	}
	if env.Name == "f-partial" {
		rejected := h.rejectCorruptRecoveryEvidence(t, &stack, plan)
		priorAttempts[string(rejected.UID)] = true
		plan, report = h.requestRecoveryPlan(t, &stack, &uncertain, "after-evidence")
		rejected = h.rejectDriftedRecoveryState(t, &stack, plan, report)
		priorAttempts[string(rejected.UID)] = true
		plan, report = h.requestRecoveryPlan(t, &stack, &uncertain, "after-state")
	}
	if (env.Name == "f-terminal" || env.Name == "cache") && (plan.Status.ExecutionOutcome != "NoChange" || plan.Status.HasChanges) {
		t.Fatal("already completed Destroy must require independent NoChange recovery approval")
	}
	recordGateEvidence(t, h.namespace, name+"-recovery-plan", map[string]any{"original": uncertain, "plan": plan, "report": report})
	h.restartObserved(t, "recovery-"+env.Name)
	for _, run := range h.runs(t, stack.Name) {
		if run.Spec.Operation == "Apply" && run.Spec.Recovery != nil && !priorAttempts[string(run.UID)] {
			t.Fatal("recovery admitted a mutation before its own approval")
		}
	}
	if live := new(platform.PlatformEnvironment); h.kube.Get(h.ctx, client.ObjectKeyFromObject(env), live) != nil || len(live.Finalizers) == 0 {
		t.Fatal("environment finalizer was released before the independent recovery approval")
	}
	approval, duplicate := h.concurrentRecoveryApprovals(t, plan, name)
	var apply platform.TerraformRun
	h.await(t, name+" exact recovery Apply", func() (bool, error) {
		applies := 0
		for _, run := range h.runs(t, stack.Name) {
			if run.Spec.Operation != "Apply" || priorAttempts[string(run.UID)] {
				continue
			}
			applies++
			if run.Spec.Recovery == nil {
				continue
			}
			if run.Spec.PlanRunUID != string(plan.UID) || run.Spec.PlanDigest != plan.Status.PlanDigest ||
				(run.Spec.ApprovalUID != string(approval.UID) && run.Spec.ApprovalUID != string(duplicate.UID)) {
				return false, fmt.Errorf("recovery execution is not bound to the new approval and saved Plan")
			}
			apply = run
		}
		if apply.UID != "" && applies != before+1 {
			return false, fmt.Errorf("expected one fresh recovery Apply; got %d total", applies)
		}
		return apply.UID != "" && apply.Status.JobUID != "", nil
	})
	evidence := client.ObjectKeyFromObject(&apply)
	h.await(t, name+" durable successful recovery evidence", func() (bool, error) {
		err := h.kube.Get(h.ctx, evidence, &apply)
		if err != nil && !apierrors.IsNotFound(err) {
			return false, err
		}
		if err == nil && (apply.Status.ExecutionOutcome == "Indeterminate" || apply.Status.ExecutionOutcome == "Rejected" || apply.Status.ExecutionOutcome == "Failed") {
			recordGateEvidence(t, h.namespace, name+"-recovery-apply-failed", apply)
			return false, fmt.Errorf("recovery execution %s: %v", apply.Status.ExecutionOutcome, apply.Status.Conditions)
		}
		key := fmt.Sprintf("runs/%s/terminal-result.json", apply.UID)
		ref, raw, err := h.store.GetVerifiedByKey(h.ctx, key)
		if artifacts.IsNotFound(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		var terminal struct {
			RunUID   string                  `json:"terraformRunUID"`
			JobUID   string                  `json:"jobUID"`
			Outcome  string                  `json:"executionOutcome"`
			Recovery *tf.RecoveryObservation `json:"recovery"`
		}
		if json.Unmarshal(raw, &terminal) != nil || terminal.Outcome != "Succeeded" || terminal.JobUID != apply.Status.JobUID ||
			terminal.RunUID != string(apply.UID) || terminal.Recovery == nil || terminal.Recovery.RunUID != string(uncertain.UID) {
			return false, fmt.Errorf("durable recovery terminal did not bind the new execution and original uncertainty")
		}
		recordGateEvidence(t, h.namespace, name+"-recovery-terminal", map[string]any{"ref": ref, "apply": apply, "approval": approval, "duplicate": duplicate, "proof": terminal.Recovery})
		return true, nil
	})
	h.await(t, name+" normal stack and environment finalization", func() (bool, error) {
		envErr := h.kube.Get(h.ctx, client.ObjectKeyFromObject(env), &platform.PlatformEnvironment{})
		stackErr := h.kube.Get(h.ctx, key, &platform.InfraStack{})
		return apierrors.IsNotFound(envErr) && apierrors.IsNotFound(stackErr), client.IgnoreNotFound(envErr)
	})
	cloud := h.cloudState(t, &stack, strings.Contains(name, "partial"))
	for bucket, exists := range cloud {
		if exists {
			t.Fatalf("normal finalization left owned bucket %s", bucket)
		}
	}
	h.removeRecoveryClass(t, env)
	delete(h.remaining, name)
	recordGateEvidence(t, h.namespace, name+"-recovery-cleanup", map[string]any{"stackUID": stack.UID, "environmentUID": env.UID, "cloud": cloud, "applyCount": before + len(priorAttempts) + 1, "preMutationRejections": len(priorAttempts)})
	t.Logf("recovered %s via fresh %s Plan %s, exact Apply %s, normal finalizers and %d absent buckets", name, plan.Status.ExecutionOutcome, plan.UID, apply.UID, len(cloud))
}

func (h *finalSafetyHarness) requestRecoveryPlan(t *testing.T, stack *platform.InfraStack, uncertain *platform.TerraformRun, nonce string) (platform.TerraformRun, tf.RecoveryPlanReport) {
	t.Helper()
	requireGuardedTestBoundary(t)
	key := client.ObjectKeyFromObject(stack)
	request := string(uncertain.UID) + "/" + nonce
	if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		if err := h.kube.Get(h.ctx, key, stack); err != nil {
			return err
		}
		if stack.Annotations == nil {
			stack.Annotations = map[string]string{}
		}
		stack.Annotations["platform.example.io/recovery-request"] = request
		return h.kube.Update(h.ctx, stack)
	}); err != nil {
		t.Fatal(err)
	}

	var plan platform.TerraformRun
	h.await(t, stack.Name+" fresh recovery Plan", func() (bool, error) {
		for _, candidate := range h.runs(t, stack.Name) {
			if candidate.Spec.Operation != "Plan" || candidate.Spec.Recovery == nil || candidate.Spec.Recovery.RunUID != string(uncertain.UID) || candidate.Spec.Recovery.Request != request {
				continue
			}
			if candidate.Status.ExecutionOutcome == "Failed" || candidate.Status.ExecutionOutcome == "Rejected" || candidate.Status.ExecutionOutcome == "Indeterminate" {
				recordGateEvidence(t, h.namespace, stack.Name+"-recovery-plan-failed", candidate)
				return false, fmt.Errorf("recovery Plan %s: %v", candidate.Name, candidate.Status.Conditions)
			}
			if candidate.RequiresApproval() && candidate.Status.ArtifactsReady && candidate.Status.EvidenceCaptured {
				plan = candidate
				return true, nil
			}
		}
		return false, nil
	})
	content, err := h.store.GetVerified(h.ctx, artifacts.Ref{Key: plan.Status.PlanReportRef, Digest: plan.Status.PlanReportDigest})
	var report tf.RecoveryPlanReport
	if err != nil || json.Unmarshal(content, &report) != nil || report.Recovery == nil || report.Recovery.RunUID != string(uncertain.UID) ||
		report.Recovery.State.Lineage == "" || report.Recovery.Backend != uncertain.Spec.BackendConfigArtifactDigest {
		t.Fatalf("missing independently verified fresh recovery observation: %v", err)
	}
	return plan, report
}

func (h *finalSafetyHarness) removeRecoveryClass(t *testing.T, env *platform.PlatformEnvironment) {
	t.Helper()
	var class platform.EnvironmentClass
	if err := h.kube.Get(h.ctx, client.ObjectKey{Name: env.Spec.ClassRef.Name}, &class); err != nil {
		t.Fatal(err)
	}
	if err := h.kube.Delete(h.ctx, &class, client.Preconditions{UID: &class.UID}); err != nil {
		t.Fatal(err)
	}
	h.await(t, "normal mutation fixture Class deletion", func() (bool, error) {
		err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(&class), &class)
		return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
	})
}

func (h *finalSafetyHarness) runRecoveryCases(t *testing.T) {
	t.Helper()
	for _, check := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"F01_PartialDestroyApply", h.partialDestroy},
		{"F02_F03_MissingDestroyTerminal", h.missingDestroy},
		{"E04_AmbiguousApply", h.ambiguousApply},
		{"E05_PartialApply", h.partialApply},
		{"F04_RecoveryAndCleanup", h.recoverEnvironments},
		{"F_ApplySucceededBeforeConvergence", h.deleteBeforeConvergence},
	} {
		requireGuardedTestBoundary(t)
		t.Run(check.name, check.run)
	}
}

func runRecoveryOnly(t *testing.T, h *finalSafetyHarness, class *platform.EnvironmentClass) bool {
	t.Helper()
	h.runRecoveryCases(t)
	if t.Failed() || !h.clean || len(h.remaining) > 0 {
		return false
	}
	if err := h.kube.Delete(h.ctx, class, client.Preconditions{UID: &class.UID}); err != nil {
		t.Fatal(err)
	}
	h.await(t, "normal baseline Class cleanup", func() (bool, error) {
		err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(class), class)
		return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
	})
	return true
}
