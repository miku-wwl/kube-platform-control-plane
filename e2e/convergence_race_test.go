package e2e

import (
	"fmt"
	"testing"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Hold only the status write of this test stack while its Apply and Run evidence
// complete. The write is admitted once normal environment deletion reaches Destroy.
func (h *finalSafetyHarness) deleteBeforeConvergence(t *testing.T) {
	stack, environment := h.mutationEnvironment(t, "f-raced", false)
	expression := fmt.Sprintf("object.metadata.namespace != %q || object.metadata.name != %q || "+
		"(has(object.spec.desiredState) && object.spec.desiredState == 'Destroy') || "+
		"!has(object.status) || !has(object.status.lastConverged)", stack.Namespace, stack.Name)
	policyUID, bindingUID, _ := h.holdStatus(t, "hold-convergence", "infrastacks/status", expression,
		"QA gate is holding the convergence closure until normal Destroy.")

	plan := h.savedPlan(t, stack, "Reconcile")
	apply, job := h.activeApply(t, stack, plan)
	terminal := h.applyTerminal(t, &apply, &job)
	if apply.Status.ExecutionOutcome != "Succeeded" || !apply.Status.EvidenceCaptured || terminal["executionOutcome"] != "Succeeded" {
		t.Fatalf("original Apply failed to reach durable success: %v", apply.Status.Conditions)
	}
	if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(stack), stack); err != nil || stack.Status.LastConverged != nil {
		t.Fatalf("convergence write was not held before deletion: %v", err)
	}
	if !h.cloudState(t, stack, false)[stack.Spec.Variables.Values["bucket_name"]] {
		t.Fatal("the original approved Apply did not create its owned bucket")
	}
	recordGateEvidence(t, h.namespace, "f-raced-before-deletion", map[string]any{
		"policyUID": policyUID, "bindingUID": bindingUID, "stack": stack, "apply": apply, "jobUID": job.UID,
	})
	if err := h.kube.Delete(h.ctx, environment, client.Preconditions{UID: &environment.UID}); err != nil {
		t.Fatal(err)
	}
	destroy := h.savedPlan(t, stack, "Destroy")
	if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(stack), stack); err != nil {
		t.Fatal(err)
	}
	closure := stack.Status.LastConverged
	if stack.Spec.DesiredState != platform.DesiredStateDestroy || closure == nil ||
		closure.TerraformRunUID != string(apply.UID) || closure.Generation != apply.Spec.InfraStackGeneration ||
		closure.SourceClosureDigest != plan.Status.SourceBundleDigest {
		t.Fatal("Destroy did not reconstruct the exact successful Apply closure")
	}
	recordGateEvidence(t, h.namespace, "f-raced-reconstructed-destroy", map[string]any{"stack": stack, "destroyPlan": destroy})
	destroyApply, destroyJob := h.activeApply(t, stack, destroy)
	h.verifySuccessfulApply(t, destroyApply, destroyJob)
	h.await(t, "raced environment and stack normal finalizers", func() (bool, error) {
		envErr := h.kube.Get(h.ctx, client.ObjectKeyFromObject(environment), environment)
		stackErr := h.kube.Get(h.ctx, client.ObjectKeyFromObject(stack), stack)
		return apierrors.IsNotFound(envErr) && apierrors.IsNotFound(stackErr), client.IgnoreNotFound(envErr)
	})
	if h.cloudState(t, stack, false)[stack.Spec.Variables.Values["bucket_name"]] {
		t.Fatal("the owned bucket survived the verified Destroy")
	}
	h.removeRecoveryClass(t, environment)
	delete(h.remaining, stack.Name)
	t.Logf("closure reconstructed from successful Apply %s after fenced deletion, exact Destroy %s closed the fixture", apply.UID, destroyApply.UID)
}
