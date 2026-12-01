package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	platformv1alpha1 "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	"github.com/miku-wwl/kube-platform-control-plane/internal/artifacts"
	targetresolver "github.com/miku-wwl/kube-platform-control-plane/internal/target"
	terraformexec "github.com/miku-wwl/kube-platform-control-plane/internal/terraform"
)

const (
	infraStackFinalizer = "platform.example.io/infrastack-finalizer"
	planValidity        = time.Hour
	lifecycleRequeue    = time.Second
)

// +kubebuilder:rbac:groups=platform.example.io,resources=infrastacks,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=platform.example.io,resources=infrastacks/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=platform.example.io,resources=infrastacks/finalizers,verbs=update
// +kubebuilder:rbac:groups=platform.example.io,resources=terraformruns,verbs=get;list;watch;create;delete;update;patch
// +kubebuilder:rbac:groups=platform.example.io,resources=changeapprovals,verbs=get;list;watch
type InfraStackReconciler struct {
	client.Client
	APIReader        client.Reader
	Scheme           *runtime.Scheme
	ArtifactEndpoint string
	ArtifactRegion   string
	ArtifactBucket   string
	ArtifactKMSKeyID string
	TargetVerifier   targetresolver.TargetVerifier
}

func (r *InfraStackReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var object platformv1alpha1.InfraStack
	if err := r.Get(ctx, req.NamespacedName, &object); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if object.DeletionTimestamp.IsZero() && !containsString(object.Finalizers, infraStackFinalizer) {
		object.Finalizers = append(object.Finalizers, infraStackFinalizer)
		if err := r.Update(ctx, &object); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	destroy := object.Spec.DesiredState == platformv1alpha1.DesiredStateDestroy || !object.DeletionTimestamp.IsZero()
	if destroy {
		if !object.Spec.MutationFence {
			object.Spec.MutationFence = true
			if err := r.Update(ctx, &object); err != nil {
				return ctrl.Result{}, err
			}
			return ctrl.Result{RequeueAfter: lifecycleRequeue}, nil
		}
		return r.reconcileDestroy(ctx, &object)
	}
	applies, err := stackApplies(ctx, r.readAPI(), &object)
	if err != nil {
		return ctrl.Result{}, err
	}
	uncertain, _, err := recoveryFrontier(applies)
	if err != nil {
		return r.recoveryCondition(ctx, &object, "RecoveryRequired", err.Error())
	}
	if uncertain != nil {
		return r.reconcileRecovery(ctx, &object, uncertain, false)
	}
	for _, apply := range applies {
		if applyActive(apply) {
			return r.recoveryCondition(ctx, &object, "Applying", "Waiting for the admitted Terraform mutation to reach a terminal result.")
		}
	}
	if object.Spec.MutationFence {
		return r.setStackCondition(ctx, &object, lifecycleCondition(object.Generation, metav1.ConditionFalse, "MutationFence", "Infrastructure mutation is closed by the durable deletion fence."), false)
	}
	return r.reconcilePresent(ctx, &object)
}

func (r *InfraStackReconciler) reconcilePresent(ctx context.Context, object *platformv1alpha1.InfraStack) (ctrl.Result, error) {
	child, err := r.ensurePlanRun(ctx, object, false)
	if err != nil {
		return ctrl.Result{}, err
	}
	return r.reconcilePlanResult(ctx, object, child, false)
}

func (r *InfraStackReconciler) reconcileDestroy(ctx context.Context, object *platformv1alpha1.InfraStack) (ctrl.Result, error) {
	condition := findCondition(object.Status.Conditions, ConditionReady)
	if condition != nil && condition.Status == metav1.ConditionTrue && condition.Reason == "InfrastructureRemoved" {
		// Kubernetes may advance metadata.generation when it assigns a deletion
		// timestamp. Bind that transition to the same already-proven spec.
		if condition.ObservedGeneration == object.Generation || (!object.DeletionTimestamp.IsZero() &&
			object.Status.RemovalSpecDigest == digestIdentity(object.Spec)) {
			condition.ObservedGeneration = object.Generation
			return r.setStackCondition(ctx, object, *condition, true)
		}
	}
	applies, err := stackApplies(ctx, r.readAPI(), object)
	if err != nil {
		return ctrl.Result{}, err
	}
	for _, apply := range applies {
		if applyActive(apply) {
			return r.recoveryCondition(ctx, object, "DeletionHeld", "Destroy is waiting for the admitted Apply to reach a terminal classification.")
		}
	}
	uncertain, recovered, err := recoveryFrontier(applies)
	if err != nil {
		return r.recoveryCondition(ctx, object, "RecoveryRequired", err.Error())
	}
	if uncertain != nil {
		return r.reconcileRecovery(ctx, object, uncertain, true)
	}
	if recovered != nil {
		if recovered.Spec.InfraStackGeneration != object.Generation {
			return r.recoveryCondition(ctx, object, "RecoveryRequired", "The InfraStack changed since the approved recovery execution.")
		}
		store, err := artifacts.NewS3StoreWithKMS(r.ArtifactEndpoint, r.ArtifactRegion, r.ArtifactBucket, r.ArtifactKMSKeyID)
		if err != nil {
			return ctrl.Result{}, err
		}
		if err := verifyRecoveredRun(ctx, store, recovered); err != nil {
			return r.recoveryCondition(ctx, object, "RecoveryRequired", err.Error())
		}
		return r.setStackCondition(ctx, object, lifecycleCondition(object.Generation, metav1.ConditionTrue, "InfrastructureRemoved", "The approved recovery proved that the retained infrastructure is absent."), true)
	}
	if completed := latestConvergedApply(applies, object.Status.LastConverged); completed != nil {
		closure, err := r.reconstructConvergence(ctx, object, completed)
		if err != nil {
			return r.recoveryCondition(ctx, object, "RecoveryRequired", err.Error())
		}
		status := object.Status
		status.LastConverged = closure
		status.ConvergenceEvidenceRef = completed.Status.TerminalResultRef
		status.ConvergenceEvidenceDigest = completed.Status.TerminalResultDigest
		if err := r.updateStackStatus(ctx, object, status); err != nil {
			return ctrl.Result{}, err
		}
	}
	var applied platformv1alpha1.TerraformRun
	if object.Status.LastConverged == nil {
		if object.Status.LastAppliedRunRef == nil || object.Status.LastAppliedRunRef.Name == "" {
			for _, run := range applies {
				if run.Status.ExecutionOutcome == "Rejected" && run.Status.JobRef == nil && !run.Status.MutationMayHaveOccurred ||
					run.Status.ExecutionOutcome == "Failed" && run.Status.MutationClassification == "FailedPreMutation" && !run.Status.MutationMayHaveOccurred {
					continue
				}
				return r.recoveryCondition(ctx, object, "RecoveryRequired", "Destroy requires evidence for an Apply that may have changed infrastructure.")
			}
			return r.setStackCondition(ctx, object, lifecycleCondition(object.Generation, metav1.ConditionTrue, "InfrastructureRemoved", "No successful Apply exists; Terraform infrastructure was never admitted."), true)
		}
		return r.setStackCondition(ctx, object, lifecycleCondition(object.Generation, metav1.ConditionFalse, "RecoveryRequired", "The last successful convergence closure is unavailable; refusing to guess a Destroy source."), false)
	}
	retained := retainedRunFromClosure(object, object.Status.LastConverged)
	if retained == nil {
		return r.setStackCondition(ctx, object, lifecycleCondition(object.Generation, metav1.ConditionFalse, "RecoveryRequired", "Retained execution snapshot is invalid."), false)
	}
	applied = *retained

	child, err := r.ensurePlanRun(ctx, object, true, &applied)
	if err != nil {
		return ctrl.Result{}, err
	}
	result, err := r.reconcilePlanResult(ctx, object, child, true)
	if err != nil || result.Requeue || result.RequeueAfter > 0 {
		return result, err
	}
	condition = findCondition(object.Status.Conditions, ConditionReady)
	if condition == nil || condition.Status != metav1.ConditionTrue || condition.Reason != "InfrastructureRemoved" {
		return ctrl.Result{RequeueAfter: lifecycleRequeue}, nil
	}
	if !object.DeletionTimestamp.IsZero() && containsString(object.Finalizers, infraStackFinalizer) {
		return r.setStackCondition(ctx, object, *condition, true)
	}
	return ctrl.Result{}, nil
}

func (r *InfraStackReconciler) ensurePlanRun(ctx context.Context, stack *platformv1alpha1.InfraStack, destroy bool, applied ...*platformv1alpha1.TerraformRun) (*platformv1alpha1.TerraformRun, error) {
	var runs platformv1alpha1.TerraformRunList
	if err := r.List(ctx, &runs, client.InNamespace(stack.Namespace)); err != nil {
		return nil, err
	}
	planMode := "Reconcile"
	if destroy {
		planMode = "Destroy"
	}
	var candidate *platformv1alpha1.TerraformRun
	for index := range runs.Items {
		item := &runs.Items[index]
		if item.Spec.StackRef.Name != stack.Name || item.Spec.Operation != "Plan" || item.Spec.Recovery != nil || item.Spec.PlanMode != planMode || item.Spec.InfraStackGeneration != stack.Generation {
			continue
		}
		if hasForeignController(item, stack, "InfraStack") {
			return nil, fmt.Errorf("TerraformRun %q is owned by another InfraStack", item.Name)
		}
		if candidate == nil || item.CreationTimestamp.After(candidate.CreationTimestamp.Time) {
			candidate = item
		}
	}
	if candidate != nil && (!planAttemptStale(candidate) || planRetryDeferred(candidate)) {
		if stack.UID != "" && !ownedBy(candidate, stack, "InfraStack") {
			if err := ctrl.SetControllerReference(stack, candidate, r.Scheme); err != nil {
				return nil, err
			}
			if err := r.Update(ctx, candidate); err != nil {
				return nil, err
			}
		}
		return candidate, nil
	}
	if candidate != nil {
		candidate.Status.ExecutionOutcome = "Superseded"
		candidate.Status.ObservedGeneration = candidate.Generation
		candidate.Status.Conditions = []metav1.Condition{executionCondition(candidate.Generation, metav1.ConditionFalse, "Superseded", "A stale or failed Plan attempt was superseded by a fresh immutable attempt.")}
		if err := r.Status().Update(ctx, candidate); err != nil {
			return nil, err
		}
	}
	if destroy && len(applied) != 1 {
		return nil, fmt.Errorf("destroy PlanRun requires the last successful convergence closure")
	}
	name := planRunName(stack.Name, stack.Generation)
	if destroy {
		name = destroyPlanRunName(stack.Name, stack.Generation)
	}
	if candidate != nil {
		name = planAttemptName(stack.Name, stack.Generation, destroy)
	}
	var child platformv1alpha1.TerraformRun
	if destroy {
		child = *buildDestroyPlanRun(stack, applied[0], name)
	} else {
		child = *buildPlanRun(stack, name)
	}
	profile, err := resolveExecutionProfile(ctx, r.Client, stack.Namespace, child.Spec.ExecutionProfile)
	if err != nil {
		return nil, err
	}
	child.Spec.ExecutionProfile = profile
	child.Spec.Inputs, err = terraformexec.BindModuleInputs(child.Spec.Inputs, profile, child.Spec.InfrastructureExecutionRoleARN)
	if err != nil {
		return nil, err
	}
	if !destroy {
		child.Spec.ExecutionContextDigest = planContextDigest(stack.Spec, profile)
		child.Spec.EffectivePlanInputDigest = child.Spec.ExecutionContextDigest
	}
	if err := ctrl.SetControllerReference(stack, &child, r.Scheme); err != nil {
		return nil, err
	}
	if err := r.Create(ctx, &child); err != nil {
		return nil, err
	}
	return &child, nil
}

func planAttemptStale(run *platformv1alpha1.TerraformRun) bool {
	if run == nil {
		return true
	}
	switch run.Status.ExecutionOutcome {
	case "Failed", "Indeterminate", "Rejected", "Expired", "Superseded":
		return true
	}
	return run.Status.PlanExpiresAt != nil && !time.Now().Before(run.Status.PlanExpiresAt.Time)
}

func planRetryDeferred(run *platformv1alpha1.TerraformRun) bool {
	switch run.Status.ExecutionOutcome {
	case "Rejected", "Failed", "Indeterminate":
		condition := findCondition(run.Status.Conditions, ConditionReady)
		return condition != nil && time.Since(condition.LastTransitionTime.Time) < 10*time.Second
	}
	return false
}

func planAttemptName(stackName string, generation int64, destroy bool) string {
	suffix := "plan"
	if destroy {
		suffix = "destroy-plan"
	}
	return boundedResourceName(fmt.Sprintf("%s-%s-%d-attempt-%d", stackName, suffix, generation, time.Now().UnixNano()))
}

func (r *InfraStackReconciler) reconcilePlanResult(ctx context.Context, stack *platformv1alpha1.InfraStack, plan *platformv1alpha1.TerraformRun, destroy bool) (ctrl.Result, error) {
	status := stack.Status
	status.ObservedGeneration = stack.Generation
	if stack.Status.ObservedGeneration != stack.Generation {
		status.DiscoveredRuntimeTargetIdentity = nil
		status.DiscoveredTargetConnectionProfile = nil
		status.TargetDiscoveryRef = ""
		status.TargetDiscoveryDigest = ""
	}
	status.LatestPlanRunRef = &corev1.LocalObjectReference{Name: plan.Name}

	condition := lifecycleCondition(stack.Generation, metav1.ConditionFalse, "PlanPending", "Terraform PlanRun is pending.")
	outcome := plan.Status.ExecutionOutcome
	if plan.Spec.Recovery != nil && plan.RequiresApproval() {
		outcome = "ChangesPresent"
	}
	switch outcome {
	case "NoChange":
		if destroy {
			if !runEvidenceReady(plan) {
				condition = lifecycleCondition(stack.Generation, metav1.ConditionFalse, "DestroyEvidencePending", "Terraform Destroy Plan is terminal, but durable evidence is incomplete.")
			} else {
				condition = lifecycleCondition(stack.Generation, metav1.ConditionTrue, "InfrastructureRemoved", "Terraform Destroy plan has no changes; infrastructure is already absent.")
			}
		} else {
			discovery, discoveryErr := r.verifyTargetDiscovery(ctx, stack, plan)
			closure, ok := convergenceClosure(stack, plan, plan)
			if discoveryErr != nil {
				ok = false
				condition = lifecycleCondition(stack.Generation, metav1.ConditionFalse, "TargetDiscoveryRejected", discoveryErr.Error())
			}
			if !ok {
				if discoveryErr == nil {
					condition = lifecycleCondition(stack.Generation, metav1.ConditionFalse, "ConvergenceEvidencePending", "Terraform reported NoChange, but durable source/backend/terminal evidence is incomplete.")
				}
			} else {
				status.LastConverged = closure
				status.ConvergenceEvidenceRef = plan.Status.TerminalResultRef
				status.ConvergenceEvidenceDigest = plan.Status.TerminalResultDigest
				status.TargetDiscoveryRef = plan.Status.TargetDiscoveryRef
				status.TargetDiscoveryDigest = plan.Status.TargetDiscoveryDigest
				setDiscoveredTarget(&status, discovery)
				condition = lifecycleCondition(stack.Generation, metav1.ConditionTrue, "InfrastructureReady", "Terraform plan has no changes and durable convergence evidence is present.")
			}
		}
	case "ChangesPresent":
		condition = lifecycleCondition(stack.Generation, metav1.ConditionFalse, "WaitingApproval", "Terraform plan contains changes and is waiting for a valid ChangeApproval.")
		approval, found, err := r.validApprovalForPlan(ctx, plan)
		if err != nil {
			return ctrl.Result{}, err
		}
		if found {
			if plan.Status.PlanDigest == "" || plan.Status.SourceBundleRef == "" || plan.Status.SourceBundleDigest == "" || !planEvidenceReady(plan) {
				condition = lifecycleCondition(stack.Generation, metav1.ConditionFalse, "PlanArtifactsPending", "A valid approval exists, but immutable plan/source artifacts are not ready.")
			} else {
				apply, applyErr := r.ensureApplyRun(ctx, stack, plan, approval)
				if applyErr != nil {
					condition = lifecycleCondition(stack.Generation, metav1.ConditionFalse, "ApplyBlocked", applyErr.Error())
				} else {
					if err := validateApplyAdmission(stack, plan, approval); err != nil {
						condition = lifecycleCondition(stack.Generation, metav1.ConditionFalse, "ApplyBlocked", err.Error())
						break
					}
					if stack.Spec.MutationFence && !destroy {
						condition = lifecycleCondition(stack.Generation, metav1.ConditionFalse, "MutationFence", "Apply admission is closed by the durable mutation fence.")
						break
					}
					condition = applyCondition(stack.Generation, apply, destroy)
					if !destroy && apply.Status.ExecutionOutcome == "Succeeded" {
						status.LastAppliedRunRef = &corev1.LocalObjectReference{Name: apply.Name}
						status.LastAppliedSourceBundleRef = apply.Status.SourceBundleRef
						status.LastAppliedSourceBundleDigest = apply.Status.SourceBundleDigest
						if status.LastAppliedSourceBundleRef == "" && apply.Spec.Source.Type == terraformexec.SourceRetainedBundle {
							status.LastAppliedSourceBundleRef = apply.Spec.Source.Ref
							status.LastAppliedSourceBundleDigest = apply.Spec.Source.Digest
						}
						closure, ok := convergenceClosure(stack, plan, apply)
						discovery, discoveryErr := r.verifyTargetDiscovery(ctx, stack, apply)
						if discoveryErr != nil {
							ok = false
							condition = lifecycleCondition(stack.Generation, metav1.ConditionFalse, "TargetDiscoveryRejected", discoveryErr.Error())
						}
						if !ok {
							if condition.Reason != "TargetDiscoveryRejected" {
								condition = lifecycleCondition(stack.Generation, metav1.ConditionFalse, "ConvergenceEvidencePending", "Terraform Apply succeeded, but durable convergence evidence is incomplete.")
							}
						} else {
							status.LastConverged = closure
							status.ConvergenceEvidenceRef = apply.Status.TerminalResultRef
							status.ConvergenceEvidenceDigest = apply.Status.TerminalResultDigest
							status.TargetDiscoveryRef = apply.Status.TargetDiscoveryRef
							status.TargetDiscoveryDigest = apply.Status.TargetDiscoveryDigest
							setDiscoveredTarget(&status, discovery)
						}
					}
				}
			}
		}
	case "Failed":
		condition = lifecycleCondition(stack.Generation, metav1.ConditionFalse, "PlanFailed", "Terraform PlanRun failed.")
	case "Indeterminate":
		condition = lifecycleCondition(stack.Generation, metav1.ConditionUnknown, "PlanIndeterminate", "Terraform PlanRun ended without a trusted terminal result.")
	default:
		if plan.Status.JobRef != nil {
			condition = lifecycleCondition(stack.Generation, metav1.ConditionFalse, "PlanRunning", "Terraform PlanRun is executing.")
		}
	}

	if condition.Status == metav1.ConditionTrue && condition.Reason == "InfrastructureRemoved" {
		status.RemovalSpecDigest = digestIdentity(stack.Spec)
	}
	status.Conditions = []metav1.Condition{stableCondition(findCondition(stack.Status.Conditions, ConditionReady), stack.Generation, condition.Status, condition.Reason, condition.Message)}
	if err := r.updateStackStatus(ctx, stack, status); err != nil {
		return ctrl.Result{}, err
	}
	if condition.Status != metav1.ConditionTrue {
		return ctrl.Result{RequeueAfter: lifecycleRequeue}, nil
	}
	return ctrl.Result{}, nil
}

func (r *InfraStackReconciler) validApprovalForPlan(ctx context.Context, plan *platformv1alpha1.TerraformRun) (*platformv1alpha1.ChangeApproval, bool, error) {
	var approvals platformv1alpha1.ChangeApprovalList
	if err := r.List(ctx, &approvals, client.InNamespace(plan.Namespace)); err != nil {
		return nil, false, err
	}
	now := time.Now()
	for index := range approvals.Items {
		approval := &approvals.Items[index]
		if approval.Spec.PlanRunRef.Name != plan.Name || approval.Spec.PlanRunUID != string(plan.UID) {
			continue
		}
		if approval.Spec.PlanDigest != plan.Status.PlanDigest || approval.Spec.ExecutionContextDigest != plan.Spec.ExecutionContextDigest || approval.Spec.EffectivePlanInputDigest != plan.Status.EffectivePlanInputDigest || approval.Spec.PlanReportRef != plan.Status.PlanReportRef || approval.Spec.PlanReportDigest != plan.Status.PlanReportDigest {
			continue
		}
		if plan.Status.PlanExpiresAt == nil || !now.Before(plan.Status.PlanExpiresAt.Time) {
			continue
		}
		return approval, true, nil
	}
	return nil, false, nil
}

func (r *InfraStackReconciler) ensureApplyRun(ctx context.Context, stack *platformv1alpha1.InfraStack, plan *platformv1alpha1.TerraformRun, approval *platformv1alpha1.ChangeApproval) (*platformv1alpha1.TerraformRun, error) {
	if err := validateApplyAdmission(stack, plan, approval); err != nil {
		return nil, err
	}
	var runs platformv1alpha1.TerraformRunList
	if err := r.List(ctx, &runs, client.InNamespace(stack.Namespace)); err != nil {
		return nil, err
	}
	for index := range runs.Items {
		candidate := &runs.Items[index]
		if candidate.Spec.StackRef.Name == stack.Name && candidate.Spec.Operation == "Apply" && candidate.Spec.PlanRunUID == string(plan.UID) {
			if !ownedBy(candidate, stack, "InfraStack") {
				return nil, fmt.Errorf("Apply run has a foreign owner")
			}
			return candidate, nil
		}
	}
	apply := buildApplyRun(stack, plan, approval, applyRunName(plan.Name, string(plan.UID)))
	if err := ctrl.SetControllerReference(stack, apply, r.Scheme); err != nil {
		return nil, err
	}
	if err := r.Create(ctx, apply); err != nil {
		if apierrors.IsAlreadyExists(err) {
			var existing platformv1alpha1.TerraformRun
			if getErr := r.Get(ctx, client.ObjectKey{Name: apply.Name, Namespace: apply.Namespace}, &existing); getErr == nil {
				if !ownedBy(&existing, stack, "InfraStack") || !reflect.DeepEqual(existing.Spec, apply.Spec) {
					return nil, fmt.Errorf("existing Apply run identity does not match frozen execution")
				}
				return &existing, nil
			}
		}
		return nil, err
	}
	return apply, nil
}

func validateApplyAdmission(stack *platformv1alpha1.InfraStack, plan *platformv1alpha1.TerraformRun, approval *platformv1alpha1.ChangeApproval) error {
	if stack == nil || plan == nil || approval == nil {
		return fmt.Errorf("stack, PlanRun, and ChangeApproval are required")
	}
	if stack.Spec.MutationFence && plan.Spec.PlanMode != "Destroy" {
		return fmt.Errorf("mutation fence is set")
	}
	if !plan.RequiresApproval() || !planEvidenceReady(plan) {
		return fmt.Errorf("only a verified approval-eligible Plan can authorize Apply")
	}
	if approval.Spec.PlanRunRef.Name != plan.Name || plan.Namespace != stack.Namespace || approval.Namespace != plan.Namespace || plan.Spec.StackRef.Name != stack.Name || plan.Spec.InfraStackGeneration != stack.Generation {
		return fmt.Errorf("Plan/approval stack, namespace or generation mismatch")
	}
	if plan.Spec.Recovery != nil && (plan.Spec.PlanMode != "Destroy" || !stack.Spec.MutationFence || stack.Annotations[recoveryAnnotation] != plan.Spec.Recovery.Request) {
		return fmt.Errorf("recovery request or deletion fence changed since Plan")
	}
	if plan.Spec.PlanMode != "Destroy" && plan.Spec.ExecutionContextDigest != planContextDigest(stack.Spec, plan.Spec.ExecutionProfile) {
		return fmt.Errorf("source, inputs, target or execution identity changed since Plan")
	}
	if plan.UID == "" || approval.UID == "" || approval.Spec.PlanRunUID != string(plan.UID) {
		return fmt.Errorf("PlanRun/approval UID binding mismatch")
	}
	if plan.Status.PlanDigest == "" || approval.Spec.PlanDigest != plan.Status.PlanDigest {
		return fmt.Errorf("plan digest binding mismatch")
	}
	if approval.Spec.ExecutionContextDigest != plan.Spec.ExecutionContextDigest {
		return fmt.Errorf("execution context binding mismatch")
	}
	if plan.Status.PlanReportRef == "" || plan.Status.PlanReportDigest == "" || approval.Spec.PlanReportRef != plan.Status.PlanReportRef || approval.Spec.PlanReportDigest != plan.Status.PlanReportDigest {
		return fmt.Errorf("plan report binding mismatch")
	}
	if plan.Status.PlanExpiresAt == nil || !time.Now().Before(plan.Status.PlanExpiresAt.Time) {
		return fmt.Errorf("saved PlanRun is expired or has no trusted expiry")
	}
	if plan.Status.EffectivePlanInputDigest == "" || approval.Spec.EffectivePlanInputDigest != plan.Status.EffectivePlanInputDigest || plan.Spec.RuntimeTargetIdentityDigest == "" || plan.Spec.InfrastructureExecutionIdentityDigest == "" {
		return fmt.Errorf("PlanRun execution snapshot is incomplete")
	}
	if plan.Spec.InfrastructureExecutionRoleARN != stack.Spec.InfrastructureExecutionIdentity.RoleARN {
		return fmt.Errorf("PlanRun infrastructure execution role binding mismatch")
	}
	if plan.Spec.RunnerServiceAccountName != stack.Spec.RunnerServiceAccountName || plan.Spec.RunnerManagementRoleARN != stack.Spec.RunnerManagementRoleARN || plan.Spec.RunnerServiceAccountIdentityDigest != stack.Spec.RunnerServiceAccountIdentityDigest {
		return fmt.Errorf("PlanRun management identity binding mismatch")
	}
	return nil
}

func (r *InfraStackReconciler) verifyTargetDiscovery(ctx context.Context, stack *platformv1alpha1.InfraStack, run *platformv1alpha1.TerraformRun) (targetresolver.DiscoveryResult, error) {
	if run == nil || run.Status.TargetDiscoveryRef == "" || run.Status.TargetDiscoveryDigest == "" {
		return targetresolver.DiscoveryResult{}, fmt.Errorf("target discovery artifact is missing")
	}
	if r.ArtifactRegion == "" || r.ArtifactBucket == "" {
		return targetresolver.DiscoveryResult{}, fmt.Errorf("target discovery artifact store region and bucket are not configured")
	}
	store, err := artifacts.NewS3StoreWithKMS(r.ArtifactEndpoint, r.ArtifactRegion, r.ArtifactBucket, r.ArtifactKMSKeyID)
	if err != nil {
		return targetresolver.DiscoveryResult{}, err
	}
	content, err := store.GetVerified(ctx, artifacts.Ref{Key: run.Status.TargetDiscoveryRef, Digest: run.Status.TargetDiscoveryDigest})
	if err != nil {
		return targetresolver.DiscoveryResult{}, fmt.Errorf("read target discovery artifact: %w", err)
	}
	expectedIdentity := targetresolver.RuntimeTargetIdentity{
		Provider: stack.Spec.RuntimeTargetIdentity.Provider, AccountID: stack.Spec.RuntimeTargetIdentity.AccountID,
		Region: stack.Spec.RuntimeTargetIdentity.Region, ClusterARN: stack.Spec.RuntimeTargetIdentity.ClusterARN,
		ClusterName: stack.Spec.RuntimeTargetIdentity.ClusterName, IncarnationID: stack.Spec.RuntimeTargetIdentity.IncarnationID,
	}
	expectedProfile := targetresolver.TargetConnectionProfile{
		Endpoint: stack.Spec.TargetConnectionProfile.Endpoint, CACertificateData: stack.Spec.TargetConnectionProfile.CACertificateData, CACertificateDigest: stack.Spec.TargetConnectionProfile.CACertificateDigest,
		AuthMode: stack.Spec.TargetConnectionProfile.AuthMode, NetworkRouteProfile: stack.Spec.TargetConnectionProfile.NetworkRouteProfile,
		KubeContext: stack.Spec.TargetConnectionProfile.KubeContext, RoleARN: stack.Spec.TargetConnectionProfile.RoleARN,
	}
	if expectedIdentity.AccountID == "" {
		if expectedIdentity.Provider == targetresolver.ProviderAWS {
			return targetresolver.DiscoveryResult{}, fmt.Errorf("AWS target account is required before discovery")
		}
		expectedIdentity.AccountID = "local"
	}
	if expectedIdentity.Region == "" {
		if expectedIdentity.Provider == targetresolver.ProviderAWS {
			return targetresolver.DiscoveryResult{}, fmt.Errorf("AWS target region is required before discovery")
		}
		expectedIdentity.Region = "local"
	}
	input := targetresolver.DiscoveryInput{SourceClosureDigest: run.Status.SourceBundleDigest, BackendSnapshotDigest: run.Status.ResolvedBackendConfigDigest, EffectivePlanInputDigest: run.Status.EffectivePlanInputDigest, ExpectedTarget: expectedIdentity, ExpectedConnection: expectedProfile}
	verifier := r.TargetVerifier
	if expectedIdentity.Provider == targetresolver.ProviderKubernetes || expectedIdentity.Provider == targetresolver.ProviderKind {
		verifier = targetresolver.VerifyKubeconfigTarget(expectedIdentity, expectedProfile)
	}
	if verifier == nil {
		return targetresolver.DiscoveryResult{}, fmt.Errorf("trusted target verifier is not configured for provider %q", expectedIdentity.Provider)
	}
	result, err := targetresolver.DiscoverFromTerraformOutputContext(ctx, content, input, targetresolver.TargetVerifierFunc(func(ctx context.Context, identity targetresolver.RuntimeTargetIdentity, profile targetresolver.TargetConnectionProfile) error {
		if identity.Provider != expectedIdentity.Provider || identity.AccountID != expectedIdentity.AccountID || identity.Region != expectedIdentity.Region || (expectedIdentity.ClusterName != "" && identity.ClusterName != expectedIdentity.ClusterName) || (expectedIdentity.ClusterARN != "" && identity.ClusterARN != expectedIdentity.ClusterARN) {
			return fmt.Errorf("discovered runtime target does not match the InfraStack identity")
		}
		if profile.AuthMode != expectedProfile.AuthMode || (expectedProfile.KubeContext != "" && profile.KubeContext != expectedProfile.KubeContext) {
			return fmt.Errorf("discovered target connection profile does not match the frozen profile")
		}
		if err := targetresolver.ValidateBinding(identity, profile); err != nil {
			return err
		}
		return verifier.Verify(ctx, identity, profile)
	}))
	return result, err
}

func setDiscoveredTarget(status *platformv1alpha1.InfraStackStatus, discovery targetresolver.DiscoveryResult) {
	status.DiscoveredRuntimeTargetIdentity = &platformv1alpha1.RuntimeTargetIdentity{
		Provider: discovery.RuntimeTargetIdentity.Provider, AccountID: discovery.RuntimeTargetIdentity.AccountID,
		Region: discovery.RuntimeTargetIdentity.Region, ClusterARN: discovery.RuntimeTargetIdentity.ClusterARN,
		ClusterName: discovery.RuntimeTargetIdentity.ClusterName, IncarnationID: discovery.RuntimeTargetIdentity.IncarnationID,
	}
	status.DiscoveredTargetConnectionProfile = &platformv1alpha1.TargetConnectionProfile{
		Endpoint: discovery.TargetConnection.Endpoint, CACertificateData: discovery.TargetConnection.CACertificateData,
		CACertificateDigest: discovery.TargetConnection.CACertificateDigest, AuthMode: discovery.TargetConnection.AuthMode,
		NetworkRouteProfile: discovery.TargetConnection.NetworkRouteProfile, KubeContext: discovery.TargetConnection.KubeContext,
		RoleARN: discovery.TargetConnection.RoleARN,
	}
}

func (r *InfraStackReconciler) SetupWithManager(manager ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(manager).For(&platformv1alpha1.InfraStack{}).Owns(&platformv1alpha1.TerraformRun{}).Complete(r)
}

func (r *InfraStackReconciler) updateStackStatus(ctx context.Context, object *platformv1alpha1.InfraStack, status platformv1alpha1.InfraStackStatus) error {
	if reflect.DeepEqual(object.Status, status) {
		return nil
	}
	object.Status = status
	return r.Status().Update(ctx, object)
}

func (r *InfraStackReconciler) setStackCondition(ctx context.Context, object *platformv1alpha1.InfraStack, condition metav1.Condition, removeFinalizer bool) (ctrl.Result, error) {
	status := object.Status
	status.ObservedGeneration = object.Generation
	if condition.Status == metav1.ConditionTrue && condition.Reason == "InfrastructureRemoved" {
		status.RemovalSpecDigest = digestIdentity(object.Spec)
	}
	status.Conditions = []metav1.Condition{stableCondition(findCondition(object.Status.Conditions, ConditionReady), object.Generation, condition.Status, condition.Reason, condition.Message)}
	if err := r.updateStackStatus(ctx, object, status); err != nil {
		return ctrl.Result{}, err
	}
	if removeFinalizer && !object.DeletionTimestamp.IsZero() && condition.Status == metav1.ConditionTrue && containsString(object.Finalizers, infraStackFinalizer) {
		status.CleanupEvidenceRef = fmt.Sprintf("cleanup/infrastack/%s/%d", object.Name, object.Generation)
		status.CleanupEvidenceDigest = digestIdentity(struct {
			Name       string
			Generation int64
			Condition  string
		}{object.Name, object.Generation, condition.Reason})
		if err := r.updateStackStatus(ctx, object, status); err != nil {
			return ctrl.Result{}, err
		}
		object.Finalizers = removeString(object.Finalizers, infraStackFinalizer)
		if err := r.Update(ctx, object); err != nil && !apierrors.IsNotFound(err) {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

func applyCondition(generation int64, apply *platformv1alpha1.TerraformRun, destroy bool) metav1.Condition {
	switch apply.Status.ExecutionOutcome {
	case "Succeeded":
		if destroy {
			if !destroyEvidenceReady(apply) {
				return lifecycleCondition(generation, metav1.ConditionFalse, "DestroyEvidencePending", "Terraform Destroy Apply succeeded, but durable terminal or retained target-discovery evidence is incomplete.")
			}
			return lifecycleCondition(generation, metav1.ConditionTrue, "InfrastructureRemoved", "Terraform Destroy Apply completed successfully.")
		}
		return lifecycleCondition(generation, metav1.ConditionTrue, "InfrastructureReady", "Terraform Apply completed successfully.")
	case "Indeterminate":
		return lifecycleCondition(generation, metav1.ConditionUnknown, "ApplyIndeterminate", "Terraform Apply ended without a trusted terminal result.")
	case "Failed", "Rejected":
		return lifecycleCondition(generation, metav1.ConditionFalse, "ApplyFailed", "Terraform Apply failed.")
	default:
		return lifecycleCondition(generation, metav1.ConditionFalse, "Applying", "Terraform ApplyRun is executing.")
	}
}

func destroyEvidenceReady(run *platformv1alpha1.TerraformRun) bool {
	return run != nil && run.Status.EvidenceCaptured && run.Status.ArtifactsReady && run.Status.TerminalResultRef != "" && run.Status.TerminalResultDigest != "" && run.Status.TargetDiscoveryRef != "" && run.Status.TargetDiscoveryDigest != ""
}

func buildPlanRun(stack *platformv1alpha1.InfraStack, name string) *platformv1alpha1.TerraformRun {
	return &platformv1alpha1.TerraformRun{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: stack.Namespace},
		Spec: platformv1alpha1.TerraformRunSpec{
			ExecutionProfile:     stack.Spec.ExecutionProfile.DeepCopy(),
			Inputs:               stack.Spec.Variables.Values,
			StackRef:             corev1.LocalObjectReference{Name: stack.Name},
			InfraStackGeneration: stack.Generation,
			Operation:            "Plan",
			PlanMode:             "Reconcile",
			Source: platformv1alpha1.PlanRunSourceSpec{
				Type:     terraformexec.SourceGitCommit,
				URL:      stack.Spec.Source.URL,
				Revision: stack.Spec.Source.Revision,
				Path:     stack.Spec.Source.Path,
			},
			ResolvedBackendConfigRef:              stack.Spec.Backend.ConfigRef.Name,
			LockTimeout:                           stack.Spec.Backend.LockTimeout,
			VariableSecretRefs:                    stack.Spec.Variables.SecretRefs,
			VariableSecretVariables:               stack.Spec.Variables.SecretVariables,
			RunnerServiceAccountName:              stack.Spec.RunnerServiceAccountName,
			RunnerManagementRoleARN:               stack.Spec.RunnerManagementRoleARN,
			RunnerServiceAccountIdentityDigest:    stack.Spec.RunnerServiceAccountIdentityDigest,
			InfrastructureExecutionRoleARN:        stack.Spec.InfrastructureExecutionIdentity.RoleARN,
			Workspace:                             stack.Spec.Workspace,
			Executor:                              stack.Spec.Executor,
			ExecutionContextDigest:                executionContextDigest(stack.Spec),
			EffectivePlanInputDigest:              effectivePlanInputDigest(stack.Spec),
			InfrastructureExecutionIdentityDigest: digestIdentity(stack.Spec.InfrastructureExecutionIdentity),
			RuntimeTargetIdentityDigest:           digestIdentity(stack.Spec.RuntimeTargetIdentity),
			TargetConnectionProfileDigest:         digestIdentity(stack.Spec.TargetConnectionProfile),
			RunnerImageDigest:                     stack.Spec.Executor.Image,
			ExpectedTerraformVersion:              stack.Spec.Executor.TerraformVersion,
			MutationFence:                         stack.Spec.MutationFence,
			ConcurrencyGroup:                      stack.Spec.ConcurrencyGroup,
			MaxConcurrentPlans:                    stack.Spec.MaxConcurrentPlans,
			MaxConcurrentApplies:                  stack.Spec.MaxConcurrentApplies,
		},
	}
}

func buildDestroyPlanRun(stack *platformv1alpha1.InfraStack, applied *platformv1alpha1.TerraformRun, name string) *platformv1alpha1.TerraformRun {
	sourceRef, sourceDigest := retainedBundle(applied)
	backendRef := applied.Status.ResolvedBackendConfigRef
	backendDigest := applied.Status.ResolvedBackendConfigDigest
	if backendRef == "" {
		backendRef = applied.Spec.BackendConfigArtifactRef
		backendDigest = applied.Spec.BackendConfigArtifactDigest
	}
	return &platformv1alpha1.TerraformRun{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: stack.Namespace},
		Spec: platformv1alpha1.TerraformRunSpec{
			ExecutionProfile:                      applied.Spec.ExecutionProfile.DeepCopy(),
			Inputs:                                applied.Spec.Inputs,
			StackRef:                              corev1.LocalObjectReference{Name: stack.Name},
			InfraStackGeneration:                  stack.Generation,
			Operation:                             "Plan",
			PlanMode:                              "Destroy",
			Source:                                platformv1alpha1.PlanRunSourceSpec{Type: terraformexec.SourceRetainedBundle, Path: applied.Spec.Source.Path, Ref: sourceRef, Digest: sourceDigest},
			ResolvedBackendConfigRef:              applied.Spec.ResolvedBackendConfigRef,
			BackendConfigArtifactRef:              backendRef,
			BackendConfigArtifactDigest:           backendDigest,
			TargetDiscoveryRef:                    applied.Status.TargetDiscoveryRef,
			TargetDiscoveryDigest:                 applied.Status.TargetDiscoveryDigest,
			VariableSecretRefs:                    applied.Spec.VariableSecretRefs,
			VariableSecretVariables:               applied.Spec.VariableSecretVariables,
			RunnerServiceAccountName:              applied.Spec.RunnerServiceAccountName,
			RunnerManagementRoleARN:               applied.Spec.RunnerManagementRoleARN,
			RunnerServiceAccountIdentityDigest:    applied.Spec.RunnerServiceAccountIdentityDigest,
			InfrastructureExecutionRoleARN:        applied.Spec.InfrastructureExecutionRoleARN,
			LockTimeout:                           applied.Spec.LockTimeout,
			Workspace:                             applied.Spec.Workspace,
			Executor:                              applied.Spec.Executor,
			ExecutionContextDigest:                applied.Spec.ExecutionContextDigest,
			ExecutionTargetIdentityDigest:         applied.Spec.ExecutionTargetIdentityDigest,
			ExecutionPlatformIdentityDigest:       applied.Spec.ExecutionPlatformIdentityDigest,
			EffectivePlanInputDigest:              applied.Spec.EffectivePlanInputDigest,
			SourceClosureDigest:                   applied.Status.SourceBundleDigest,
			VariablesSnapshotDigest:               applied.Spec.VariablesSnapshotDigest,
			SecretVariableIdentityDigest:          applied.Spec.SecretVariableIdentityDigest,
			InfrastructureExecutionIdentityDigest: applied.Spec.InfrastructureExecutionIdentityDigest,
			RuntimeTargetIdentityDigest:           applied.Spec.RuntimeTargetIdentityDigest,
			TargetConnectionProfileDigest:         applied.Spec.TargetConnectionProfileDigest,
			TerraformLockfileDigest:               applied.Spec.TerraformLockfileDigest,
			ExpectedTerraformVersion:              applied.Spec.ExpectedTerraformVersion,
			RunnerImageDigest:                     applied.Spec.RunnerImageDigest,
			MutationFence:                         stack.Spec.MutationFence,
			ConcurrencyGroup:                      applied.Spec.ConcurrencyGroup,
			MaxConcurrentPlans:                    applied.Spec.MaxConcurrentPlans,
			MaxConcurrentApplies:                  applied.Spec.MaxConcurrentApplies,
		},
	}
}

func retainedBundle(applied *platformv1alpha1.TerraformRun) (string, string) {
	if applied == nil {
		return "", ""
	}
	if applied.Status.SourceBundleRef != "" && applied.Status.SourceBundleDigest != "" {
		return applied.Status.SourceBundleRef, applied.Status.SourceBundleDigest
	}
	if applied.Spec.Source.Type == terraformexec.SourceRetainedBundle {
		return applied.Spec.Source.Ref, applied.Spec.Source.Digest
	}
	return "", ""
}

func retainedRunFromClosure(stack *platformv1alpha1.InfraStack, closure *platformv1alpha1.LastConvergedSourceClosure) *platformv1alpha1.TerraformRun {
	if closure.ExecutionSnapshot != nil {
		var snapshot platformv1alpha1.TerraformRunSpec
		if json.Unmarshal(closure.ExecutionSnapshot.Raw, &snapshot) != nil {
			return nil
		}
		return &platformv1alpha1.TerraformRun{ObjectMeta: metav1.ObjectMeta{UID: types.UID(closure.TerraformRunUID)}, Spec: snapshot, Status: platformv1alpha1.TerraformRunStatus{SourceBundleRef: closure.SourceClosureRef, SourceBundleDigest: closure.SourceClosureDigest, ResolvedBackendConfigRef: closure.BackendSnapshotRef, ResolvedBackendConfigDigest: closure.BackendSnapshotDigest, TargetDiscoveryRef: closure.TargetDiscoveryRef, TargetDiscoveryDigest: closure.TargetDiscoveryDigest}}
	}
	return &platformv1alpha1.TerraformRun{
		ObjectMeta: metav1.ObjectMeta{UID: types.UID(closure.TerraformRunUID)},
		Spec: platformv1alpha1.TerraformRunSpec{
			StackRef:                 corev1.LocalObjectReference{Name: stack.Name},
			Source:                   platformv1alpha1.PlanRunSourceSpec{Type: terraformexec.SourceRetainedBundle, Path: stack.Spec.Source.Path, Ref: closure.SourceClosureRef, Digest: closure.SourceClosureDigest},
			BackendConfigArtifactRef: closure.BackendSnapshotRef, BackendConfigArtifactDigest: closure.BackendSnapshotDigest,
			ResolvedBackendConfigRef: closure.BackendSnapshotRef,
			Workspace:                stack.Spec.Workspace, Executor: stack.Spec.Executor, LockTimeout: stack.Spec.Backend.LockTimeout,
			ExecutionContextDigest:                executionContextDigest(stack.Spec),
			EffectivePlanInputDigest:              closure.EffectivePlanInputDigest,
			InfrastructureExecutionIdentityDigest: closure.InfrastructureExecutionIdentityDigest,
			RuntimeTargetIdentityDigest:           digestIdentity(stack.Spec.RuntimeTargetIdentity),
			TargetConnectionProfileDigest:         digestIdentity(stack.Spec.TargetConnectionProfile),
			RunnerServiceAccountName:              stack.Spec.RunnerServiceAccountName,
			RunnerManagementRoleARN:               stack.Spec.RunnerManagementRoleARN,
			RunnerServiceAccountIdentityDigest:    stack.Spec.RunnerServiceAccountIdentityDigest,
			InfrastructureExecutionRoleARN:        stack.Spec.InfrastructureExecutionIdentity.RoleARN,
			ExpectedTerraformVersion:              stack.Spec.Executor.TerraformVersion,
			RunnerImageDigest:                     stack.Spec.Executor.Image,
		},
		Status: platformv1alpha1.TerraformRunStatus{SourceBundleRef: closure.SourceClosureRef, SourceBundleDigest: closure.SourceClosureDigest, ResolvedBackendConfigRef: closure.BackendSnapshotRef, ResolvedBackendConfigDigest: closure.BackendSnapshotDigest, EffectivePlanInputDigest: closure.EffectivePlanInputDigest, TargetDiscoveryRef: closure.TargetDiscoveryRef, TargetDiscoveryDigest: closure.TargetDiscoveryDigest},
	}
}

func runEvidenceReady(run *platformv1alpha1.TerraformRun) bool {
	return planEvidenceReady(run) && run.Status.TargetDiscoveryRef != "" && run.Status.TargetDiscoveryDigest != ""
}

func planEvidenceReady(run *platformv1alpha1.TerraformRun) bool {
	return run != nil && run.Status.EvidenceCaptured && run.Status.ArtifactsReady && run.Status.TerminalResultRef != "" && run.Status.TerminalResultDigest != "" && run.Status.PlanReportRef != "" && run.Status.PlanReportDigest != ""
}

func convergenceClosure(stack *platformv1alpha1.InfraStack, sourceRun, terminalRun *platformv1alpha1.TerraformRun) (*platformv1alpha1.LastConvergedSourceClosure, bool) {
	if stack == nil || sourceRun == nil || terminalRun == nil || !planEvidenceReady(sourceRun) || terminalRun.Status.TerminalResultRef == "" || terminalRun.Status.TerminalResultDigest == "" || terminalRun.Status.TargetDiscoveryRef == "" || terminalRun.Status.TargetDiscoveryDigest == "" {
		return nil, false
	}
	sourceRef, sourceDigest := retainedBundle(sourceRun)
	backendRef := sourceRun.Status.ResolvedBackendConfigRef
	backendDigest := sourceRun.Status.ResolvedBackendConfigDigest
	if backendRef == "" {
		backendRef = sourceRun.Spec.BackendConfigArtifactRef
		backendDigest = sourceRun.Spec.BackendConfigArtifactDigest
	}
	effective := terminalRun.Status.EffectivePlanInputDigest
	if effective == "" {
		effective = sourceRun.Status.EffectivePlanInputDigest
	}
	if effective == "" {
		effective = sourceRun.Spec.EffectivePlanInputDigest
	}
	if sourceRef == "" || sourceDigest == "" || backendRef == "" || backendDigest == "" || effective == "" || stack.Spec.InfrastructureExecutionIdentity.Provider == "" || stack.Spec.RuntimeTargetIdentity.Provider == "" {
		return nil, false
	}
	snapshot, err := json.Marshal(terminalRun.Spec)
	if err != nil {
		return nil, false
	}
	return &platformv1alpha1.LastConvergedSourceClosure{
		ExecutionSnapshot:                     &runtime.RawExtension{Raw: snapshot},
		SourceClosureRef:                      sourceRef,
		SourceClosureDigest:                   sourceDigest,
		BackendSnapshotRef:                    backendRef,
		BackendSnapshotDigest:                 backendDigest,
		TargetDiscoveryRef:                    terminalRun.Status.TargetDiscoveryRef,
		TargetDiscoveryDigest:                 terminalRun.Status.TargetDiscoveryDigest,
		EffectivePlanInputDigest:              effective,
		InfrastructureExecutionIdentityDigest: digestIdentity(stack.Spec.InfrastructureExecutionIdentity),
		ExecutionPlatformIdentityDigest:       digestIdentity(stack.Spec.TargetConnectionProfile),
		RunnerServiceAccountIdentityDigest:    terminalRun.Spec.RunnerServiceAccountIdentityDigest,
		TerraformRunUID:                       string(terminalRun.UID),
		Generation:                            stack.Generation,
	}, true
}

func buildApplyRun(stack *platformv1alpha1.InfraStack, plan *platformv1alpha1.TerraformRun, approval *platformv1alpha1.ChangeApproval, name string) *platformv1alpha1.TerraformRun {
	sourceRef, sourceDigest := plan.Status.SourceBundleRef, plan.Status.SourceBundleDigest
	if sourceRef == "" || sourceDigest == "" {
		sourceRef, sourceDigest = retainedBundle(plan)
	}
	backendRef := plan.Status.ResolvedBackendConfigRef
	backendDigest := plan.Status.ResolvedBackendConfigDigest
	if backendRef == "" {
		backendRef = plan.Spec.BackendConfigArtifactRef
		backendDigest = plan.Spec.BackendConfigArtifactDigest
	}
	return &platformv1alpha1.TerraformRun{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: stack.Namespace, Labels: map[string]string{
			"platform.example.io/terraform-plan":         plan.Name,
			"platform.example.io/terraform-plan-uid":     string(plan.UID),
			"platform.example.io/terraform-approval-uid": string(approval.UID),
		}},
		Spec: platformv1alpha1.TerraformRunSpec{
			ExecutionProfile:                      plan.Spec.ExecutionProfile.DeepCopy(),
			Inputs:                                plan.Spec.Inputs,
			StackRef:                              corev1.LocalObjectReference{Name: stack.Name},
			InfraStackGeneration:                  stack.Generation,
			Operation:                             "Apply",
			Recovery:                              plan.Spec.Recovery.DeepCopy(),
			PlanMode:                              plan.Spec.PlanMode,
			Source:                                platformv1alpha1.PlanRunSourceSpec{Type: terraformexec.SourceRetainedBundle, Path: plan.Spec.Source.Path, Ref: sourceRef, Digest: sourceDigest},
			ResolvedBackendConfigRef:              plan.Spec.ResolvedBackendConfigRef,
			BackendConfigArtifactRef:              backendRef,
			BackendConfigArtifactDigest:           backendDigest,
			VariableSecretRefs:                    plan.Spec.VariableSecretRefs,
			VariableSecretVariables:               plan.Spec.VariableSecretVariables,
			RunnerServiceAccountName:              plan.Spec.RunnerServiceAccountName,
			RunnerManagementRoleARN:               plan.Spec.RunnerManagementRoleARN,
			RunnerServiceAccountIdentityDigest:    plan.Spec.RunnerServiceAccountIdentityDigest,
			InfrastructureExecutionRoleARN:        plan.Spec.InfrastructureExecutionRoleARN,
			LockTimeout:                           plan.Spec.LockTimeout,
			Workspace:                             plan.Spec.Workspace,
			Executor:                              plan.Spec.Executor,
			ExecutionContextDigest:                plan.Spec.ExecutionContextDigest,
			ExecutionTargetIdentityDigest:         plan.Spec.ExecutionTargetIdentityDigest,
			ExecutionPlatformIdentityDigest:       plan.Spec.ExecutionPlatformIdentityDigest,
			EffectivePlanInputDigest:              plan.Status.EffectivePlanInputDigest,
			SourceClosureDigest:                   plan.Status.SourceBundleDigest,
			VariablesSnapshotDigest:               plan.Spec.VariablesSnapshotDigest,
			SecretVariableIdentityDigest:          plan.Spec.SecretVariableIdentityDigest,
			InfrastructureExecutionIdentityDigest: plan.Spec.InfrastructureExecutionIdentityDigest,
			RuntimeTargetIdentityDigest:           plan.Spec.RuntimeTargetIdentityDigest,
			TargetConnectionProfileDigest:         plan.Spec.TargetConnectionProfileDigest,
			TerraformLockfileDigest:               plan.Spec.TerraformLockfileDigest,
			ExpectedTerraformVersion:              plan.Spec.ExpectedTerraformVersion,
			RunnerImageDigest:                     plan.Spec.RunnerImageDigest,
			MutationFence:                         stack.Spec.MutationFence,
			PlanRunUID:                            string(plan.UID),
			PlanRef:                               plan.Status.PlanRef,
			PlanDigest:                            plan.Status.PlanDigest,
			PlanReportRef:                         plan.Status.PlanReportRef,
			PlanReportDigest:                      plan.Status.PlanReportDigest,
			TargetDiscoveryRef:                    plan.Spec.TargetDiscoveryRef,
			TargetDiscoveryDigest:                 plan.Spec.TargetDiscoveryDigest,
			ApprovalRef:                           &corev1.LocalObjectReference{Name: approval.Name},
			ApprovalUID:                           string(approval.UID),
			ConcurrencyGroup:                      plan.Spec.ConcurrencyGroup,
			MaxConcurrentPlans:                    plan.Spec.MaxConcurrentPlans,
			MaxConcurrentApplies:                  plan.Spec.MaxConcurrentApplies,
		},
	}
}

func executionContextDigest(spec platformv1alpha1.InfraStackSpec) string {
	frozen := spec.DeepCopy()
	frozen.MutationFence, frozen.RuntimeMutationAllowed = false, false
	return digestIdentity(frozen)
}

func effectivePlanInputDigest(spec platformv1alpha1.InfraStackSpec) string {
	return executionContextDigest(spec)
}

func planContextDigest(spec platformv1alpha1.InfraStackSpec, profile *platformv1alpha1.ExecutionProfile) string {
	identity := ""
	if profile != nil {
		identity = profile.CredentialsIdentity
	}
	return digestIdentity([]string{executionContextDigest(spec), identity})
}

func digestIdentity(value any) string {
	digest, err := terraformexec.Digest(value)
	if err != nil {
		return ""
	}
	return digest
}

func planRunName(stackName string, generation int64) string {
	return boundedResourceName(fmt.Sprintf("%s-plan-%d", stackName, generation))
}

func destroyPlanRunName(stackName string, generation int64) string {
	return boundedResourceName(fmt.Sprintf("%s-destroy-plan-%d", stackName, generation))
}

func applyRunName(planName, approvalUID string) string {
	hash := sha256.Sum256([]byte(approvalUID))
	return boundedResourceName(fmt.Sprintf("%s-apply-%s", planName, hex.EncodeToString(hash[:])[:10]))
}

func lifecycleCondition(generation int64, status metav1.ConditionStatus, reason, message string) metav1.Condition {
	return metav1.Condition{Type: ConditionReady, Status: status, ObservedGeneration: generation, Reason: reason, Message: message, LastTransitionTime: metav1.Now()}
}
