package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/util/csaupgrade"
)

const managedByLabel = "platform.example.io/managed-by"
const ownershipIDLabel = "platform.example.io/ownership-id"

type TargetIdentity struct {
	Provider      string `json:"provider"`
	Account       string `json:"account,omitempty"`
	Region        string `json:"region,omitempty"`
	ClusterName   string `json:"clusterName"`
	ClusterID     string `json:"clusterID,omitempty"`
	ClusterARN    string `json:"clusterARN,omitempty"`
	IncarnationID string `json:"incarnationID,omitempty"`
}

type InventoryItem struct {
	TargetIdentityDigest string `json:"targetIdentityDigest"`
	Group                string `json:"group"`
	Version              string `json:"version"`
	Resource             string `json:"resource"`
	Kind                 string `json:"kind"`
	Namespace            string `json:"namespace,omitempty"`
	Name                 string `json:"name"`
	UID                  string `json:"uid"`
	OwnershipID          string `json:"ownershipID,omitempty"`
	ReadinessPolicy      string `json:"readinessPolicy,omitempty"`
	DeletionPolicy       string `json:"deletionPolicy,omitempty"`
}

func (i TargetIdentity) Digest() (string, error) {
	encoded, err := json.Marshal(i)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(hash[:]), nil
}

func Apply(ctx context.Context, client dynamic.Interface, gvr schema.GroupVersionResource, object *unstructured.Unstructured, fieldManager string) (*unstructured.Unstructured, error) {
	if client == nil {
		return nil, fmt.Errorf("target dynamic client is required")
	}
	if err := ValidateRuntimeObject(object); err != nil {
		return nil, err
	}
	if fieldManager == "" {
		return nil, fmt.Errorf("field manager is required")
	}
	labels := object.GetLabels()
	if labels == nil {
		labels = map[string]string{}
	}
	labels[managedByLabel] = "platform-control-plane"
	if ownershipID := labels[ownershipIDLabel]; ownershipID == "" {
		labels[ownershipIDLabel] = fieldManager
	}
	object.SetLabels(labels)
	var resource dynamic.ResourceInterface
	if object.GetNamespace() != "" {
		resource = client.Resource(gvr).Namespace(object.GetNamespace())
	} else {
		resource = client.Resource(gvr)
	}
	if _, supplied := object.Object["status"]; supplied {
		return nil, fmt.Errorf("runtime desired objects cannot set status")
	}
	object.SetManagedFields(nil)
	live, err := resource.Get(ctx, object.GetName(), metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return resource.Create(ctx, object, metav1.CreateOptions{FieldManager: fieldManager})
	}
	if err != nil {
		return nil, err
	}
	if !OwnsRuntimeObject(live, labels[ownershipIDLabel]) || !live.GetDeletionTimestamp().IsZero() {
		return nil, fmt.Errorf("runtime object %s/%s is unavailable or has a different owner", object.GetNamespace(), object.GetName())
	}
	// Create is an Update manager entry in Kubernetes even when it names the
	// same manager. Move that entry to Apply with the live resourceVersion.
	// Retain the separate ownership of every other manager and subresource.
	migration, err := csaupgrade.UpgradeManagedFieldsPatch(live, sets.New(fieldManager), fieldManager)
	if err != nil {
		return nil, fmt.Errorf("prepare runtime field ownership migration: %w", err)
	}
	if len(migration) > 0 {
		uid := live.GetUID()
		live, err = resource.Patch(ctx, object.GetName(), types.JSONPatchType, migration, metav1.PatchOptions{})
		if err != nil {
			return nil, fmt.Errorf("migrate runtime field ownership: %w", err)
		}
		if live.GetUID() != uid || !OwnsRuntimeObject(live, labels[ownershipIDLabel]) || !live.GetDeletionTimestamp().IsZero() {
			return nil, fmt.Errorf("runtime object %s/%s changed ownership during migration", object.GetNamespace(), object.GetName())
		}
	}
	object.SetResourceVersion(live.GetResourceVersion())
	encoded, err := json.Marshal(object.Object)
	if err != nil {
		return nil, err
	}
	force := false
	return resource.Patch(ctx, object.GetName(), types.ApplyPatchType, encoded, metav1.PatchOptions{FieldManager: fieldManager, Force: &force})
}

func OwnsRuntimeObject(object *unstructured.Unstructured, owner string) bool {
	labels := object.GetLabels()
	return owner != "" && labels[managedByLabel] == "platform-control-plane" && labels[ownershipIDLabel] == owner
}

func ValidateRuntimeObject(object *unstructured.Unstructured) error {
	if object == nil || object.GetName() == "" || object.GroupVersionKind().Kind == "" {
		return fmt.Errorf("runtime object kind and name are required")
	}
	if object.GetKind() == "Secret" {
		if _, found, _ := unstructured.NestedFieldNoCopy(object.Object, "data"); found {
			return fmt.Errorf("inline Secret data is forbidden")
		}
		if _, found, _ := unstructured.NestedFieldNoCopy(object.Object, "stringData"); found {
			return fmt.Errorf("inline Secret stringData is forbidden")
		}
	}
	return nil
}

func InventoryFor(object *unstructured.Unstructured, target TargetIdentity) (InventoryItem, error) {
	if object == nil || object.GetName() == "" || object.GetUID() == "" {
		return InventoryItem{}, fmt.Errorf("inventory requires object name and UID")
	}
	targetDigest, err := target.Digest()
	if err != nil {
		return InventoryItem{}, err
	}
	gvk := object.GroupVersionKind()
	return InventoryItem{TargetIdentityDigest: targetDigest, Group: gvk.Group, Version: gvk.Version, Kind: gvk.Kind, Namespace: object.GetNamespace(), Name: object.GetName(), UID: string(object.GetUID())}, nil
}

func ValidatePrune(item InventoryItem, target TargetIdentity, object *unstructured.Unstructured) error {
	targetDigest, err := target.Digest()
	if err != nil {
		return err
	}
	if item.TargetIdentityDigest != targetDigest {
		return fmt.Errorf("prune target identity mismatch")
	}
	if object == nil || string(object.GetUID()) != item.UID {
		return fmt.Errorf("prune UID mismatch")
	}
	if object.GetLabels()[managedByLabel] != "platform-control-plane" {
		return fmt.Errorf("prune ownership label missing")
	}
	if item.OwnershipID != "" && object.GetLabels()[ownershipIDLabel] != item.OwnershipID {
		return fmt.Errorf("prune ownership identity mismatch")
	}
	if IsProtected(item) {
		return fmt.Errorf("protected resource cannot be pruned")
	}
	return nil
}

func IsProtected(item InventoryItem) bool {
	if item.DeletionPolicy == "Retain" {
		return true
	}
	if item.Kind == "Namespace" || item.Kind == "PersistentVolumeClaim" || item.Kind == "CustomResourceDefinition" {
		return true
	}
	return strings.EqualFold(item.Namespace, "kube-system")
}
