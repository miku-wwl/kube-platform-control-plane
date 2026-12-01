package controller

import (
	"context"
	"fmt"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	"github.com/miku-wwl/kube-platform-control-plane/internal/artifacts"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func latestConvergedApply(applies []*platform.TerraformRun, closure *platform.LastConvergedSourceClosure) *platform.TerraformRun {
	var latest *platform.TerraformRun
	for _, run := range applies {
		if run.Spec.PlanMode != "Reconcile" || run.Status.ExecutionOutcome != "Succeeded" ||
			(closure != nil && run.Spec.InfraStackGeneration <= closure.Generation) {
			continue
		}
		if latest == nil || run.Spec.InfraStackGeneration > latest.Spec.InfraStackGeneration ||
			(run.Spec.InfraStackGeneration == latest.Spec.InfraStackGeneration && run.Status.TerminalFinishedAt != nil &&
				(latest.Status.TerminalFinishedAt == nil || run.Status.TerminalFinishedAt.After(latest.Status.TerminalFinishedAt.Time))) {
			latest = run
		}
	}
	return latest
}

func (r *InfraStackReconciler) reconstructConvergence(ctx context.Context, stack *platform.InfraStack, apply *platform.TerraformRun) (*platform.LastConvergedSourceClosure, error) {
	if !apply.Status.EvidenceCaptured || !apply.Status.ArtifactsReady || apply.Status.JobUID == "" ||
		apply.Spec.Workspace != stack.Spec.Workspace ||
		apply.Spec.InfrastructureExecutionIdentityDigest != digestIdentity(stack.Spec.InfrastructureExecutionIdentity) ||
		apply.Spec.RuntimeTargetIdentityDigest != digestIdentity(stack.Spec.RuntimeTargetIdentity) ||
		apply.Spec.TargetConnectionProfileDigest != digestIdentity(stack.Spec.TargetConnectionProfile) {
		return nil, fmt.Errorf("successful Apply lacks evidence for the current stack identity")
	}
	store, err := artifacts.NewS3StoreWithKMS(r.ArtifactEndpoint, r.ArtifactRegion, r.ArtifactBucket, r.ArtifactKMSKeyID)
	if err != nil {
		return nil, err
	}
	if err := verifySuccessfulRun(ctx, store, apply); err != nil {
		return nil, err
	}
	var runs platform.TerraformRunList
	if err := r.readAPI().List(ctx, &runs, client.InNamespace(stack.Namespace)); err != nil {
		return nil, err
	}
	for i := range runs.Items {
		plan := &runs.Items[i]
		if string(plan.UID) != apply.Spec.PlanRunUID {
			continue
		}
		if !ownedBy(plan, stack, "InfraStack") || plan.Spec.Operation != "Plan" ||
			plan.Status.PlanRef != apply.Spec.PlanRef || plan.Status.PlanDigest != apply.Spec.PlanDigest ||
			plan.Status.PlanReportRef != apply.Spec.PlanReportRef || plan.Status.PlanReportDigest != apply.Spec.PlanReportDigest ||
			plan.Status.SourceBundleDigest != apply.Spec.Source.Digest || plan.Status.ResolvedBackendConfigDigest != apply.Spec.BackendConfigArtifactDigest {
			return nil, fmt.Errorf("successful Apply does not match its retained Plan")
		}
		if _, err := r.verifyTargetDiscovery(ctx, stack, apply); err != nil {
			return nil, err
		}
		closure, ok := convergenceClosure(stack, plan, apply)
		if !ok {
			return nil, fmt.Errorf("successful Apply is missing its full convergence evidence")
		}
		closure.Generation = apply.Spec.InfraStackGeneration
		return closure, nil
	}
	return nil, fmt.Errorf("successful Apply's original Plan UID is unavailable")
}
