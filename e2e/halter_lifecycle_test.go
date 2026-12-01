package e2e

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	runtimer "github.com/miku-wwl/kube-platform-control-plane/internal/runtime"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (l halterLab) proveApplicationIsolation(t *testing.T, class *platform.EnvironmentClass, original corev1.Pod, fixtureName string) {
	t.Helper()
	h := l.h
	shadowClass := class.DeepCopy()
	suffix := strings.TrimPrefix(fixtureName, "cache-")
	shadowClass.ObjectMeta = metav1.ObjectMeta{Name: h.namespace + "-halter-" + suffix}
	shadowClass.Status = platform.EnvironmentClassStatus{}
	shadowClass.Spec.Inputs["bucket_name"] = h.namespace + "-halter-" + suffix + "-cloud"
	if err := h.kube.Create(h.ctx, shadowClass); err != nil {
		t.Fatal(err)
	}
	h.await(t, "independent Halter environment class", func() (bool, error) {
		err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(shadowClass), shadowClass)
		return err == nil && meta.IsStatusConditionTrue(shadowClass.Status.Conditions, "Ready"), err
	})
	shadow := &platform.PlatformEnvironment{
		ObjectMeta: metav1.ObjectMeta{Name: fixtureName, Namespace: h.namespace},
		Spec: platform.PlatformEnvironmentSpec{
			ClassRef: &corev1.LocalObjectReference{Name: shadowClass.Name},
			Capacity: platform.CapacitySpec{NodeCount: 1},
			Valkey:   platform.ValkeyIntentSpec{Enabled: true, Shards: 3, Replicas: 0},
		},
	}
	if err := h.kube.Create(h.ctx, shadow); err != nil {
		t.Fatal(err)
	}
	stack := &platform.InfraStack{ObjectMeta: metav1.ObjectMeta{Name: shadow.Name + "-infra", Namespace: h.namespace}}
	plan := h.savedPlan(t, stack, "Reconcile")
	expectedImage := shadowClass.Spec.Executor.Image
	if expectedImage == "" {
		expectedImage = shadowClass.Spec.RunnerProfile.Image
	}
	if plan.Spec.Executor.Image != expectedImage {
		t.Fatal("the new isolated application's Plan used another Runner image")
	}
	apply, job := h.activeApply(t, stack, plan)
	if apply.Spec.Executor.Image != expectedImage || len(job.Spec.Template.Spec.Containers) != 1 ||
		job.Spec.Template.Spec.Containers[0].Image != expectedImage {
		t.Fatal("the independent saved-plan Apply did not use the selected Runner image")
	}
	h.verifySuccessfulApply(t, apply, job)
	l.verifyApplicationIsolation(t, shadow, stack, original)
}

func (l halterLab) ownedHalterApplication(t *testing.T, environment *platform.PlatformEnvironment) (client.ObjectKey, *unstructured.Unstructured) {
	t.Helper()
	h := l.h
	key := client.ObjectKey{Namespace: environment.Namespace, Name: environment.Name + "-resources"}
	app := &unstructured.Unstructured{}
	app.SetGroupVersionKind(schema.FromAPIVersionAndKind(runtimer.HalterValkeyAPIVersion, "ValkeyCluster"))
	var targetKey client.ObjectKey
	h.await(t, "separate app identity published in the owned ResourceSet", func() (bool, error) {
		var set platform.ResourceSet
		if err := h.kube.Get(h.ctx, key, &set); err != nil {
			return false, client.IgnoreNotFound(err)
		}
		if !hasOwnerUID(set.OwnerReferences, environment.UID) {
			t.Fatal("the isolated ResourceSet does not belong to its environment")
		}
		for _, item := range set.Status.Inventory {
			if item.Group != "cache.halter.io" || item.Kind != "ValkeyCluster" {
				continue
			}
			if item.OwnershipID != string(environment.UID) || item.UID == "" || item.Namespace == "" {
				t.Fatal("the ResourceSet inventory contains an unowned ValkeyCluster")
			}
			targetKey = client.ObjectKey{Namespace: item.Namespace, Name: item.Name}
			if err := l.target.Get(h.ctx, targetKey, app); err != nil {
				return false, client.IgnoreNotFound(err)
			}
			if string(app.GetUID()) != item.UID {
				t.Fatal("the target namespace or app does not match the inventory")
			}
			return true, nil
		}
		return false, nil
	})
	return targetKey, app
}

