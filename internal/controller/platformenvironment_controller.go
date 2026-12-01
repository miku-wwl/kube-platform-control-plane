package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"

	platformv1alpha1 "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	targetresolver "github.com/miku-wwl/kube-platform-control-plane/internal/target"
)

const (
	platformEnvironmentFinalizer = "platform.example.io/platformenvironment-finalizer"
	environmentRequeue           = time.Second
)

// +kubebuilder:rbac:groups=platform.example.io,resources=platformenvironments,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=platform.example.io,resources=platformenvironments/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=platform.example.io,resources=platformenvironments/finalizers,verbs=update
// +kubebuilder:rbac:groups=platform.example.io,resources=resourcesets,verbs=get;list;watch;create;delete;update;patch
// +kubebuilder:rbac:groups=platform.example.io,resources=infrastacks,verbs=get;list;watch;update;patch;delete
// +kubebuilder:rbac:groups="",resources=serviceaccounts,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=rbac.authorization.k8s.io,resources=roles,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=rbac.authorization.k8s.io,resources=rolebindings,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=namespaces,verbs=get
type PlatformEnvironmentReconciler struct {
	client.Client
	APIReader client.Reader
	Scheme    *runtime.Scheme
}

func (r *PlatformEnvironmentReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var object platformv1alpha1.PlatformEnvironment
	if err := r.Get(ctx, req.NamespacedName, &object); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	if !object.DeletionTimestamp.IsZero() {
		return r.reconcileDelete(ctx, &object)
	}
	if !containsString(object.Finalizers, platformEnvironmentFinalizer) {
		object.Finalizers = append(object.Finalizers, platformEnvironmentFinalizer)
		if err := r.Update(ctx, &object); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}
	if err := validatePlatformEnvironmentSpec(&object); err != nil {
		return r.setEnvironmentCondition(ctx, &object, "InvalidSpec", err.Error(), metav1.ConditionFalse)
	}

	stackRefName := object.Spec.InfraStackRef.Name
	target := object.Spec.Target
	var class *platformv1alpha1.EnvironmentClass
	var classObjects []platformv1alpha1.RuntimeObject
	if object.Spec.ClassRef != nil && object.Spec.ClassRef.Name != "" {
		var classObject platformv1alpha1.EnvironmentClass
		if err := r.Get(ctx, client.ObjectKey{Name: object.Spec.ClassRef.Name}, &classObject); err != nil {
			if apierrors.IsNotFound(err) {
				return r.setEnvironmentCondition(ctx, &object, "ClassNotFound", fmt.Sprintf("EnvironmentClass %q was not found", object.Spec.ClassRef.Name), metav1.ConditionFalse)
			}
			return ctrl.Result{}, err
		}
		class = &classObject
		if err := validateEnvironmentClass(&object, class); err != nil {
			return r.setEnvironmentCondition(ctx, &object, "ClassRejected", err.Error(), metav1.ConditionFalse)
		}
		if err := r.validateTenantPolicy(ctx, &object, class); err != nil {
			return r.setEnvironmentCondition(ctx, &object, "QuotaRejected", err.Error(), metav1.ConditionFalse)
		}
		stackRefName = classStackName(object.Name)
		target = classTarget(&object, class)
		objects, err := environmentRuntimeObjects(&object, class)
		if err != nil {
			return r.setEnvironmentCondition(ctx, &object, "ApplicationProfileRejected", err.Error(), metav1.ConditionFalse)
		}
		classObjects = objects
		var classStack platformv1alpha1.InfraStack
		classStackErr := r.Get(ctx, client.ObjectKey{Name: stackRefName, Namespace: object.Namespace}, &classStack)
		createStack := apierrors.IsNotFound(classStackErr)
		if classStackErr != nil && !createStack {
			return ctrl.Result{}, classStackErr
		}
		if hasForeignController(&classStack, &object, "PlatformEnvironment") {
			return r.setEnvironmentCondition(ctx, &object, "ChildOwnershipConflict", fmt.Sprintf("InfraStack %q exists but is owned by another PlatformEnvironment", classStack.Name), metav1.ConditionFalse)
		}

		runnerName, legacyRunner := environmentRunnerServiceAccount(&object, class, &classStack)
		desiredStack, buildErr := buildClassInfraStack(&object, class, stackRefName, target, runnerName)
		if buildErr != nil {
			return r.setEnvironmentCondition(ctx, &object, "ClassRejected", buildErr.Error(), metav1.ConditionFalse)
		}
		if err := r.ensureRunnerIdentity(ctx, &object, class, runnerName, legacyRunner); err != nil {
			return r.setEnvironmentCondition(ctx, &object, "RunnerIdentityUnavailable", err.Error(), metav1.ConditionFalse)
		}
		if createStack {
			classStack = *desiredStack
			if err := ctrl.SetControllerReference(&object, &classStack, r.Scheme); err != nil {
				return ctrl.Result{}, err
			}
			if err := r.Create(ctx, &classStack); err != nil {
				return ctrl.Result{}, err
			}
		} else {
			owned := ownedBy(&classStack, &object, "PlatformEnvironment")
			if !owned {
				if err := ctrl.SetControllerReference(&object, &classStack, r.Scheme); err != nil {
					return ctrl.Result{}, err
				}
			}
			if !owned || !reflect.DeepEqual(classStack.Spec, desiredStack.Spec) {
				classStack.Spec = desiredStack.Spec
				if err := r.Update(ctx, &classStack); err != nil {
					return ctrl.Result{}, err
				}
				return ctrl.Result{RequeueAfter: environmentRequeue}, nil
			}
		}
	}
	childName := resourceSetName(object.Name)
	var child platformv1alpha1.ResourceSet
	getErr := r.Get(ctx, client.ObjectKey{Name: childName, Namespace: object.Namespace}, &child)
	if apierrors.IsNotFound(getErr) {
		child = *buildResourceSetForTarget(&object, childName, target, classObjects)
		if err := ctrl.SetControllerReference(&object, &child, r.Scheme); err != nil {
			return ctrl.Result{}, err
		}
		if err := r.Create(ctx, &child); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{RequeueAfter: environmentRequeue}, nil
	} else if getErr != nil {
		return ctrl.Result{}, getErr
	}
	if hasForeignController(&child, &object, "PlatformEnvironment") {
		return r.setEnvironmentCondition(ctx, &object, "ChildOwnershipConflict", fmt.Sprintf("ResourceSet %q exists but is owned by another PlatformEnvironment", child.Name), metav1.ConditionFalse)
	}
	if object.UID != "" && !ownedBy(&child, &object, "PlatformEnvironment") {
		if err := ctrl.SetControllerReference(&object, &child, r.Scheme); err != nil {
			return ctrl.Result{}, err
		}
		if err := r.Update(ctx, &child); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{RequeueAfter: environmentRequeue}, nil
	}

	stackReady := false
	var stack platformv1alpha1.InfraStack
	if stackRefName != "" {
		getErr = r.Get(ctx, client.ObjectKey{Name: stackRefName, Namespace: object.Namespace}, &stack)
		if apierrors.IsNotFound(getErr) {
			getErr = nil
		} else if getErr != nil {
			return ctrl.Result{}, getErr
		} else {
			stackReady = conditionReadyForGeneration(stack.Status.Conditions, ConditionReady, stack.Generation) && stack.Spec.DesiredState == platformv1alpha1.DesiredStatePresent && findCondition(stack.Status.Conditions, ConditionReady).Reason == "InfrastructureReady"
		}
	}
	targetDigest, _ := targetRuntimeIdentityDigest(target)
	childSpec := child.Spec
	childSpec.Target = target
	childSpec.Resources = classObjects
	childSpec.RuntimeTargetIdentityDigest = targetDigest
	childSpec.TrustedRuntimeTargetIdentity = nil
	childSpec.TrustedTargetConnectionProfile = nil
	childSpec.TargetDiscoveryRef = ""
	childSpec.TargetDiscoveryDigest = ""
	if stack.Status.DiscoveredRuntimeTargetIdentity != nil && stack.Status.DiscoveredTargetConnectionProfile != nil {
		childSpec.TrustedRuntimeTargetIdentity = stack.Status.DiscoveredRuntimeTargetIdentity.DeepCopy()
		childSpec.TrustedTargetConnectionProfile = stack.Status.DiscoveredTargetConnectionProfile.DeepCopy()
		childSpec.TargetDiscoveryRef = stack.Status.TargetDiscoveryRef
		childSpec.TargetDiscoveryDigest = stack.Status.TargetDiscoveryDigest
		if trustedDigest, digestErr := targetresolver.Digest(stack.Status.DiscoveredRuntimeTargetIdentity); digestErr == nil {
			targetDigest = trustedDigest
			childSpec.RuntimeTargetIdentityDigest = trustedDigest
		}
	}
	trustedDiscovery := childSpec.TrustedRuntimeTargetIdentity != nil && childSpec.TrustedTargetConnectionProfile != nil && childSpec.TargetDiscoveryRef != "" && childSpec.TargetDiscoveryDigest != ""
	if target.Provider == "aws" && !trustedDiscovery {
		stackReady = false
	}
	childSpec.RuntimeMutationAllowed = stackReady && !stack.Spec.MutationFence
	childSpec.MutationFence = stack.Spec.MutationFence || !stackReady
	if !reflect.DeepEqual(child.Spec, childSpec) {
		child.Spec = childSpec
		if err := r.Update(ctx, &child); err != nil {
			return ctrl.Result{}, err
		}
	}

	stackFound := stackRefName != ""
	if stackFound {
		getErr = r.Get(ctx, client.ObjectKey{Name: stackRefName, Namespace: object.Namespace}, &stack)
		if apierrors.IsNotFound(getErr) {
			stackFound = false
		} else if getErr != nil {
			return ctrl.Result{}, getErr
		}
	}

	status := object.Status
	status.ObservedGeneration = object.Generation
	status.InfraStackRef = nil
	if stackRefName != "" {
		status.InfraStackRef = &corev1.LocalObjectReference{Name: stackRefName}
	}
	identity := targetRuntimeIdentity(target)
	connection := environmentTargetConnection(target)
	if stack.Status.DiscoveredRuntimeTargetIdentity != nil && stack.Status.DiscoveredTargetConnectionProfile != nil {
		identity = *stack.Status.DiscoveredRuntimeTargetIdentity
		connection = *stack.Status.DiscoveredTargetConnectionProfile
	}
	status.TargetIdentity = &identity
	status.TargetConnection = &connection
	status.ResourceSetRef = &corev1.LocalObjectReference{Name: child.Name}

	condition := lifecycleCondition(object.Generation, metav1.ConditionFalse, "InfrastructurePending", "InfraStack is not available for the current PlatformEnvironment generation.")
	if !stackFound {
		condition = lifecycleCondition(object.Generation, metav1.ConditionFalse, "InfraStackNotFound", "The referenced InfraStack has not been created yet.")
	} else if !conditionReadyForGeneration(stack.Status.Conditions, ConditionReady, stack.Generation) || findCondition(stack.Status.Conditions, ConditionReady).Reason != "InfrastructureReady" {
		condition = lifecycleCondition(object.Generation, metav1.ConditionFalse, "InfrastructureNotReady", infrastructureMessage(&stack))
	} else if !conditionReadyForGeneration(child.Status.Conditions, ConditionReady, child.Generation) {
		condition = lifecycleCondition(object.Generation, metav1.ConditionFalse, "RuntimeNotReady", runtimeMessage(&child))
	} else {
		condition = lifecycleCondition(object.Generation, metav1.ConditionTrue, "EnvironmentReady", "Infrastructure, runtime, and required domain readiness are all current.")
	}
	status.Conditions = []metav1.Condition{stableCondition(findCondition(object.Status.Conditions, ConditionReady), object.Generation, condition.Status, condition.Reason, condition.Message)}
	if !reflect.DeepEqual(object.Status, status) {
		object.Status = status
		if err := r.Status().Update(ctx, &object); err != nil {
			return ctrl.Result{}, err
		}
	}
	if condition.Status != metav1.ConditionTrue {
		return ctrl.Result{RequeueAfter: environmentRequeue}, nil
	}
	return ctrl.Result{}, nil
}

