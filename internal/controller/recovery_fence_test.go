package controller

import (
	"context"
	"strings"
	"testing"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestUncertainApplyKeepsDestroyFenced(t *testing.T) {
	for _, tc := range []struct {
		name, request, jobUID, activeJobUID, reason string
	}{
		{name: "no request", jobUID: "job", activeJobUID: "job", reason: "fenced recovery request"},
		{name: "other run", request: "foreign/observe", jobUID: "job", activeJobUID: "job", reason: "fenced recovery request"},
		{name: "job missing", request: "apply/observe", jobUID: "job", reason: "cannot be verified"},
		{name: "job replaced", request: "apply/observe", jobUID: "job", activeJobUID: "other", reason: "Job UID changed"},
		{name: "job still active", request: "apply/observe", jobUID: "job", activeJobUID: "job", reason: "quiescent terminal state"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			scheme := runtime.NewScheme()
			for _, add := range []func(*runtime.Scheme) error{platform.AddToScheme, batchv1.AddToScheme} {
				if err := add(scheme); err != nil {
					t.Fatal(err)
				}
			}
			controller := true
			stack := &platform.InfraStack{
				ObjectMeta: metav1.ObjectMeta{Name: "stack", Namespace: "lab", UID: "stack", Generation: 1,
					Finalizers: []string{infraStackFinalizer}, Annotations: map[string]string{recoveryAnnotation: tc.request}},
				Spec: platform.InfraStackSpec{DesiredState: platform.DesiredStateDestroy},
			}
			apply := &platform.TerraformRun{
				ObjectMeta: metav1.ObjectMeta{Name: "apply", Namespace: stack.Namespace, UID: "apply",
					OwnerReferences: []metav1.OwnerReference{{APIVersion: platform.GroupVersion.String(), Kind: "InfraStack", Name: stack.Name, UID: stack.UID, Controller: &controller}}},
				Spec: platform.TerraformRunSpec{Operation: "Apply", StackRef: corev1.LocalObjectReference{Name: stack.Name}},
				Status: platform.TerraformRunStatus{ExecutionOutcome: "Indeterminate", JobUID: tc.jobUID,
					JobRef: &corev1.LocalObjectReference{Name: "apply"}},
			}
			builder := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(stack).WithObjects(stack, apply)
			var initialJobs int
			if tc.activeJobUID != "" {
				job := &batchv1.Job{
					ObjectMeta: metav1.ObjectMeta{Name: apply.Name, Namespace: stack.Namespace,
						Labels:          map[string]string{"platform.example.io/terraform-run-uid": string(apply.UID)},
						OwnerReferences: []metav1.OwnerReference{{Kind: "TerraformRun", Name: apply.Name, UID: apply.UID, Controller: &controller}}},
					Status: batchv1.JobStatus{Active: 1},
				}
				job.SetUID(types.UID(tc.activeJobUID))
				builder.WithObjects(job)
				initialJobs = 1
			}
			kube := builder.Build()
			reconciler := &InfraStackReconciler{Client: kube, Scheme: scheme}
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(stack)}
			for range 2 {
				if _, err := reconciler.Reconcile(ctx, request); err != nil {
					t.Fatal(err)
				}
			}

			var current platform.InfraStack
			if err := kube.Get(ctx, request.NamespacedName, &current); err != nil {
				t.Fatal(err)
			}
			ready := meta.FindStatusCondition(current.Status.Conditions, ConditionReady)
			if current.UID != stack.UID || !current.Spec.MutationFence || !containsString(current.Finalizers, infraStackFinalizer) ||
				ready == nil || ready.ObservedGeneration != current.Generation || ready.Status != metav1.ConditionUnknown ||
				ready.Reason != "RecoveryRequired" || !strings.Contains(ready.Message, tc.reason) {
				t.Fatalf("expected RecoveryRequired and a retained fence and finalizer: %+v", current.Status.Conditions)
			}
			var runs platform.TerraformRunList
			if err := kube.List(ctx, &runs); err != nil || len(runs.Items) != 1 || runs.Items[0].UID != apply.UID {
				t.Fatalf("unexpected execution created or removed while recovery is fenced: %v", err)
			}
			var jobs batchv1.JobList
			if err := kube.List(ctx, &jobs); err != nil || len(jobs.Items) != initialJobs {
				t.Fatalf("unexpected Job created or removed while recovery is fenced: %v", err)
			}
		})
	}
}
