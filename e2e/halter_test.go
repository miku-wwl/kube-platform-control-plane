package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"testing"
	"time"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	runtimer "github.com/miku-wwl/kube-platform-control-plane/internal/runtime"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const labValkeyImage = "ghcr.io/halter/valkey-server:9.1.3@sha256:daca57a01f02742c187801b6e71bae729e1b7f92118a5da045f0f18bfa9eeef8"

func runHalterComposition(t *testing.T, h *finalSafetyHarness, baseline *platform.EnvironmentClass, target client.Client, targetUID string) bool {
	t.Helper()
	if target == nil || targetUID == "" {
		t.Fatal("the Halter lane requires an independent enrolled target")
	}
	class := baseline.DeepCopy()
	class.ObjectMeta = metav1.ObjectMeta{Name: h.namespace + "-halter", Labels: map[string]string{"platform.example.io/e2e": h.namespace}}
	class.Status = platform.EnvironmentClassStatus{}
	class.Spec.Target.ClusterName = h.cfg.SecondContext
	class.Spec.Target.IncarnationID = targetUID
	class.Spec.Target.ConnectionProfileRef = "kubeconfig:" + h.cfg.SecondContext
	class.Spec.Inputs["target_cluster_name"] = h.cfg.SecondContext
	class.Spec.Inputs["target_endpoint"] = "kubeconfig:" + h.cfg.SecondContext
	class.Spec.Inputs["target_incarnation_id"] = targetUID
	class.Spec.Inputs["bucket_name"] = h.namespace + "-halter-cloud"
	class.Spec.DataRetentionPolicy = "Retain"
	storageClass := h.cfg.HalterStorageClass
	if storageClass == "" {
		storageClass = "kpcp-local-retain"
	}
	image := h.cfg.HalterValkeyImage
	if image == "" {
		image = labValkeyImage
	}
	class.Spec.RuntimeProfile = platform.RuntimeProfileSpec{OperatorManifestRef: "halter/valkey-cluster-operator@015921f26abe77fdb95ee78e5ea1bd452283f51f",
		ValkeyImage: image, ValkeyStorageClass: storageClass, ValkeyStorageSize: "1Gi"}
	if err := h.kube.Create(h.ctx, class); err != nil {
		t.Fatal(err)
	}
	h.await(t, "Halter Class ready", func() (bool, error) {
		err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(class), class)
		return err == nil && meta.IsStatusConditionTrue(class.Status.Conditions, "Ready"), err
	})
	env := &platform.PlatformEnvironment{ObjectMeta: metav1.ObjectMeta{Name: "cache", Namespace: h.namespace}, Spec: platform.PlatformEnvironmentSpec{
		ClassRef: &corev1.LocalObjectReference{Name: class.Name}, Capacity: platform.CapacitySpec{NodeCount: 1},
		Valkey: platform.ValkeyIntentSpec{Enabled: true, Shards: 3, Replicas: 1}}}
	if err := h.kube.Create(h.ctx, env); err != nil {
		t.Fatal(err)
	}
	stack := &platform.InfraStack{ObjectMeta: metav1.ObjectMeta{Name: "cache-infra", Namespace: h.namespace}}
	plan := h.savedPlan(t, stack, "Reconcile")
	targetNamespace := "valkey-" + env.Name + "-" + string(env.UID)
	if err := target.Get(h.ctx, client.ObjectKey{Name: targetNamespace}, &corev1.Namespace{}); !apierrors.IsNotFound(err) {
		t.Fatal("application namespace appeared before the independently approved infrastructure Apply: ", err)
	}
	apply, job := h.activeApply(t, stack, plan)
	h.verifySuccessfulApply(t, apply, job)
	return verifyHalterApplication(t, h, baseline, class, env, stack, target, targetUID, nil)
}