func (r *PlatformEnvironmentReconciler) validateTenantPolicy(ctx context.Context, environment *platformv1alpha1.PlatformEnvironment, class *platformv1alpha1.EnvironmentClass) error {
	var namespace corev1.Namespace
	if err := r.Get(ctx, client.ObjectKey{Name: environment.Namespace}, &namespace); err != nil {
		return fmt.Errorf("read tenant namespace: %w", err)
	}
	if allowed := splitAnnotation(namespace.Annotations["platform.example.io/allowed-environment-classes"]); len(allowed) > 0 && !containsString(allowed, class.Name) {
		return fmt.Errorf("EnvironmentClass %q is not allowed in tenant namespace %q", class.Name, environment.Namespace)
	}
	maxEnvironments := class.Spec.CapacityBounds.MaxEnvironments
	if raw := namespace.Annotations["platform.example.io/max-platform-environments"]; raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			return fmt.Errorf("tenant namespace max-platform-environments annotation must be a positive integer")
		}
		maxEnvironments = int32(parsed)
	}
	if maxEnvironments <= 0 {
		return nil
	}
	var environments platformv1alpha1.PlatformEnvironmentList
	if err := r.List(ctx, &environments, client.InNamespace(environment.Namespace)); err != nil {
		return fmt.Errorf("list tenant environments: %w", err)
	}
	if environmentAlreadyAdmitted(environment) {
		return nil
	}
	admitted := int32(0)
	pendingBefore := int32(0)
	for index := range environments.Items {
		candidate := &environments.Items[index]
		if candidate.Name == environment.Name && candidate.Namespace == environment.Namespace {
			continue
		}
		if candidate.DeletionTimestamp.IsZero() {
			if environmentAlreadyAdmitted(candidate) {
				admitted++
			} else if candidate.CreationTimestamp.Before(&environment.CreationTimestamp) || (candidate.CreationTimestamp.Equal(&environment.CreationTimestamp) && candidate.Name < environment.Name) {
				pendingBefore++
			}
		}
	}
	if admitted+pendingBefore >= maxEnvironments {
		return fmt.Errorf("tenant namespace %q has reached maximum admitted PlatformEnvironments (%d)", environment.Namespace, maxEnvironments)
	}
	return nil
}

