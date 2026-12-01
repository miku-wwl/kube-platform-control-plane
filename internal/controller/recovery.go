package controller

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path"
	"reflect"
	"regexp"
	"strings"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	"github.com/miku-wwl/kube-platform-control-plane/internal/artifacts"
	tf "github.com/miku-wwl/kube-platform-control-plane/internal/terraform"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const recoveryAnnotation = "platform.example.io/recovery-request"

var recoveryNonce = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,39}$`)

func (r *InfraStackReconciler) readAPI() client.Reader {
	if r.APIReader != nil {
		return r.APIReader
	}
	return r.Client
}

func (r *TerraformRunReconciler) readAPI() client.Reader {
	if r.APIReader != nil {
		return r.APIReader
	}
	return r.Client
}

func stackApplies(ctx context.Context, reader client.Reader, stack *platform.InfraStack) ([]*platform.TerraformRun, error) {
	var list platform.TerraformRunList
	if err := reader.List(ctx, &list, client.InNamespace(stack.Namespace)); err != nil {
		return nil, err
	}
	var applies []*platform.TerraformRun
	for i := range list.Items {
		run := &list.Items[i]
		if run.Spec.StackRef.Name == stack.Name && run.Spec.Operation == "Apply" && ownedBy(run, stack, "InfraStack") {
			applies = append(applies, run)
		}
	}
	return applies, nil
}

func mutationUncertain(run *platform.TerraformRun) bool {
	switch run.Status.ExecutionOutcome {
	case "Indeterminate":
		return true
	case "Failed":
		return run.Status.MutationClassification != "FailedPreMutation" || run.Status.MutationMayHaveOccurred
	case "Rejected":
		return run.Status.JobRef != nil || run.Status.MutationMayHaveOccurred
	}
	return false
}

func applyActive(run *platform.TerraformRun) bool {
	switch run.Status.ExecutionOutcome {
	case "Succeeded", "Failed", "Indeterminate", "Rejected":
		return false
	default:
		return true
	}
}

func recoveryFrontier(applies []*platform.TerraformRun) (uncertain, recovered *platform.TerraformRun, err error) {
	covered := make(map[string]bool)
	byUID := make(map[string]*platform.TerraformRun, len(applies))
	for _, run := range applies {
		byUID[string(run.UID)] = run
	}
	for _, run := range applies {
		source := run.Spec.Recovery
		if source == nil || (!mutationUncertain(run) && !run.Status.RecoveryVerified) {
			continue
		}
		parent := byUID[source.RunUID]
		if parent == nil || parent.Status.JobUID != source.JobUID || !mutationUncertain(parent) || parent.UID == run.UID {
			return nil, nil, fmt.Errorf("recovery history does not match its retained source")
		}
		covered[source.RunUID] = true
		if run.Status.ExecutionOutcome == "Succeeded" && run.Status.RecoveryVerified {
			recovered = run
		}
	}
	for _, run := range applies {
		if mutationUncertain(run) && !covered[string(run.UID)] {
			if uncertain != nil {
				return nil, nil, fmt.Errorf("multiple unrelated mutations require manual review")
			}
			uncertain = run
		}
	}
	return uncertain, recovered, nil
}

func recoveryRequested(stack *platform.InfraStack, uncertain *platform.TerraformRun) (string, bool) {
	request := stack.Annotations[recoveryAnnotation]
	uid, nonce, hasNonce := strings.Cut(request, "/")
	return request, uid != "" && uid == string(uncertain.UID) && (!hasNonce || recoveryNonce.MatchString(nonce))
}

func recoveryJobFinished(ctx context.Context, reader client.Reader, run *platform.TerraformRun) error {
	if run.Status.JobRef == nil || run.Status.JobUID == "" {
		return fmt.Errorf("the original runner Job identity is unavailable")
	}
	var job batchv1.Job
	if err := reader.Get(ctx, client.ObjectKey{Namespace: run.Namespace, Name: run.Status.JobRef.Name}, &job); err != nil {
		return fmt.Errorf("the original runner Job cannot be verified: %w", err)
	}
	if err := validateTerraformJobIdentity(run, &job); err != nil {
		return err
	}
	for _, condition := range job.Status.Conditions {
		if (condition.Type == batchv1.JobComplete || condition.Type == batchv1.JobFailed) && condition.Status == corev1.ConditionTrue && job.Status.Active == 0 && job.DeletionTimestamp.IsZero() {
			return nil
		}
	}
	return fmt.Errorf("the original runner Job has not reached a quiescent terminal state")
}

func buildRecoveryPlan(ctx context.Context, reader client.Reader, stack *platform.InfraStack, uncertain *platform.TerraformRun, request string) (*platform.TerraformRun, error) {
	if err := recoveryJobFinished(ctx, reader, uncertain); err != nil {
		return nil, err
	}
	source := &platform.RecoverySource{RunUID: string(uncertain.UID), JobUID: uncertain.Status.JobUID, PlanUID: uncertain.Spec.PlanRunUID, ReportDigest: uncertain.Spec.PlanReportDigest, Request: request}
	// A recovery attempt may itself have an uncertain outcome. Keep the original
	// complete inventory while advancing the runner Job that must be quiescent.
	if uncertain.Spec.Recovery != nil {
		source.PlanUID = uncertain.Spec.Recovery.PlanUID
		source.ReportDigest = uncertain.Spec.Recovery.ReportDigest
	}
	if source.PlanUID == "" || source.ReportDigest == "" || uncertain.Spec.Source.Type != tf.SourceRetainedBundle ||
		uncertain.Spec.Source.Digest == "" || uncertain.Spec.Source.Ref == "" || uncertain.Spec.BackendConfigArtifactDigest == "" ||
		uncertain.Spec.BackendConfigArtifactRef == "" || uncertain.Spec.Workspace != stack.Spec.Workspace ||
		len(uncertain.Spec.VariableSecretRefs) != 0 || len(uncertain.Spec.VariableSecretVariables) != 0 {
		return nil, fmt.Errorf("retained recovery closure, workspace or input identity is incomplete")
	}
	current, err := resolveExecutionProfile(ctx, reader, stack.Namespace, stack.Spec.ExecutionProfile)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(current, uncertain.Spec.ExecutionProfile) ||
		uncertain.Spec.Executor.Image != stack.Spec.Executor.Image ||
		uncertain.Spec.InfrastructureExecutionIdentityDigest != digestIdentity(stack.Spec.InfrastructureExecutionIdentity) ||
		uncertain.Spec.RuntimeTargetIdentityDigest != digestIdentity(stack.Spec.RuntimeTargetIdentity) ||
		uncertain.Spec.TargetConnectionProfileDigest != digestIdentity(stack.Spec.TargetConnectionProfile) ||
		uncertain.Spec.RunnerServiceAccountIdentityDigest != stack.Spec.RunnerServiceAccountIdentityDigest {
		return nil, fmt.Errorf("the current execution or target identity differs from the retained recovery closure")
	}
	var backend corev1.ConfigMap
	if err := reader.Get(ctx, client.ObjectKey{Namespace: stack.Namespace, Name: stack.Spec.Backend.ConfigRef.Name}, &backend); err != nil {
		return nil, err
	}
	if fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(backend.Data["backend.hcl"]))) != uncertain.Spec.BackendConfigArtifactDigest {
		return nil, fmt.Errorf("current backend configuration differs from the retained recovery closure")
	}
	id := strings.TrimPrefix(digestIdentity(source), "sha256:")
	name := boundedResourceName(fmt.Sprintf("%s-recovery-%d-%s", stack.Name, stack.Generation, id[:16]))
	plan := buildDestroyPlanRun(stack, uncertain, name)
	plan.Spec.Recovery = source
	plan.Spec.SourceClosureDigest = uncertain.Spec.Source.Digest
	plan.Spec.ExecutionContextDigest = digestIdentity([]string{planContextDigest(stack.Spec, current), digestIdentity(source)})
	plan.Spec.TargetDiscoveryRef = ""
	plan.Spec.TargetDiscoveryDigest = ""
	return plan, nil
}

func (r *InfraStackReconciler) recoveryCondition(ctx context.Context, stack *platform.InfraStack, reason, message string) (ctrl.Result, error) {
	result, err := r.setStackCondition(ctx, stack, lifecycleCondition(stack.Generation, metav1.ConditionUnknown, reason, message), false)
	if err == nil {
		result.RequeueAfter = lifecycleRequeue
	}
	return result, err
}

func (r *InfraStackReconciler) reconcileRecovery(ctx context.Context, stack *platform.InfraStack, uncertain *platform.TerraformRun, destroy bool) (ctrl.Result, error) {
	request, requested := recoveryRequested(stack, uncertain)
	if !requested || !stack.Spec.MutationFence {
		return r.recoveryCondition(ctx, stack, "RecoveryRequired", fmt.Sprintf("Mutation outcome is uncertain. A fenced recovery request for Run UID %s is required.", uncertain.UID))
	}
	desired, err := buildRecoveryPlan(ctx, r.readAPI(), stack, uncertain, request)
	if err != nil {
		return r.recoveryCondition(ctx, stack, "RecoveryRequired", err.Error())
	}
	if !destroy {
		return r.recoveryCondition(ctx, stack, "RecoveryRuntimePruneAllowed", "The original Job is quiescent. Waiting for normal runtime finalization before recovery planning.")
	}
	var plan platform.TerraformRun
	if err := r.readAPI().Get(ctx, client.ObjectKeyFromObject(desired), &plan); apierrors.IsNotFound(err) {
		if err := ctrl.SetControllerReference(stack, desired, r.Scheme); err != nil {
			return ctrl.Result{}, err
		}
		if err := r.Create(ctx, desired); err != nil && !apierrors.IsAlreadyExists(err) {
			return ctrl.Result{}, err
		}
		return r.recoveryCondition(ctx, stack, "RecoveryObserving", "Reading backend and infrastructure before producing an immutable recovery Plan.")
	} else if err != nil {
		return ctrl.Result{}, err
	}
	if !ownedBy(&plan, stack, "InfraStack") || !reflect.DeepEqual(plan.Spec, desired.Spec) {
		return r.recoveryCondition(ctx, stack, "RecoveryRequired", "The recovery Plan identity differs from the retained request.")
	}
	if planAttemptStale(&plan) {
		return r.recoveryCondition(ctx, stack, "RecoveryRequired", "The recovery Plan failed or expired. Inspect its evidence and submit a new observation request with a new nonce.")
	}
	return r.reconcilePlanResult(ctx, stack, &plan, true)
}

func validateRecoveryProof(ctx context.Context, store *artifacts.Store, run *platform.TerraformRun, result runnerTerminalResult) error {
	proof := result.Recovery
	if proof == nil || proof.RunUID != run.Spec.Recovery.RunUID || proof.JobUID != run.Spec.Recovery.JobUID ||
		proof.Workspace != run.Spec.Workspace || proof.Backend != run.Spec.BackendConfigArtifactDigest ||
		proof.State.Lineage == "" || proof.State.Digest == "" || len(proof.Buckets) == 0 {
		return fmt.Errorf("terminal recovery observation identity is incomplete")
	}
	reportRef := artifacts.Ref{Key: result.PlanReportRef, Digest: result.PlanReportDigest}
	if run.Spec.Operation == "Apply" {
		reportRef = artifacts.Ref{Key: run.Spec.PlanReportRef, Digest: run.Spec.PlanReportDigest}
	}
	content, err := store.GetVerified(ctx, reportRef)
	if err != nil {
		return err
	}
	var report tf.RecoveryPlanReport
	if json.Unmarshal(content, &report) != nil || report.PlanDigest != result.PlanDigest || report.Recovery == nil {
		return fmt.Errorf("saved recovery Plan report is inconsistent")
	}
	if run.Spec.Operation == "Plan" {
		if !reflect.DeepEqual(report.Recovery, proof) || report.State != proof.State {
			return fmt.Errorf("recovery Plan report differs from the terminal observation")
		}
		return nil
	}
	if proof.State.Lineage != report.Recovery.State.Lineage || proof.State.Serial < report.Recovery.State.Serial ||
		(proof.State.Serial == report.Recovery.State.Serial && proof.State.Digest != report.Recovery.State.Digest) || len(proof.Buckets) != len(report.Recovery.Buckets) {
		return fmt.Errorf("recovery result differs from the approved state lineage or scope")
	}
	for index, bucket := range proof.Buckets {
		if bucket.Name != report.Recovery.Buckets[index].Name || bucket.Tracked || bucket.Exists {
			return fmt.Errorf("recovery terminal evidence does not prove absence of the approved scope")
		}
	}
	return nil
}

func (r *TerraformRunReconciler) validateRecoveryRequest(ctx context.Context, stack *platform.InfraStack, plan *platform.TerraformRun, skipUID string) error {
	reader := r.readAPI()
	applies, err := stackApplies(ctx, reader, stack)
	if err != nil {
		return err
	}
	for _, run := range applies {
		if string(run.UID) != skipUID && applyActive(run) {
			return fmt.Errorf("another mutation is already active for this InfraStack")
		}
	}
	uncertain, recovered, err := recoveryFrontier(applies)
	if err != nil {
		return err
	}
	if plan.Spec.Recovery == nil {
		if uncertain != nil || recovered != nil {
			return fmt.Errorf("mutation fence requires a recovery Plan for this lineage")
		}
		return nil
	}
	if uncertain == nil || recovered != nil || !stack.Spec.MutationFence ||
		(stack.Spec.DesiredState != platform.DesiredStateDestroy && stack.DeletionTimestamp.IsZero()) {
		return fmt.Errorf("a current uncertain deletion is required for recovery")
	}
	request, ok := recoveryRequested(stack, uncertain)
	if !ok {
		return fmt.Errorf("recovery request is no longer current")
	}
	expected, err := buildRecoveryPlan(ctx, reader, stack, uncertain, request)
	if err != nil {
		return err
	}
	if plan.Name != expected.Name || !ownedBy(plan, stack, "InfraStack") || !reflect.DeepEqual(plan.Spec, expected.Spec) {
		return fmt.Errorf("recovery Plan does not match the current observation request")
	}
	return nil
}

func verifyRecoveredRun(ctx context.Context, store *artifacts.Store, run *platform.TerraformRun) error {
	if !run.Status.RecoveryVerified {
		return fmt.Errorf("durable recovery terminal evidence is missing")
	}
	return verifySuccessfulRun(ctx, store, run)
}

func verifySuccessfulRun(ctx context.Context, store *artifacts.Store, run *platform.TerraformRun) error {
	ref := artifacts.Ref{Key: run.Status.TerminalResultRef, Digest: run.Status.TerminalResultDigest}
	if ref.Key != path.Join("runs", string(run.UID), "terminal-result.json") || ref.Digest == "" {
		return fmt.Errorf("durable successful terminal evidence is missing")
	}
	content, err := store.GetVerified(ctx, ref)
	if err != nil {
		return err
	}
	var result runnerTerminalResult
	if json.Unmarshal(content, &result) != nil || result.ExecutionOutcome != "Succeeded" || !result.ArtifactsReady {
		return fmt.Errorf("durable successful terminal evidence is invalid")
	}
	return verifyTerminalEvidence(ctx, store, run, result, nil)
}