func verifyHalterApplication(t *testing.T, h *finalSafetyHarness, baseline, class *platform.EnvironmentClass, env *platform.PlatformEnvironment, stack *platform.InfraStack, target client.Client, targetUID string, progress *halterCheckpoint) bool {
	t.Helper()
	var appKey client.ObjectKey
	h.await(t, "target ResourceSet inventory records the Halter CR", func() (bool, error) {
		var set platform.ResourceSet
		if err := h.kube.Get(h.ctx, client.ObjectKey{Namespace: h.namespace, Name: "cache-resources"}, &set); err != nil {
			return false, client.IgnoreNotFound(err)
		}
		for _, item := range set.Status.Inventory {
			if item.Group == "cache.halter.io" && item.Kind == "ValkeyCluster" {
				appKey = client.ObjectKey{Namespace: item.Namespace, Name: item.Name}
				return item.UID != "" && item.OwnershipID == string(env.UID), nil
			}
		}
		return false, nil
	})
	app := &unstructured.Unstructured{}
	app.SetGroupVersionKind(schema.FromAPIVersionAndKind(runtimer.HalterValkeyAPIVersion, "ValkeyCluster"))
	lab := halterLab{h: h, target: target, app: app, key: appKey, environment: env}
	resumedAfterContraction := progress != nil && progress.Upgrade != nil && progress.Upgrade.ResumedAfterShardContraction
	resumedAfterRollout := resumedAfterContraction && progress.Upgrade.ResumedAfterFailedRollout
	first := lab.ready(t, "initial", 3, 1)
	if err := h.kube.Get(h.ctx, client.ObjectKey{Name: appKey.Namespace}, &corev1.Namespace{}); !apierrors.IsNotFound(err) {
		t.Fatal("application target namespace leaked into the management cluster: ", err)
	}
	if progress == nil || progress.ExpandedPodUID == "" {
		for index := 0; index < 12; index++ {
			if value := lab.command(t, first[0], "-c", "SET", fmt.Sprintf("kpcp-%02d", index), fmt.Sprintf("value-%02d", index)); value != "OK" {
				t.Fatal("Valkey write failed: ", value)
			}
		}
	}
	lab.readData(t, first[0])
	t.Logf("real Valkey ready on target %s; read back 12 keys across the cluster", targetUID)
	if h.cfg.HalterStorageClass != "" {
		if progress != nil && progress.ExpandedPodUID != "" {
			lab.verifyRetainedExpansion(t, progress, first)
		} else {
			lab.growValkeyFilesystem(t, first[0])
		}
		if !resumedAfterContraction && progress != nil && progress.Isolated != nil {
			shadow, isolatedStack := lab.verifyIsolatedCheckpoint(t, progress.Isolated, progress.Upgrade)
			lab.verifyApplicationIsolation(t, shadow, isolatedStack, first[0])
		} else if !resumedAfterContraction {
			isolationClass, fixtureName := class, "cache-isolated"
			if progress != nil && progress.Upgrade != nil {
				fixtureName = "cache-isolated-final"
				isolationClass = class.DeepCopy()
				isolationClass.Spec.Executor.Image = progress.Upgrade.RunnerImage
				isolationClass.Spec.RunnerProfile.Image = progress.Upgrade.RunnerImage
			}
			lab.proveApplicationIsolation(t, isolationClass, first[0], fixtureName)
		}
	}

	if !resumedAfterContraction {
		lab.resize(t, 4, 1)
		pods := lab.ready(t, "four-shards", 4, 1)
		lab.readData(t, pods[0])
		lab.resize(t, 3, 1)
	}
	pods := lab.ready(t, "three-shards", 3, 1)
	lab.readData(t, pods[0])
	if !resumedAfterRollout {
		lab.resize(t, 3, 2)
		pods = lab.ready(t, "two-replicas", 3, 2)
		lab.readData(t, pods[0])
		lab.resize(t, 3, 1)
		pods = lab.ready(t, "one-replica", 3, 1)
		lab.readData(t, pods[0])

		var primary *corev1.Pod
		for i := range pods {
			if strings.Contains(lab.command(t, pods[i], "INFO", "replication"), "role:master") {
				primary = &pods[i]
				break
			}
		}
		if primary == nil {
			t.Fatal("no real Valkey primary to disrupt")
		}
		priorUID := primary.UID
		primaryOwner := metav1.GetControllerOf(primary)
		if primaryOwner == nil {
			t.Fatal("primary has no StatefulSet owner")
		}
		if err := target.Delete(h.ctx, primary, client.Preconditions{UID: &priorUID}); err != nil {
			t.Fatal(err)
		}
		h.await(t, "primary Pod replaced", func() (bool, error) {
			var current corev1.Pod
			err := target.Get(h.ctx, client.ObjectKeyFromObject(primary), &current)
			return err == nil && current.UID != priorUID, client.IgnoreNotFound(err)
		})
		pods = lab.ready(t, "primary-pod-recovery", 3, 1)
		lab.readData(t, pods[0])
		promoted := ""
		for _, pod := range pods {
			owner := metav1.GetControllerOf(&pod)
			if owner != nil && owner.UID == primaryOwner.UID && pod.Name != primary.Name &&
				strings.Contains(lab.command(t, pod, "INFO", "replication"), "role:master") {
				promoted = pod.Name
			}
		}
		if promoted == "" && len(h.cfg.HalterDockerNodes) == 0 {
			t.Fatal("the disrupted shard did not retain a different primary")
		}
		recordGateEvidence(t, h.namespace, "halter-primary-recovered", map[string]any{
			"deletedUID": priorUID, "promoted": promoted, "replacementPods": lab.podRows(pods), "keysRead": 12,
		})
		if len(h.cfg.HalterDockerNodes) > 0 {
			pods = lab.failWorker(t, pods)
		}
	}

	targetCPU := int64(50)
	if resumedAfterRollout {
		targetCPU = 75
	}
	stopSampling, peak := lab.sampleRollingHealth()
	defer stopSampling()
	lab.patchApp(t, []byte(fmt.Sprintf(`{"spec":{"resources":{"requests":{"cpu":"%dm","memory":"96Mi"},"limits":{"cpu":"200m","memory":"256Mi"}}}}`, targetCPU)))
	pods = lab.ready(t, "rolling-resources", 3, 1)
	stopSampling()
	observation := <-peak
	recordGateEvidence(t, h.namespace, "halter-rollout-health", map[string]any{
		"maxUnavailablePods": observation.Count, "sampleIntervalMillis": 350,
		"peakObservedAt": observation.At, "readyAtPeak": observation.Ready,
	})
	if observation.Count != 1 {
		t.Fatalf("expected one observed unavailable Pod during the health-gated rollout, observed %d", observation.Count)
	}
	for _, pod := range pods {
		if pod.Spec.Containers[0].Resources.Requests.Cpu().MilliValue() != targetCPU {
			t.Fatal("rolling update left a Pod on the old template")
		}
	}
	lab.readData(t, pods[0])

	lab.patchApp(t, []byte(`{"spec":{"valkeyConfig":{"parameters":[{"name":"maxmemory-policy","value":"allkeys-lru"}]}}}`))
	pods = lab.ready(t, "config-converged", 3, 1)
	for _, pod := range pods {
		if value := lab.command(t, pod, "CONFIG", "GET", "maxmemory-policy"); !strings.Contains(value, "allkeys-lru") {
			t.Fatal("operator did not propagate the configured directive: ", value)
		}
	}
	if value := lab.command(t, pods[0], "CONFIG", "SET", "maxmemory-policy", "noeviction"); value != "OK" {
		t.Fatal("could not inject controlled runtime config drift")
	}
	lab.patchApp(t, []byte(`{"metadata":{"annotations":{"platform.example.io/drift-check":"one"}}}`))
	h.await(t, "Halter repairs runtime config drift", func() (bool, error) {
		return strings.Contains(lab.command(t, pods[0], "CONFIG", "GET", "maxmemory-policy"), "allkeys-lru"), nil
	})
	lab.readData(t, pods[0])
	recordGateEvidence(t, h.namespace, "halter-config-drift-reconciled", map[string]any{
		"appUID": app.GetUID(), "podUID": pods[0].UID, "injectedValue": "noeviction",
		"restoredValue": "allkeys-lru", "keysRead": 12,
	})

	var claims corev1.PersistentVolumeClaimList
	if err := target.List(h.ctx, &claims, client.InNamespace(appKey.Namespace)); err != nil || len(claims.Items) < 6 {
		t.Fatalf("expected an actual volume per live shard member: %v (%d)", err, len(claims.Items))
	}
	lab.expectRetainedVolumes(t, claims.Items)
	lab.holdApplicationDeletion(t, stack)
	destroy := h.savedPlan(t, stack, "Destroy")
	if err := target.Get(h.ctx, appKey, app); !apierrors.IsNotFound(err) {
		t.Fatal("the owned application was not removed before Terraform Destroy approval: ", err)
	}
	classes := []*platform.EnvironmentClass{baseline}
	if h.cfg.FinalSafetyFaultFile != "" {
		h.missingDestroyTerminal(t, stack, env, destroy)
		lab.expectRetainedVolumes(t, claims.Items)
		h.recoverEnvironment(t, stack.Name, env)
	} else {
		h.activeApply(t, stack, destroy)
		h.await(t, "normal composed environment finalization", func() (bool, error) {
			err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(env), env)
			return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
		})
		classes = append(classes, class)
	}
	lab.expectRetainedVolumes(t, claims.Items)
	for _, owned := range classes {
		if err := h.kube.Delete(h.ctx, owned, client.Preconditions{UID: &owned.UID}); err != nil {
			t.Fatal(err)
		}
		h.await(t, "normal Class deletion", func() (bool, error) {
			err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(owned), owned)
			return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
		})
	}
	t.Logf("application CR and environment finalized; verified Retain policy for %d bound volumes in %s", len(claims.Items), appKey.Namespace)
	if h.cfg.HalterStorageClass != "" {
		lab.releaseContractedTestVolumes(t)
		lab.releaseTestStorage(t, claims.Items)
	}
	return true
}

