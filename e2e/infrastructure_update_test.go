package e2e

import (
	"fmt"
	"testing"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// A new immutable Class version produces a mutating update in the original
// workspace. The existing approval must never authorize the replacement.
func (h *finalSafetyHarness) updateInfrastructure(t *testing.T) {
	stack, env := h.mutationEnvironment(t, "upgrade", false)
	h.appliedReady(t, stack, env, false)
	requireGuardedTestBoundary(t)
	originalStack, originalEnv := stack.DeepCopy(), env.DeepCopy()
	var oldClass platform.EnvironmentClass
	if err := h.kube.Get(h.ctx, client.ObjectKey{Name: env.Spec.ClassRef.Name}, &oldClass); err != nil {
		t.Fatal(err)
	}
	next := oldClass.DeepCopy()
	next.ObjectMeta = metav1.ObjectMeta{Name: oldClass.Name + "-v2"}
	next.Status = platform.EnvironmentClassStatus{}
	next.Spec.Version += "-v2"
	oldBucket, newBucket := oldClass.Spec.Inputs["bucket_name"], h.namespace+"-upgrade-v2-cloud"
	next.Spec.Inputs["bucket_name"] = newBucket
	if err := h.kube.Create(h.ctx, next); err != nil {
		t.Fatal(err)
	}
	h.await(t, "new immutable Class Ready", func() (bool, error) {
		err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(next), next)
		return err == nil && meta.IsStatusConditionTrue(next.Status.Conditions, "Ready"), err
	})
	if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(env), env); err != nil {
			return err
		}
		if env.UID != originalEnv.UID {
			return fmt.Errorf("environment identity changed")
		}
		env.Spec.ClassRef.Name = next.Name
		return h.kube.Update(h.ctx, env)
	}); err != nil {
		t.Fatal(err)
	}
	var plan platform.TerraformRun
	h.await(t, "fresh saved Plan in the same Workspace", func() (bool, error) {
		if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(stack), stack); err != nil {
			return false, err
		}
		if stack.UID != originalStack.UID || stack.Spec.Workspace != originalStack.Spec.Workspace ||
			stack.Spec.RunnerServiceAccountName != originalStack.Spec.RunnerServiceAccountName {
			return false, fmt.Errorf("the Class version changed the Stack, Workspace or Runner identity")
		}
		if stack.Generation <= originalStack.Generation || stack.Spec.Variables.Values["bucket_name"] != newBucket {
			return false, nil
		}
		for _, run := range h.runs(t, stack.Name) {
			if run.Spec.InfraStackGeneration != stack.Generation {
				continue
			}
			if run.Spec.Operation == "Apply" {
				return false, fmt.Errorf("an Apply was admitted before the new approval")
			}
			if run.Spec.PlanMode == "Reconcile" && run.RequiresApproval() && run.Status.ArtifactsReady && run.Status.EvidenceCaptured {
				plan = run
				return true, nil
			}
		}
		return false, nil
	})
	if !h.cloudState(t, originalStack, false)[oldBucket] || h.cloudState(t, stack, false)[newBucket] {
		t.Fatal("the cloud changed before the new approval")
	}
	approval := h.approve(t, plan, stack.Name+"-upgrade-approval")
	var apply platform.TerraformRun
	h.await(t, "exact infrastructure update converges", func() (bool, error) {
		for _, run := range h.runs(t, stack.Name) {
			if run.Spec.Operation != "Apply" || run.Spec.InfraStackGeneration != plan.Spec.InfraStackGeneration {
				continue
			}
			if (apply.UID != "" && apply.UID != run.UID) || run.Spec.PlanRunUID != string(plan.UID) ||
				run.Spec.PlanDigest != plan.Status.PlanDigest || run.Spec.ApprovalUID != string(approval.UID) {
				return false, fmt.Errorf("the update Apply did not bind its exact new approval and Plan")
			}
			apply = run
			if run.Status.ExecutionOutcome == "Rejected" || run.Status.ExecutionOutcome == "Failed" || run.Status.ExecutionOutcome == "Indeterminate" {
				return false, fmt.Errorf("update Apply outcome %s", run.Status.ExecutionOutcome)
			}
		}
		if apply.Status.ExecutionOutcome != "Succeeded" || !apply.Status.EvidenceCaptured || apply.Status.JobUID == "" {
			return false, nil
		}
		if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(stack), stack); err != nil {
			return false, err
		}
		return stack.Status.LastConverged != nil && stack.Status.LastConverged.TerraformRunUID == string(apply.UID), nil
	})
	if h.cloudState(t, originalStack, false)[oldBucket] || !h.cloudState(t, stack, false)[newBucket] {
		t.Fatal("the approved update did not replace the test-owned bucket")
	}
	recordGateEvidence(t, h.namespace, "infrastructure-update", map[string]any{
		"environment": env, "stack": stack, "plan": plan, "approval": approval, "apply": apply,
		"cloudAfter": map[string]bool{oldBucket: false, newBucket: true},
	})
	requireGuardedTestBoundary(t)
	if err := h.kube.Delete(h.ctx, env, client.Preconditions{UID: &env.UID}); err != nil {
		t.Fatal(err)
	}
	destroy := h.savedPlan(t, stack, "Destroy")
	closing, job := h.activeApply(t, stack, destroy)
	h.verifySuccessfulApply(t, closing, job)
	h.await(t, "updated Environment and Stack normal finalizers", func() (bool, error) {
		envErr := h.kube.Get(h.ctx, client.ObjectKeyFromObject(env), env)
		stackErr := h.kube.Get(h.ctx, client.ObjectKeyFromObject(stack), stack)
		return apierrors.IsNotFound(envErr) && apierrors.IsNotFound(stackErr), client.IgnoreNotFound(envErr)
	})
	if h.cloudState(t, originalStack, false)[oldBucket] || h.cloudState(t, stack, false)[newBucket] {
		t.Fatal("the update fixture still owns a cloud bucket")
	}
	h.removeRecoveryClass(t, env)
	h.removeRecoveryClass(t, originalEnv)
	delete(h.remaining, stack.Name)
	recordGateEvidence(t, h.namespace, "infrastructure-update-closed", map[string]any{"plan": destroy, "apply": closing, "cloudAbsent": true})
}
