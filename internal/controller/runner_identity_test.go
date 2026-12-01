package controller

import (
	"context"
	"testing"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestClassRunnerIdentityIsOwnedAndPreservesLegacyStacks(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := platform.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := rbacv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	kube := fake.NewClientBuilder().WithScheme(scheme).Build()
	r := &PlatformEnvironmentReconciler{Client: kube, Scheme: scheme}
	class := &platform.EnvironmentClass{
		Spec: platform.EnvironmentClassSpec{RunnerProfile: platform.RunnerProfileSpec{ServiceAccountName: "runner"}},
	}
	first := &platform.PlatformEnvironment{ObjectMeta: metav1.ObjectMeta{Name: "first", Namespace: "shared", UID: types.UID("first-uid")}}
	second := &platform.PlatformEnvironment{ObjectMeta: metav1.ObjectMeta{Name: "second", Namespace: "shared", UID: types.UID("second-uid")}}
	empty := &platform.InfraStack{}
	firstName, _ := environmentRunnerServiceAccount(first, class, empty)
	secondName, _ := environmentRunnerServiceAccount(second, class, empty)
	if firstName == secondName || firstName == "runner" || secondName == "runner" {
		t.Fatalf("new environments must have disjoint names: %q, %q", firstName, secondName)
	}
	recreated := first.DeepCopy()
	recreated.UID = types.UID("new-first-uid")
	recreatedName, _ := environmentRunnerServiceAccount(recreated, class, empty)
	if recreatedName == firstName {
		t.Fatal("a replacement environment reused the old runner identity")
	}
	if err := r.ensureRunnerIdentity(ctx, first, class, firstName, false); err != nil {
		t.Fatal(err)
	}
	if err := r.ensureRunnerIdentity(ctx, second, class, secondName, false); err != nil {
		t.Fatal(err)
	}
	for _, item := range []client.Object{&corev1.ServiceAccount{}, &rbacv1.Role{}, &rbacv1.RoleBinding{}} {
		if err := kube.Get(ctx, client.ObjectKey{Namespace: "shared", Name: secondName}, item); err != nil {
			t.Fatal(err)
		}
		if !ownedBy(item, second, "PlatformEnvironment") || ownedBy(item, first, "PlatformEnvironment") {
			t.Fatalf("unexpected runner owner references: %+v", item.GetOwnerReferences())
		}
	}
	if err := r.ensureRunnerIdentity(ctx, first, class, secondName, false); err == nil {
		t.Fatal("a different owner accepted an existing runner identity")
	}

	existing := &platform.InfraStack{
		ObjectMeta: metav1.ObjectMeta{Name: "first-infra", Namespace: "shared"},
		Spec:       platform.InfraStackSpec{OwnerEnvironmentUID: string(first.UID), RunnerServiceAccountName: "runner"},
	}
	if err := ctrl.SetControllerReference(first, existing, scheme); err != nil {
		t.Fatal(err)
	}
	if name, legacy := environmentRunnerServiceAccount(first, class, existing); name != "runner" || !legacy {
		t.Fatalf("the stack lost its recorded runner identity: name=%q legacy=%t", name, legacy)
	}
	if err := r.ensureRunnerIdentity(ctx, first, class, "runner", true); !apierrors.IsNotFound(err) {
		t.Fatalf("expected missing frozen identity to fail without recreation: %v", err)
	}
	if err := r.ensureRunnerIdentity(ctx, first, class, "runner", false); err != nil {
		t.Fatal(err)
	}
	if err := r.ensureRunnerIdentity(ctx, first, class, "runner", true); err != nil {
		t.Fatalf("owned legacy runner should remain valid: %v", err)
	}
	binding := &rbacv1.RoleBinding{}
	if err := kube.Get(ctx, client.ObjectKey{Namespace: "shared", Name: "runner"}, binding); err != nil {
		t.Fatal(err)
	}
	binding.Subjects[0].Name = secondName
	if err := kube.Update(ctx, binding); err != nil {
		t.Fatal(err)
	}
	if err := r.ensureRunnerIdentity(ctx, first, class, "runner", true); err == nil {
		t.Fatal("a binding with a different subject was treated as trusted")
	}
}