func (l halterLab) verifyApplicationIsolation(t *testing.T, shadow *platform.PlatformEnvironment, stack *platform.InfraStack, original corev1.Pod) {
	t.Helper()
	h := l.h
	key, app := l.ownedHalterApplication(t, shadow)
	clone := halterLab{h: h, target: l.target, environment: shadow, key: key, app: app}
	pods := clone.ready(t, "isolated-ready", 3, 0)
	if clone.key.Namespace == l.key.Namespace || clone.app.GetUID() == l.app.GetUID() {
		t.Fatal("separate platform environments shared their target application identity")
	}
	if clone.command(t, pods[0], "-c", "GET", "kpcp-00") != "" {
		t.Fatal("the second environment inherited data from the first")
	}
	if clone.command(t, pods[0], "-c", "SET", "kpcp-00", "second-environment") != "OK" ||
		clone.command(t, pods[0], "-c", "GET", "kpcp-00") != "second-environment" {
		t.Fatal("the second Valkey data plane did not retain its own value")
	}
	l.readData(t, original)
	if err := h.kube.Delete(h.ctx, shadow, client.Preconditions{UID: &shadow.UID}); err != nil {
		t.Fatal(err)
	}
	destroy := h.savedPlan(t, stack, "Destroy")
	if err := l.target.Get(h.ctx, clone.key, clone.app); !apierrors.IsNotFound(err) {
		t.Fatal("isolated app still existed before its Destroy approval: ", err)
	}
	h.activeApply(t, stack, destroy)
	h.await(t, "independent Valkey environment finalized normally", func() (bool, error) {
		err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(shadow), shadow)
		return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
	})
	l.readData(t, original)
	var claims corev1.PersistentVolumeClaimList
	if err := l.target.List(h.ctx, &claims, client.InNamespace(clone.key.Namespace)); err != nil || len(claims.Items) != 3 {
		t.Fatal("expected independent retained claims after removing the second app: ", err)
	}
	clone.expectRetainedVolumes(t, claims.Items)
	clone.releaseTestStorage(t, claims.Items)
	h.removeRecoveryClass(t, shadow)
	recordGateEvidence(t, h.namespace, "halter-environment-isolation", map[string]any{
		"originalNamespace": l.key.Namespace, "otherNamespace": clone.key.Namespace, "retainedClaims": len(claims.Items),
		"secondApplicationRemoved": true, "originalKeysUnaffected": 12,
	})
}

