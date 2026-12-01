package controller

import (
	"context"
	"encoding/json"
	"fmt"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	runtimer "github.com/miku-wwl/kube-platform-control-plane/internal/runtime"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/dynamic"
)

const halterPinnedManifest = "halter/valkey-cluster-operator@015921f26abe77fdb95ee78e5ea1bd452283f51f"

func environmentRuntimeObjects(env *platform.PlatformEnvironment, class *platform.EnvironmentClass) ([]platform.RuntimeObject, error) {
	objects := classRuntimeObjects(class)
	if !env.Spec.Valkey.Enabled {
		return objects, nil
	}
	if class == nil {
		return nil, fmt.Errorf("Halter Valkey requires a versioned EnvironmentClass")
	}
	profile := class.Spec.RuntimeProfile
	if env.UID == "" || env.Spec.Valkey.Shards < 1 || env.Spec.Valkey.Replicas < 0 {
		return nil, fmt.Errorf("Halter Valkey requires a persisted environment, positive shards and non-negative replicas")
	}
	if profile.OperatorManifestRef != halterPinnedManifest || !immutableImage.MatchString(profile.ValkeyImage) {
		return nil, fmt.Errorf("the class must select the reviewed Halter operator contract and an immutable Valkey image")
	}
	if class.Spec.DataRetentionPolicy != "Retain" || profile.ValkeyStorageClass == "" || len(validation.IsDNS1123Subdomain(profile.ValkeyStorageClass)) != 0 {
		return nil, fmt.Errorf("Halter Valkey requires Retain data policy and an explicit StorageClass")
	}
	size := "1Gi"
	if profile.ValkeyStorageSize != "" {
		request, err := resource.ParseQuantity(profile.ValkeyStorageSize)
		if err != nil || request.Sign() <= 0 {
			return nil, fmt.Errorf("Valkey storage size must be a positive Kubernetes quantity")
		}
		size = request.String()
	}
	namespace := boundedResourceName("valkey-" + env.Name + "-" + string(env.UID))
	rawNamespace, err := json.Marshal(map[string]any{
		"apiVersion": "v1", "kind": "Namespace",
		"metadata": map[string]any{"name": namespace},
	})
	if err != nil {
		return nil, err
	}
	rawValkey, err := json.Marshal(map[string]any{
		"apiVersion": runtimer.HalterValkeyAPIVersion, "kind": "ValkeyCluster",
		"metadata": map[string]any{"name": "valkey", "namespace": namespace},
		"spec": map[string]any{
			"shards": env.Spec.Valkey.Shards, "replicas": env.Spec.Valkey.Replicas,
			"image": profile.ValkeyImage, "requireHostAntiAffinity": true,
			"storage": map[string]any{
				"storageClassName": profile.ValkeyStorageClass,
				"accessModes":      []string{"ReadWriteOnce"},
				"resources":        map[string]any{"requests": map[string]string{"storage": size}},
			},
		},
	})
	if err != nil {
		return nil, err
	}
	return append(objects,
		platform.RuntimeObject{Version: "v1", Resource: "namespaces", Object: apiextensionsv1.JSON{Raw: rawNamespace}, Wave: 0, ReadinessPolicy: "RequireReady", DeletionPolicy: "Retain"},
		platform.RuntimeObject{Group: "cache.halter.io", Version: "v1alpha1", Resource: "valkeyclusters", Object: apiextensionsv1.JSON{Raw: rawValkey}, Wave: 1, ReadinessPolicy: "RequireReady", DeletionPolicy: "Prune"},
	), nil
}

func requireRetainedValkeyStorage(ctx context.Context, target dynamic.Interface, objects []runtimer.BootstrapObject) error {
	gvr := schema.GroupVersionResource{Group: "storage.k8s.io", Version: "v1", Resource: "storageclasses"}
	for _, item := range objects {
		if item.Object.GetAPIVersion() != runtimer.HalterValkeyAPIVersion || item.Object.GetKind() != "ValkeyCluster" {
			continue
		}
		name, _, _ := unstructured.NestedString(item.Object.Object, "spec", "storage", "storageClassName")
		if name == "" {
			return fmt.Errorf("Halter Valkey requires an explicit Retain StorageClass")
		}
		class, err := target.Resource(gvr).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("verify Valkey storage policy: %w", err)
		}
		policy, _, _ := unstructured.NestedString(class.Object, "reclaimPolicy")
		if policy != "Retain" {
			return fmt.Errorf("Valkey StorageClass %q must use Retain", name)
		}
	}
	return nil
}