type halterLab struct {
	h           *finalSafetyHarness
	target      client.Client
	app         *unstructured.Unstructured
	key         client.ObjectKey
	environment *platform.PlatformEnvironment
}

func (l halterLab) ready(t *testing.T, phase string, shards, replicas int32) []corev1.Pod {
	t.Helper()
	// Halter can publish readiness on the next five-minute storage poll
	// after resharding. The live topology checks remain mandatory.
	deadline := time.Now().Add(10 * time.Minute)
	var pods corev1.PodList
	for {
		if err := l.target.Get(l.h.ctx, l.key, l.app); err != nil {
			t.Fatal(err)
		}
		if err := l.h.kube.Get(l.h.ctx, client.ObjectKeyFromObject(l.environment), l.environment); err != nil {
			t.Fatal(err)
		}
		platformReady := meta.FindStatusCondition(l.environment.Status.Conditions, "Ready")
		ready, _, err := runtimer.Ready(l.app)
		if err != nil {
			t.Fatal(err)
		}
		if ready && platformReady != nil && platformReady.Status == metav1.ConditionTrue && platformReady.ObservedGeneration == l.environment.Generation {
			var sets appsv1.StatefulSetList
			if err := l.target.List(l.h.ctx, &sets, client.InNamespace(l.key.Namespace), client.MatchingLabels{"cache/name": l.key.Name}); err != nil {
				t.Fatal(err)
			}
			if err := l.target.List(l.h.ctx, &pods, client.InNamespace(l.key.Namespace), client.MatchingLabels{"cache/name": l.key.Name}); err != nil {
				t.Fatal(err)
			}
			if len(sets.Items) == int(shards) && len(pods.Items) == int(shards*(replicas+1)) {
				nodes := map[string]map[string]bool{}
				for _, set := range sets.Items {
					if !hasOwnerUID(set.OwnerReferences, l.app.GetUID()) {
						t.Fatal("a StatefulSet lacks the Halter custom resource owner")
					}
					nodes[string(set.UID)] = map[string]bool{}
				}
				for _, pod := range pods.Items {
					owner := metav1.GetControllerOf(&pod)
					if owner == nil || nodes[string(owner.UID)] == nil || nodes[string(owner.UID)][pod.Spec.NodeName] {
						t.Fatal("pod has no owned StatefulSet or violates within-shard host anti-affinity")
					}
					nodes[string(owner.UID)][pod.Spec.NodeName] = true
				}
				sort.Slice(pods.Items, func(i, j int) bool { return pods.Items[i].Name < pods.Items[j].Name })
				info := l.command(t, pods.Items[0], "CLUSTER", "INFO")
				if strings.Contains(info, "cluster_state:ok") && strings.Contains(info, "cluster_slots_assigned:16384") {
					recordGateEvidence(t, l.h.namespace, "halter-"+phase, map[string]any{"cluster": l.app, "platformEnvironment": l.environment,
						"podIdentities": l.podRows(pods.Items), "clusterInfo": info})
					t.Logf("Valkey %s passed with %d shards, %d replicas per shard, %d pods and all 16384 slots", phase, shards, replicas, len(pods.Items))
					return pods.Items
				}
			}
		}
		if time.Now().After(deadline) || l.h.ctx.Err() != nil {
			recordGateEvidence(t, l.h.namespace, "halter-"+phase+"-timeout", map[string]any{"cluster": l.app, "environment": l.environment, "pods": l.podRows(pods.Items)})
			t.Fatalf("Valkey %s did not converge: platform=%v generation=%d", phase, platformReady, l.app.GetGeneration())
		}
		time.Sleep(2 * time.Second)
	}
}