func (l halterLab) releaseContractedTestVolumes(t *testing.T) {
	t.Helper()
	if err := l.target.Get(l.h.ctx, l.key, l.app); !apierrors.IsNotFound(err) {
		t.Fatal("the exact application must be absent before reclaiming scaled test volumes: ", err)
	}
	var namespace corev1.Namespace
	if err := l.target.Get(l.h.ctx, client.ObjectKey{Name: l.key.Namespace}, &namespace); err != nil {
		t.Fatal(err)
	}
	if namespace.Labels["platform.example.io/managed-by"] != "platform-control-plane" ||
		namespace.Labels["platform.example.io/ownership-id"] != string(l.environment.UID) {
		t.Fatal("the volume namespace must belong to this exact test environment")
	}
	var volumes corev1.PersistentVolumeList
	if err := l.target.List(l.h.ctx, &volumes); err != nil {
		t.Fatal(err)
	}
	claimName := regexp.MustCompile("^valkey-data-valkey-(3-[01]|[0-2]-2)$")
	var reclaimed []map[string]string
	for _, volume := range volumes.Items {
		ref := volume.Spec.ClaimRef
		if ref == nil || ref.Namespace != namespace.Name || volume.Status.Phase != corev1.VolumeReleased {
			continue
		}
		if !claimName.MatchString(ref.Name) || ref.UID == "" || volume.Name != "pvc-"+string(ref.UID) ||
			volume.Spec.StorageClassName != l.h.cfg.HalterStorageClass ||
			volume.Spec.PersistentVolumeReclaimPolicy != corev1.PersistentVolumeReclaimRetain ||
			volume.Spec.CSI == nil || volume.Spec.CSI.Driver != "rawfile.csi.openebs.io" ||
			volume.Spec.CSI.VolumeHandle != volume.Name {
			t.Fatal("an unreviewed Released volume remains in the test namespace: ", volume.Name)
		}
		var claim corev1.PersistentVolumeClaim
		if err := l.target.Get(l.h.ctx, client.ObjectKey{Namespace: ref.Namespace, Name: ref.Name}, &claim); !apierrors.IsNotFound(err) {
			t.Fatal("the original scaled claim must be absent before its retained volume is reclaimed: ", err)
		}
		uid, resourceVersion := volume.UID, volume.ResourceVersion
		volume.Spec.PersistentVolumeReclaimPolicy = corev1.PersistentVolumeReclaimDelete
		if err := l.target.Update(l.h.ctx, &volume); err != nil {
			t.Fatal("could not change the exact Released volume's reclaim policy: ", err)
		}
		reclaimed = append(reclaimed, map[string]string{
			"volumeName": volume.Name, "volumeUID": string(uid), "claimUID": string(ref.UID),
			"claimName": ref.Name, "previousPolicy": "Retain", "previousPhase": "Released", "resourceVersion": resourceVersion,
		})
	}
	for _, volume := range reclaimed {
		l.h.await(t, "CSI reclaims an exact retained volume after scale-down", func() (bool, error) {
			err := l.target.Get(l.h.ctx, client.ObjectKey{Name: volume["volumeName"]}, &corev1.PersistentVolume{})
			return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
		})
	}
	recordGateEvidence(t, l.h.namespace, "halter-scaled-volume-reclamation", map[string]any{
		"namespaceUID": namespace.UID, "volumes": reclaimed, "allVolumesAbsent": true,
	})
}

// Reclaim the explicitly disposable test volumes only after retention was
// measured. Kubernetes and the CSI driver perform the actual volume deletion.
func (l halterLab) releaseTestStorage(t *testing.T, claims []corev1.PersistentVolumeClaim) {
	t.Helper()
	if err := l.target.Get(l.h.ctx, l.key, l.app); !apierrors.IsNotFound(err) {
		t.Fatal("the application must be absent before disposing its test volumes: ", err)
	}
	var ns corev1.Namespace
	if err := l.target.Get(l.h.ctx, client.ObjectKey{Name: l.key.Namespace}, &ns); err != nil {
		t.Fatal(err)
	}
	volumes := make([]map[string]string, 0, len(claims))
	for _, claim := range claims {
		var live corev1.PersistentVolumeClaim
		if err := l.target.Get(l.h.ctx, client.ObjectKeyFromObject(&claim), &live); err != nil {
			t.Fatal(err)
		}
		if live.UID != claim.UID || live.Namespace != ns.Name || live.Spec.VolumeName != claim.Spec.VolumeName ||
			live.Spec.StorageClassName == nil || *live.Spec.StorageClassName != l.h.cfg.HalterStorageClass {
			t.Fatal("the test volume no longer matches its captured claim and class")
		}
		var volume corev1.PersistentVolume
		key := client.ObjectKey{Name: live.Spec.VolumeName}
		if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
			if err := l.target.Get(l.h.ctx, key, &volume); err != nil {
				return err
			}
			if volume.Spec.ClaimRef == nil || volume.Spec.ClaimRef.UID != claim.UID ||
				volume.Spec.PersistentVolumeReclaimPolicy != corev1.PersistentVolumeReclaimRetain ||
				volume.Spec.CSI == nil || volume.Spec.CSI.Driver != "rawfile.csi.openebs.io" {
				t.Fatal("refusing to dispose a volume outside the retained test identity")
			}
			volume.Spec.PersistentVolumeReclaimPolicy = corev1.PersistentVolumeReclaimDelete
			return l.target.Update(l.h.ctx, &volume)
		}); err != nil {
			t.Fatal(err)
		}
		if err := l.target.Delete(l.h.ctx, &live, client.Preconditions{UID: &live.UID, ResourceVersion: &live.ResourceVersion}); err != nil {
			t.Fatal(err)
		}
		volumes = append(volumes, map[string]string{"volumeName": volume.Name, "volumeUID": string(volume.UID), "claimUID": string(live.UID)})
	}
	for _, volume := range volumes {
		l.h.await(t, "CSI reclaims the exact disposable test volume", func() (bool, error) {
			err := l.target.Get(l.h.ctx, client.ObjectKey{Name: volume["volumeName"]}, &corev1.PersistentVolume{})
			return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
		})
	}
	if err := l.target.Delete(l.h.ctx, &ns, client.Preconditions{UID: &ns.UID}); err != nil {
		t.Fatal(err)
	}
	l.h.await(t, "empty owned application namespace deleted normally", func() (bool, error) {
		err := l.target.Get(l.h.ctx, client.ObjectKeyFromObject(&ns), &corev1.Namespace{})
		return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
	})
	recordGateEvidence(t, l.h.namespace, "halter-disposed-test-storage-"+l.environment.Name, map[string]any{
		"namespaceUID": ns.UID, "volumes": volumes, "allVolumesAbsent": true,
	})
}

