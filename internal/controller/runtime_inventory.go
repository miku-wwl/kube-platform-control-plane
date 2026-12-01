package controller

import (
	"context"
	"fmt"
	"reflect"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	runtimer "github.com/miku-wwl/kube-platform-control-plane/internal/runtime"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

func (r *ResourceSetReconciler) recordRuntimeIntent(ctx context.Context, object *platform.ResourceSet, target runtimer.TargetIdentity, objects []runtimer.BootstrapObject) error {
	known := make(map[string]bool)
	for _, item := range object.Status.Inventory {
		known[inventoryKey(item.Group, item.Version, item.Resource, item.Namespace, item.Name)] = true
	}
	digest, err := target.Digest()
	if err != nil {
		return err
	}
	var pending []runtimer.InventoryItem
	for _, desired := range objects {
		item := runtimer.InventoryItem{TargetIdentityDigest: digest, Group: desired.GVR.Group, Version: desired.GVR.Version,
			Resource: desired.GVR.Resource, Kind: desired.Object.GetKind(), Namespace: desired.Object.GetNamespace(),
			Name: desired.Object.GetName(), OwnershipID: desired.OwnershipID, DeletionPolicy: desired.DeletionPolicy, ReadinessPolicy: desired.ReadinessPolicy}
		if !runtimer.IsProtected(item) && !known[inventoryKey(item.Group, item.Version, item.Resource, item.Namespace, item.Name)] {
			pending = append(pending, item)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	if err := validateInventorySize(pending); err != nil {
		return err
	}
	object.Status.PendingInventory = inventoryStatus(pending)
	return r.Status().Update(ctx, object)
}

func (r *ResourceSetReconciler) resolveRuntimeIntent(ctx context.Context, object *platform.ResourceSet, target runtimer.TargetIdentity, targetClient dynamic.Interface) error {
	if len(object.Status.PendingInventory) == 0 {
		return nil
	}
	digest, err := target.Digest()
	if err != nil {
		return err
	}
	for _, pending := range object.Status.PendingInventory {
		if pending.TargetIdentityDigest != digest {
			return fmt.Errorf("pending runtime intent target identity changed")
		}
		gvr := schema.GroupVersionResource{Group: pending.Group, Version: pending.Version, Resource: pending.Resource}
		var endpoint dynamic.ResourceInterface = targetClient.Resource(gvr)
		if pending.Namespace != "" {
			endpoint = targetClient.Resource(gvr).Namespace(pending.Namespace)
		}
		live, err := endpoint.Get(ctx, pending.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !runtimer.OwnsRuntimeObject(live, pending.OwnershipID) {
			continue
		}
		item := inventoryFromStatus(pending)
		item.UID = string(live.GetUID())
		if item.UID == "" || live.GetKind() != pending.Kind {
			return fmt.Errorf("pending runtime object did not return the expected kind and a UID")
		}
		mergeRuntimeInventory(object, []runtimer.InventoryItem{item})
	}
	object.Status.PendingInventory = nil
	return r.Status().Update(ctx, object)
}

func (r *ResourceSetReconciler) recordRuntimeResults(ctx context.Context, object *platform.ResourceSet, entries []runtimer.InventoryItem, complete bool) error {
	if len(entries) == 0 && (!complete || len(object.Status.PendingInventory) == 0) {
		return nil
	}
	before := object.Status.DeepCopy()
	mergeRuntimeInventory(object, entries)
	if complete {
		object.Status.PendingInventory = nil
	}
	if reflect.DeepEqual(*before, object.Status) {
		return nil
	}
	return r.Status().Update(ctx, object)
}

func mergeRuntimeInventory(object *platform.ResourceSet, entries []runtimer.InventoryItem) {
	if len(entries) == 0 {
		return
	}
	key := func(item platform.InventoryItemStatus) string {
		return inventoryKey(item.Group, item.Version, item.Resource, item.Namespace, item.Name)
	}
	index := make(map[string]int, len(object.Status.Inventory))
	for i, item := range object.Status.Inventory {
		index[key(item)] = i
	}
	for _, entry := range inventoryStatus(entries) {
		if i, ok := index[key(entry)]; ok {
			object.Status.Inventory[i] = entry
		} else {
			index[key(entry)] = len(object.Status.Inventory)
			object.Status.Inventory = append(object.Status.Inventory, entry)
		}
	}
	object.Status.InventoryItems = int32(len(object.Status.Inventory))
}