func (l halterLab) resize(t *testing.T, shards, replicas int32) {
	t.Helper()
	if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		if err := l.h.kube.Get(l.h.ctx, client.ObjectKeyFromObject(l.environment), l.environment); err != nil {
			return err
		}
		l.environment.Spec.Valkey.Shards = shards
		l.environment.Spec.Valkey.Replicas = replicas
		return l.h.kube.Update(l.h.ctx, l.environment)
	}); err != nil {
		t.Fatal(err)
	}
}

func (l halterLab) patchApp(t *testing.T, patch []byte) {
	t.Helper()
	requireGuardedTestBoundary(t)
	var payload map[string]any
	if err := json.Unmarshal(patch, &payload); err != nil {
		t.Fatal(err)
	}
	if err := l.target.Get(l.h.ctx, l.key, l.app); err != nil {
		t.Fatal(err)
	}
	meta, _, _ := unstructured.NestedMap(payload, "metadata")
	if meta == nil {
		meta = map[string]any{}
	}
	meta["resourceVersion"] = l.app.GetResourceVersion()
	payload["metadata"] = meta
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.target.Patch(l.h.ctx, l.app, client.RawPatch("application/merge-patch+json", body)); err != nil {
		t.Fatal(err)
	}
}

func (l halterLab) command(t *testing.T, pod corev1.Pod, args ...string) string {
	t.Helper()
	output, err := l.podOutput(pod, append([]string{"valkey-cli", "--raw"}, args...)...)
	if err != nil {
		t.Fatalf("real valkey-cli %v: %v: %s", args, err, output)
	}
	return output
}