const halterDeletionHold = "platform.example.io/test-hold-application"

func updateHalterDeletionHold(ctx context.Context, target client.Client, app *unstructured.Unstructured, uid types.UID, hold bool) error {
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		current := app.DeepCopy()
		if err := target.Get(ctx, client.ObjectKeyFromObject(app), current); err != nil {
			return err
		}
		if current.GetUID() != uid {
			return fmt.Errorf("application UID changed during deletion sequencing")
		}
		marks := current.GetFinalizers()
		if slices.Contains(marks, halterDeletionHold) == hold {
			return nil
		}
		if hold {
			marks = append(marks, halterDeletionHold)
		} else {
			marks = slices.DeleteFunc(marks, func(existing string) bool { return existing == halterDeletionHold })
		}
		current.SetFinalizers(marks)
		return target.Update(ctx, current)
	})
}

func clearHalterDeletionHold(target client.Client, app *unstructured.Unstructured, uid types.UID) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return client.IgnoreNotFound(updateHalterDeletionHold(ctx, target, app, uid, false))
}

func (l halterLab) holdApplicationDeletion(t *testing.T, stack *platform.InfraStack) {
	t.Helper()
	appUID := l.app.GetUID()
	if err := updateHalterDeletionHold(l.h.ctx, l.target, l.app, appUID, true); err != nil {
		t.Fatal(err)
	}
	held := true
	t.Cleanup(func() {
		if held {
			if err := clearHalterDeletionHold(l.target, l.app, appUID); err != nil {
				t.Error(err)
			}
		}
	})
	if err := l.h.kube.Delete(l.h.ctx, l.environment, client.Preconditions{UID: &l.environment.UID}); err != nil {
		t.Fatal(err)
	}
	l.h.await(t, "application is terminating under the test-owned blocker", func() (bool, error) {
		if err := l.target.Get(l.h.ctx, l.key, l.app); err != nil {
			return false, err
		}
		return l.app.GetDeletionTimestamp() != nil && slices.Contains(l.app.GetFinalizers(), halterDeletionHold), nil
	})
	if err := l.h.kube.Get(l.h.ctx, client.ObjectKeyFromObject(stack), stack); err != nil {
		t.Fatal(err)
	}
	if !stack.Spec.MutationFence || stack.Spec.DesiredState == platform.DesiredStateDestroy {
		t.Fatal("the infrastructure should remain fenced while application deletion is still pending")
	}
	for _, run := range l.h.runs(t, stack.Name) {
		if run.Spec.PlanMode == "Destroy" {
			t.Fatal("an infrastructure Destroy was admitted before the app UID cleared")
		}
	}
	recordGateEvidence(t, l.h.namespace, "halter-app-before-destroy", map[string]any{
		"appUID": appUID, "stackUID": stack.UID, "mutationFence": stack.Spec.MutationFence,
		"observedAppDeletion": l.app.GetDeletionTimestamp(), "destroyRunCount": 0,
	})
	if err := updateHalterDeletionHold(l.h.ctx, l.target, l.app, appUID, false); err != nil {
		t.Fatal(err)
	}
	held = false
}