func environmentAlreadyAdmitted(environment *platformv1alpha1.PlatformEnvironment) bool {
	if environment == nil {
		return false
	}
	if environment.Status.InfraStackRef != nil && environment.Status.InfraStackRef.Name != "" {
		return true
	}
	condition := findCondition(environment.Status.Conditions, ConditionReady)
	return condition != nil && condition.Reason != "QuotaRejected" && condition.Reason != "ClassRejected" && condition.Reason != "ClassNotFound"
}

func splitAnnotation(value string) []string {
	values := strings.Split(value, ",")
	result := make([]string, 0, len(values))
	for _, item := range values {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func (r *PlatformEnvironmentReconciler) ensureRunnerIdentity(ctx context.Context, environment *platformv1alpha1.PlatformEnvironment, class *platformv1alpha1.EnvironmentClass, name string, legacy bool) error {
	if environment.UID == "" {
		return fmt.Errorf("a persisted PlatformEnvironment UID is required for the runner identity")
	}
	metadata := metav1.ObjectMeta{Name: name, Namespace: environment.Namespace, Labels: map[string]string{"platform.example.io/managed-by": "platform-control-plane"}}
	serviceAccount := &corev1.ServiceAccount{ObjectMeta: *metadata.DeepCopy()}
	serviceAccount.Annotations = runnerServiceAccountAnnotations(class)
	role := &rbacv1.Role{ObjectMeta: *metadata.DeepCopy(), Rules: []rbacv1.PolicyRule{
		{APIGroups: []string{""}, Resources: []string{"configmaps", "pods"}, Verbs: []string{"get"}},
		{APIGroups: []string{"batch"}, Resources: []string{"jobs"}, Verbs: []string{"get"}},
	}}
	binding := &rbacv1.RoleBinding{ObjectMeta: *metadata.DeepCopy(),
		RoleRef:  rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: name},
		Subjects: []rbacv1.Subject{{Kind: "ServiceAccount", Name: name, Namespace: environment.Namespace}},
	}
	reader := r.APIReader
	if reader == nil {
		reader = r.Client
	}
	key := client.ObjectKeyFromObject(serviceAccount)
	for _, desired := range []client.Object{serviceAccount, role, binding} {
		live := desired.DeepCopyObject().(client.Object)
		err := reader.Get(ctx, key, live)
		if apierrors.IsNotFound(err) && !legacy {
			if err := ctrl.SetControllerReference(environment, desired, r.Scheme); err != nil {
				return err
			}
			if err := r.Create(ctx, desired); !apierrors.IsAlreadyExists(err) {
				if err != nil {
					return err
				}
				continue
			}
			err = reader.Get(ctx, key, live)
		}
		if err != nil {
			return fmt.Errorf("read runner %T %s: %w", desired, key, err)
		}
		if !ownedBy(live, environment, "PlatformEnvironment") || live.GetDeletionTimestamp() != nil ||
			live.GetLabels()["platform.example.io/managed-by"] != metadata.Labels["platform.example.io/managed-by"] ||
			!runnerPermissionsMatch(desired, live) {
			return fmt.Errorf("runner %T %s does not match the owned execution identity", desired, key)
		}
	}
	return nil
}

func runnerPermissionsMatch(desired, live client.Object) bool {
	switch expected := desired.(type) {
	case *corev1.ServiceAccount:
		const roleAnnotation = "eks.amazonaws.com/role-arn"
		return expected.Annotations[roleAnnotation] == live.GetAnnotations()[roleAnnotation]
	case *rbacv1.Role:
		return reflect.DeepEqual(expected.Rules, live.(*rbacv1.Role).Rules)
	case *rbacv1.RoleBinding:
		actual := live.(*rbacv1.RoleBinding)
		return expected.RoleRef == actual.RoleRef && reflect.DeepEqual(expected.Subjects, actual.Subjects)
	}
	return false
}

func runnerServiceAccountAnnotations(class *platformv1alpha1.EnvironmentClass) map[string]string {
	if class == nil || class.Spec.Target.Provider != targetresolver.ProviderAWS || class.Spec.RunnerProfile.ManagementRoleARN == "" {
		return nil
	}
	return map[string]string{"eks.amazonaws.com/role-arn": class.Spec.RunnerProfile.ManagementRoleARN}
}

func validatePlatformEnvironmentSpec(object *platformv1alpha1.PlatformEnvironment) error {
	classMode := object.Spec.ClassRef != nil && object.Spec.ClassRef.Name != ""
	legacyMode := object.Spec.InfraStackRef.Name != "" && object.Spec.Target.Provider != "" && object.Spec.Target.ClusterName != ""
	if object.Spec.Valkey.Enabled && !classMode {
		return fmt.Errorf("Halter Valkey requires Class Mode")
	}
	if classMode == legacyMode {
		return fmt.Errorf("use exactly one of Class Mode or legacy InfraStack/Target mode")
	}
	return nil
}

func (r *PlatformEnvironmentReconciler) reconcileDelete(ctx context.Context, object *platformv1alpha1.PlatformEnvironment) (ctrl.Result, error) {
	status := object.Status
	status.ObservedGeneration = object.Generation
	previous := findCondition(object.Status.Conditions, ConditionReady)
	if previous == nil || previous.Reason != "RecoveryRequired" {
		status.Conditions = []metav1.Condition{stableCondition(previous, object.Generation, metav1.ConditionFalse, "Deleting", "PlatformEnvironment deletion is waiting for runtime prune and infrastructure removal.")}
	}
	if !reflect.DeepEqual(object.Status, status) {
		object.Status = status
		if err := r.Status().Update(ctx, object); err != nil {
			return ctrl.Result{}, err
		}
	}
	stackName := ""
	if object.Status.InfraStackRef != nil {
		stackName = object.Status.InfraStackRef.Name
	}
	if stackName == "" {
		stackName = object.Spec.InfraStackRef.Name
	}
	if stackName == "" && object.Spec.ClassRef != nil && object.Spec.ClassRef.Name != "" {
		stackName = classStackName(object.Name)
	}
	var stack platformv1alpha1.InfraStack
	stackFound := false
	if stackName != "" {
		err := r.Get(ctx, client.ObjectKey{Name: stackName, Namespace: object.Namespace}, &stack)
		if err == nil {
			stackFound = true
			if stack.Spec.OwnerEnvironmentUID != "" && stack.Spec.OwnerEnvironmentUID != string(object.UID) {
				return r.setEnvironmentCondition(ctx, object, "ChildOwnershipConflict", fmt.Sprintf("InfraStack %q is owned by another PlatformEnvironment", stack.Name), metav1.ConditionFalse)
			}
			if !stack.Spec.MutationFence {
				stack.Spec.MutationFence = true
				if err := r.Update(ctx, &stack); err != nil {
					return ctrl.Result{}, err
				}
				return ctrl.Result{RequeueAfter: environmentRequeue}, nil
			}
		} else if !apierrors.IsNotFound(err) {
			return ctrl.Result{}, err
		}
	}
	var child platformv1alpha1.ResourceSet
	childErr := r.Get(ctx, client.ObjectKey{Name: resourceSetName(object.Name), Namespace: object.Namespace}, &child)
	if childErr == nil {
		if !child.Spec.MutationFence || child.Spec.RuntimeMutationAllowed {
			child.Spec.MutationFence = true
			child.Spec.RuntimeMutationAllowed = false
			if err := r.Update(ctx, &child); err != nil {
				return ctrl.Result{}, err
			}
			return ctrl.Result{RequeueAfter: environmentRequeue}, nil
		}
		if stackFound {
			reader := r.APIReader
			if reader == nil {
				reader = r.Client
			}
			applies, err := stackApplies(ctx, reader, &stack)
			if err != nil {
				return ctrl.Result{}, err
			}
			for _, apply := range applies {
				if applyActive(apply) {
					return ctrl.Result{RequeueAfter: environmentRequeue}, nil
				}
			}
			uncertain, _, err := recoveryFrontier(applies)
			if err != nil {
				return r.setEnvironmentCondition(ctx, object, "RecoveryRequired", err.Error(), metav1.ConditionUnknown)
			}
			if uncertain != nil {
				condition := findCondition(stack.Status.Conditions, ConditionReady)
				_, requested := recoveryRequested(&stack, uncertain)
				if !requested || condition == nil || condition.ObservedGeneration != stack.Generation || condition.Reason != "RecoveryRuntimePruneAllowed" {
					result, err := r.setEnvironmentCondition(ctx, object, "RecoveryRequired", "Waiting for an authorized observation of the uncertain mutation before runtime cleanup.", metav1.ConditionUnknown)
					if err == nil {
						result.RequeueAfter = environmentRequeue
					}
					return result, err
				}
			}
		}
		if child.DeletionTimestamp.IsZero() {
			if err := r.Delete(ctx, &child); err != nil && !apierrors.IsNotFound(err) {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{RequeueAfter: environmentRequeue}, nil
	}
	if !apierrors.IsNotFound(childErr) {
		return ctrl.Result{}, childErr
	}
	if stackFound {
		if stack.Spec.DesiredState != platformv1alpha1.DesiredStateDestroy && stack.DeletionTimestamp.IsZero() {
			stack.Spec.DesiredState = platformv1alpha1.DesiredStateDestroy
			if err := r.Update(ctx, &stack); err != nil {
				return ctrl.Result{}, err
			}
			return ctrl.Result{RequeueAfter: environmentRequeue}, nil
		}
		condition := findCondition(stack.Status.Conditions, ConditionReady)
		if condition == nil || condition.Status != metav1.ConditionTrue || condition.Reason != "InfrastructureRemoved" {
			return ctrl.Result{RequeueAfter: environmentRequeue}, nil
		}
		if stack.DeletionTimestamp.IsZero() {
			if err := r.Delete(ctx, &stack); err != nil && !apierrors.IsNotFound(err) {
				return ctrl.Result{}, err
			}
			return ctrl.Result{RequeueAfter: environmentRequeue}, nil
		}
		return ctrl.Result{RequeueAfter: environmentRequeue}, nil
	}

	if containsString(object.Finalizers, platformEnvironmentFinalizer) {
		object.Finalizers = removeString(object.Finalizers, platformEnvironmentFinalizer)
		if err := r.Update(ctx, object); err != nil && !apierrors.IsNotFound(err) {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

func (r *PlatformEnvironmentReconciler) SetupWithManager(manager ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(manager).
		For(&platformv1alpha1.PlatformEnvironment{}).
		Owns(&platformv1alpha1.ResourceSet{}).
		Watches(&platformv1alpha1.InfraStack{}, handler.EnqueueRequestsFromMapFunc(r.mapInfraStack)).
		Complete(r)
}

func (r *PlatformEnvironmentReconciler) mapInfraStack(ctx context.Context, object client.Object) []ctrl.Request {
	var environments platformv1alpha1.PlatformEnvironmentList
	if err := r.List(ctx, &environments, client.InNamespace(object.GetNamespace())); err != nil {
		return nil
	}
	requests := make([]ctrl.Request, 0, len(environments.Items))
	for index := range environments.Items {
		environment := &environments.Items[index]
		if environment.Spec.InfraStackRef.Name == object.GetName() || (environment.Status.InfraStackRef != nil && environment.Status.InfraStackRef.Name == object.GetName()) {
			requests = append(requests, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(environment)})
		}
	}
	return requests
}

func buildResourceSetForTarget(environment *platformv1alpha1.PlatformEnvironment, name string, target platformv1alpha1.TargetReference, resources []platformv1alpha1.RuntimeObject) *platformv1alpha1.ResourceSet {
	ownershipID := string(environment.UID)
	if ownershipID == "" {
		ownershipID = environment.Namespace + "/" + environment.Name
	}
	return &platformv1alpha1.ResourceSet{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: environment.Namespace},
		Spec: platformv1alpha1.ResourceSetSpec{
			Target:                 target,
			OwnershipID:            ownershipID,
			MaxInventoryItems:      500,
			Resources:              resources,
			RuntimeMutationAllowed: false,
			MutationFence:          true,
		},
	}
}

func targetRuntimeIdentityDigest(target platformv1alpha1.TargetReference) (string, error) {
	identity := targetRuntimeIdentity(target)
	encoded, err := json.Marshal(identity)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(hash[:]), nil
}

func conditionReadyForGeneration(conditions []metav1.Condition, conditionType string, generation int64) bool {
	condition := findCondition(conditions, conditionType)
	return condition != nil && condition.Status == metav1.ConditionTrue && condition.ObservedGeneration == generation
}

func infrastructureMessage(stack *platformv1alpha1.InfraStack) string {
	if condition := findCondition(stack.Status.Conditions, ConditionReady); condition != nil {
		return fmt.Sprintf("InfraStack generation %d is %s: %s", stack.Generation, condition.Reason, condition.Message)
	}
	return "InfraStack has not reported a current Ready condition."
}

func runtimeMessage(resourceSet *platformv1alpha1.ResourceSet) string {
	if condition := findCondition(resourceSet.Status.Conditions, ConditionReady); condition != nil {
		return fmt.Sprintf("ResourceSet generation %d is %s: %s", resourceSet.Generation, condition.Reason, condition.Message)
	}
	return "ResourceSet has not reported a current Ready condition."
}

func resourceSetName(environmentName string) string {
	return boundedResourceName(fmt.Sprintf("%s-resources", environmentName))
}

func ownedBy(object metav1.Object, parent metav1.Object, kind string) bool {
	if object == nil || parent == nil || parent.GetUID() == "" {
		return false
	}
	for _, owner := range object.GetOwnerReferences() {
		if owner.Controller != nil && *owner.Controller && owner.Kind == kind && owner.UID == parent.GetUID() {
			return true
		}
	}
	return false
}

func hasForeignController(object metav1.Object, parent metav1.Object, kind string) bool {
	if object == nil {
		return false
	}
	parentUID := ""
	if parent != nil {
		parentUID = string(parent.GetUID())
	}
	for _, owner := range object.GetOwnerReferences() {
		if owner.Controller != nil && *owner.Controller && owner.Kind == kind && string(owner.UID) != parentUID {
			return true
		}
	}
	return false
}

func (r *PlatformEnvironmentReconciler) setEnvironmentCondition(ctx context.Context, object *platformv1alpha1.PlatformEnvironment, reason, message string, status metav1.ConditionStatus) (ctrl.Result, error) {
	next := object.Status
	next.ObservedGeneration = object.Generation
	next.Conditions = []metav1.Condition{stableCondition(findCondition(object.Status.Conditions, ConditionReady), object.Generation, status, reason, message)}
	if !reflect.DeepEqual(object.Status, next) {
		object.Status = next
		if err := r.Status().Update(ctx, object); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{RequeueAfter: environmentRequeue}, nil
}