func (l halterLab) podOutput(pod corev1.Pod, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(l.h.ctx, 20*time.Second)
	defer cancel()
	flags := []string{"--kubeconfig", l.h.cfg.Kubeconfig, "--context", l.h.cfg.SecondContext, "-n", l.key.Namespace,
		"exec", pod.Name, "-c", "valkey-cluster-node", "--"}
	output, err := exec.CommandContext(ctx, "kubectl", append(flags, args...)...).CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

func (l halterLab) readData(t *testing.T, pod corev1.Pod) {
	t.Helper()
	for index := 0; index < 12; index++ {
		key, value := fmt.Sprintf("kpcp-%02d", index), fmt.Sprintf("value-%02d", index)
		if actual := l.command(t, pod, "-c", "GET", key); actual != value {
			t.Fatalf("data changed for %s: expected %q, got %q", key, value, actual)
		}
	}
}

func (l halterLab) podRows(pods []corev1.Pod) []map[string]any {
	rows := make([]map[string]any, 0, len(pods))
	for _, pod := range pods {
		images := map[string]string{}
		for _, status := range pod.Status.ContainerStatuses {
			images[status.Name] = status.ImageID
		}
		rows = append(rows, map[string]any{"name": pod.Name, "uid": pod.UID, "node": pod.Spec.NodeName, "ownerReferences": pod.OwnerReferences, "images": images})
	}
	return rows
}

type rollingHealthSample struct {
	Count int
	At    time.Time
	Ready []string
}

func (l halterLab) sampleRollingHealth() (context.CancelFunc, <-chan rollingHealthSample) {
	ctx, cancel := context.WithCancel(l.h.ctx)
	result := make(chan rollingHealthSample, 1)
	go func() {
		ticker := time.NewTicker(350 * time.Millisecond)
		defer ticker.Stop()
		var peak rollingHealthSample
		for {
			select {
			case <-ctx.Done():
				result <- peak
				return
			case <-ticker.C:
				var pods corev1.PodList
				if l.target.List(ctx, &pods, client.InNamespace(l.key.Namespace), client.MatchingLabels{"cache/name": l.key.Name}) != nil {
					continue
				}
				ready := make([]string, 0, len(pods.Items))
				for _, pod := range pods.Items {
					for _, condition := range pod.Status.Conditions {
						if condition.Type == corev1.PodReady && condition.Status == corev1.ConditionTrue && pod.DeletionTimestamp.IsZero() {
							ready = append(ready, pod.Name)
						}
					}
				}
				if unavailable := 6 - len(ready); unavailable > peak.Count {
					peak = rollingHealthSample{Count: unavailable, At: time.Now(), Ready: ready}
				}
			}
		}
	}()
	return cancel, result
}

func (l halterLab) expectRetainedVolumes(t *testing.T, claims []corev1.PersistentVolumeClaim) {
	t.Helper()
	var rows []map[string]any
	for _, claim := range claims {
		if claim.Spec.VolumeName == "" {
			t.Fatal("unbound test PVC has no matching retained volume")
		}
		var volume corev1.PersistentVolume
		if err := l.target.Get(l.h.ctx, client.ObjectKey{Name: claim.Spec.VolumeName}, &volume); err != nil {
			t.Fatal(err)
		}
		if volume.Spec.PersistentVolumeReclaimPolicy != corev1.PersistentVolumeReclaimRetain ||
			volume.Spec.ClaimRef == nil || volume.Spec.ClaimRef.UID != claim.UID {
			t.Fatal("volume does not retain the observed claim UID")
		}
		rows = append(rows, map[string]any{"volume": volume.Name, "phase": volume.Status.Phase, "claim": claim.Name,
			"claimUID": claim.UID, "ownerReferences": claim.OwnerReferences, "size": claim.Status.Capacity})
	}
	phase := "before"
	if err := l.target.Get(l.h.ctx, l.key, l.app); apierrors.IsNotFound(err) {
		phase = "after"
	}
	recordGateEvidence(t, l.h.namespace, "halter-retained-volumes-"+phase, rows)
}
