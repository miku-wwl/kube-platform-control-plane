package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	runtimer "github.com/miku-wwl/kube-platform-control-plane/internal/runtime"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
)

func TestRuntimeFieldOwnership(t *testing.T) {
	if os.Getenv("KPCP_RUNTIME_FIELD_CHECK") != "1" {
		t.Skip("requires a Guard-admitted target")
	}
	requireGuardedTestBoundary(t)
	input, err := os.ReadFile(os.Getenv("KPCP_E2E_CONFIG"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg configuration
	if err := json.Unmarshal(input, &cfg); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("KPCP_INFRA_RUN_ID") == "" || cfg.SecondContext != "kind-"+os.Getenv("KPCP_INFRA_SECOND_CLUSTER") {
		t.Fatal("a real independent Kubernetes target must be admitted")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = cfg.Kubeconfig
	rest, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{CurrentContext: cfg.SecondContext}).ClientConfig()
	if err != nil {
		t.Fatal(err)
	}
	kube, err := dynamic.NewForConfig(rest)
	if err != nil {
		t.Fatal(err)
	}
	nsName := fmt.Sprintf("kpcp-runtime-%d", time.Now().UnixNano())
	namespaces := kube.Resource(schema.GroupVersionResource{Version: "v1", Resource: "namespaces"})
	ns, err := namespaces.Create(ctx, &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "Namespace",
		"metadata": map[string]any{"name": nsName, "labels": map[string]string{"platform.example.io/e2e": nsName}},
	}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		closing, done := context.WithTimeout(context.Background(), 20*time.Second)
		defer done()
		uid := ns.GetUID()
		if err := namespaces.Delete(closing, nsName, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil {
			t.Error(err)
		}
	})
	const name, owner = "runtime", "kpcp-runtime-field-migration"
	gvr := schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	configmaps := kube.Resource(gvr).Namespace(nsName)
	desired := func(value string) *unstructured.Unstructured {
		return &unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "v1", "kind": "ConfigMap",
			"metadata": map[string]any{"name": name, "namespace": nsName},
			"data":     map[string]any{"value": value},
		}}
	}
	before, err := runtimer.Apply(ctx, kube, gvr, desired("initial"), owner)
	if err != nil {
		t.Fatal(err)
	}
	owned := desired("updated")
	owned.SetLabels(before.GetLabels())
	owned.SetResourceVersion(before.GetResourceVersion())
	raw, err := json.Marshal(owned)
	if err != nil {
		t.Fatal(err)
	}
	force := false
	if _, err := configmaps.Patch(ctx, name, types.ApplyPatchType, raw, metav1.PatchOptions{FieldManager: owner, Force: &force}); !apierrors.IsConflict(err) {
		t.Fatalf("original same-name Create/Apply conflict did not reproduce: %v", err)
	}
	updated, err := runtimer.Apply(ctx, kube, gvr, desired("updated"), owner)
	if err != nil || updated.GetUID() != before.GetUID() {
		t.Fatalf("the existing resource could not be migrated and updated in place: %v", err)
	}
	for _, manager := range updated.GetManagedFields() {
		if manager.Manager == owner && manager.Operation == metav1.ManagedFieldsOperationUpdate && manager.Subresource == "" {
			t.Fatal("the legacy creation entry remains")
		}
	}
	if _, err := configmaps.Patch(ctx, name, types.MergePatchType, []byte("{\"data\":{\"value\":\"external\",\"unrelated\":\"retained\"}}"),
		metav1.PatchOptions{FieldManager: "external-owner"}); err != nil {
		t.Fatal(err)
	}
	if _, err := runtimer.Apply(ctx, kube, gvr, desired("must-conflict"), owner); !apierrors.IsConflict(err) {
		t.Fatalf("the foreign manager's value must still conflict: %v", err)
	}
	live, err := configmaps.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	data, _, err := unstructured.NestedStringMap(live.Object, "data")
	if err != nil || live.GetUID() != before.GetUID() || data["value"] != "external" || data["unrelated"] != "retained" {
		t.Fatal("foreign fields or live identity changed")
	}
	recordGateEvidence(t, nsName, "runtime-field-migration", map[string]any{
		"objectUID": live.GetUID(), "originalSameManagerConflict": true,
		"legacyCreationEntryMigrated": true, "externalOwnerConflictPreserved": true,
	})
}
