package runtime

import (
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestHalterReadinessRequiresOneCurrentConvergenceCondition(t *testing.T) {
	runtime := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": HalterValkeyAPIVersion, "kind": "ValkeyCluster",
		"metadata": map[string]any{"name": "cache", "generation": int64(3)},
	}}
	available := map[string]any{"type": "Available", "status": "True"}
	for _, test := range []struct {
		name  string
		extra []any
		ready bool
	}{
		{name: "unpatched upstream"},
		{name: "stale generation", extra: []any{map[string]any{"type": "KPCPReady", "observedGeneration": int64(2), "status": "True", "reason": "Converged"}}},
		{name: "current unhealthy", extra: []any{map[string]any{"type": "KPCPReady", "observedGeneration": int64(3), "status": "False", "reason": "Reconciling"}}},
		{name: "current healthy", extra: []any{map[string]any{"type": "KPCPReady", "observedGeneration": int64(3), "status": "True", "reason": "Converged"}}, ready: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			object := runtime.DeepCopy()
			object.Object["status"] = map[string]any{"conditions": append([]any{available}, test.extra...)}
			got, reason, err := Ready(object)
			if err != nil || got != test.ready {
				t.Fatalf("ready=%v want=%v reason=%q err=%v", got, test.ready, reason, err)
			}
		})
	}
}
