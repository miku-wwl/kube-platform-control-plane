package e2e

import (
	"context"
	"testing"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	runtimer "github.com/miku-wwl/kube-platform-control-plane/internal/runtime"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type halterSmoke struct {
	target dynamic.Interface
	item   platform.InventoryItemStatus
}

func newHalterSmoke(t *testing.T, ctx context.Context, cfg labConfig, class *platform.EnvironmentClass) *halterSmoke {
	t.Helper()
	target, err := dynamic.NewForConfig(cfg.kubeREST(t, cfg.targetContext(t)))
	must(t, err)
	namespaces := target.Resource(schema.GroupVersionResource{Version: "v1", Resource: "namespaces"})
	system, err := namespaces.Get(ctx, "kube-system", metav1.GetOptions{})
	must(t, err)
	if class.Spec.Target.Provider != "kubernetes" || string(system.GetUID()) != class.Spec.Target.IncarnationID {
		t.Fatal("the Halter Class must bind the actual admitted target incarnation")
	}
	return &halterSmoke{target: target}
}

func (h *halterSmoke) checkReady(t *testing.T, ctx context.Context, kube client.Client, env *platform.PlatformEnvironment) {
	t.Helper()
	if env.Status.ResourceSetRef == nil {
		t.Fatal("the Environment did not report a ResourceSet")
	}
	var resources platform.ResourceSet
	must(t, kube.Get(ctx, client.ObjectKey{Namespace: env.Namespace, Name: env.Status.ResourceSetRef.Name}, &resources))
	if owner := metav1.GetControllerOf(&resources); owner == nil || owner.UID != env.UID {
		t.Fatal("the ResourceSet is not owned by the smoke Environment")
	}
	for _, item := range resources.Status.Inventory {
		if item.Group == "cache.halter.io" && item.Kind == "ValkeyCluster" {
			if h.item.UID != "" || item.UID == "" || item.OwnershipID != string(env.UID) {
				t.Fatal("expected one owned ValkeyCluster in the ResourceSet inventory")
			}
			h.item = item
		}
	}
	if h.item.UID == "" {
		t.Fatal("the ResourceSet did not inventory a Halter ValkeyCluster")
	}
	actual, err := h.valkey().Get(ctx, h.item.Name, metav1.GetOptions{})
	must(t, err)
	ready, reason, err := runtimer.Ready(actual)
	must(t, err)
	if string(actual.GetUID()) != h.item.UID || !runtimer.OwnsRuntimeObject(actual, string(env.UID)) || !ready {
		t.Fatalf("the current owned Halter object was not ready: %s", reason)
	}
}

func (h *halterSmoke) checkPruned(t *testing.T, ctx context.Context) {
	t.Helper()
	if _, err := h.valkey().Get(ctx, h.item.Name, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("the ValkeyCluster survived Environment finalization: %v", err)
	}
	namespaces := h.target.Resource(schema.GroupVersionResource{Version: "v1", Resource: "namespaces"})
	if _, err := namespaces.Get(ctx, h.item.Namespace, metav1.GetOptions{}); err != nil {
		t.Fatalf("Halter's retained namespace is unavailable: %v", err)
	}
}

func (h *halterSmoke) valkey() dynamic.ResourceInterface {
	item := h.item
	return h.target.Resource(schema.GroupVersionResource{Group: item.Group, Version: item.Version, Resource: item.Resource}).Namespace(item.Namespace)
}
