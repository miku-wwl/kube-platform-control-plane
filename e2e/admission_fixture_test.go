package e2e

import (
	"context"
	"testing"
	"time"

	admission "k8s.io/api/admissionregistration/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func (h *finalSafetyHarness) holdStatus(t *testing.T, suffix, resource, expression, message string) (policyUID, bindingUID string, release func() error) {
	t.Helper()
	name := h.namespace + "-" + suffix
	failure := admission.Fail
	registry := h.managementKube(t).AdmissionregistrationV1()
	policies, bindings := registry.ValidatingAdmissionPolicies(), registry.ValidatingAdmissionPolicyBindings()
	policy, err := policies.Create(h.ctx, &admission.ValidatingAdmissionPolicy{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: admission.ValidatingAdmissionPolicySpec{
			FailurePolicy: &failure,
			MatchConstraints: &admission.MatchResources{ResourceRules: []admission.NamedRuleWithOperations{{
				RuleWithOperations: admission.RuleWithOperations{
					Operations: []admission.OperationType{admission.Update},
					Rule:       admission.Rule{APIGroups: []string{"platform.example.io"}, APIVersions: []string{"v1alpha1"}, Resources: []string{resource}},
				},
			}}},
			Validations: []admission.Validation{{Expression: expression, Message: message}},
		},
	}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, done := context.WithTimeout(context.Background(), 20*time.Second)
		defer done()
		err := policies.Delete(ctx, policy.Name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &policy.UID}})
		if err != nil && !apierrors.IsNotFound(err) {
			t.Error(err)
		}
	})
	binding, err := bindings.Create(h.ctx, &admission.ValidatingAdmissionPolicyBinding{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec:       admission.ValidatingAdmissionPolicyBindingSpec{PolicyName: policy.Name, ValidationActions: []admission.ValidationAction{admission.Deny}},
	}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	release = func() error {
		ctx, done := context.WithTimeout(context.Background(), 20*time.Second)
		defer done()
		err := bindings.Delete(ctx, binding.Name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &binding.UID}})
		if apierrors.IsNotFound(err) {
			return nil
		}
		return err
	}
	t.Cleanup(func() {
		if err := release(); err != nil {
			t.Error(err)
		}
	})
	return string(policy.UID), string(binding.UID), release
}
