package e2e

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (l halterLab) volumeGeometry(t *testing.T, pod corev1.Pod) (total, used, available int64) {
	t.Helper()
	output, err := l.podOutput(pod, "df", "-Pk", "/data")
	if err != nil {
		t.Fatalf("read the mounted Valkey filesystem: %v: %s", err, output)
	}
	lines := strings.Split(output, "\n")
	fields := strings.Fields(lines[len(lines)-1])
	if len(fields) < 6 || fields[len(fields)-1] != "/data" {
		t.Fatalf("expected an independent mount at /data: %s", output)
	}
	parse := func(value string) int64 {
		number, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			t.Fatal("invalid df geometry: ", err)
		}
		return number
	}
	return parse(fields[1]), parse(fields[2]), parse(fields[3])
}

func (l halterLab) growValkeyFilesystem(t *testing.T, pod corev1.Pod) {
	t.Helper()
	requireGuardedTestBoundary(t)
	prior, used, available := l.volumeGeometry(t, pod)
	if prior < 800_000 || prior > 1_100_000 || used*2 >= used+available {
		t.Fatal("test requires a nearly empty independent 1 GiB filesystem")
	}
	// Allocate enough real ext4 blocks to cross Halter's 50% threshold.
	// Limit the write to this disposable test file on a single member.
	mib := ((used+available)*60/100-used+1023)/1024 + 1
	if mib <= 0 || mib > 700 || available-mib*1024 < 128*1024 {
		t.Fatal("bounded growth workload is outside the storage budget")
	}
	fill := "/data/.kpcp-test-expand-" + string(l.environment.UID)
	if output, err := l.podOutput(pod, "dd", "if=/dev/zero", "of="+fill, "bs=1M", "count="+strconv.FormatInt(mib, 10), "conv=fsync"); err != nil {
		t.Fatalf("write bounded expansion workload: %v: %s", err, output)
	}
	t.Cleanup(func() {
		if output, err := l.podOutput(pod, "rm", "-f", fill); err != nil {
			var current corev1.Pod
			// Normal app teardown removes the checked Pod and its volume is retained.
			if getErr := l.target.Get(l.h.ctx, client.ObjectKeyFromObject(&pod), &current); getErr == nil && current.UID == pod.UID {
				t.Errorf("clear owned workload file: %v: %s", err, output)
			}
		}
	})
	_, loaded, free := l.volumeGeometry(t, pod)
	if loaded*2 < loaded+free {
		t.Fatal("real filesystem utilization did not cross the operator threshold")
	}
	l.patchApp(t, []byte("{\"metadata\":{\"annotations\":{\"platform.example.io/storage-check\":\"measure-used-blocks\"}}}"))
	deadline := time.Now().Add(6 * time.Minute)
	for {
		var live corev1.Pod
		if err := l.target.Get(l.h.ctx, client.ObjectKeyFromObject(&pod), &live); err != nil || live.UID != pod.UID {
			t.Fatalf("online expansion lost the original mounted Pod: %v", err)
		}
		total, _, _ := l.volumeGeometry(t, live)
		var claims corev1.PersistentVolumeClaimList
		if err := l.target.List(l.h.ctx, &claims, client.InNamespace(l.key.Namespace)); err != nil {
			t.Fatal(err)
		}
		expansionComplete := len(claims.Items) == 6
		for _, claim := range claims.Items {
			size := claim.Status.Capacity[corev1.ResourceStorage]
			expansionComplete = expansionComplete && size.Value() >= 2<<30
		}
		if expansionComplete && total > prior+512*1024 {
			l.readData(t, live)
			if output, err := l.podOutput(live, "rm", "-f", fill); err != nil {
				t.Fatalf("remove the expansion workload file: %v: %s", err, output)
			}
			recordGateEvidence(t, l.h.namespace, "halter-real-filesystem-growth", map[string]any{
				"podUID": pod.UID, "mount": "/data", "previousKiB": prior, "expandedKiB": total,
				"testMiB": mib, "thresholdPercent": loaded * 100 / (loaded + free), "boundClaims": len(claims.Items), "keysRead": 12,
			})
			t.Logf("Halter grew the mounted filesystem %d -> %d KiB in the same Pod; all 12 keys verified", prior, total)
			return
		}
		if time.Now().After(deadline) || l.h.ctx.Err() != nil {
			t.Fatalf("true mounted expansion did not complete: previous=%d KiB actual=%d KiB claims=%d", prior, total, len(claims.Items))
		}
		time.Sleep(3 * time.Second)
	}
}

func (l halterLab) failWorker(t *testing.T, pods []corev1.Pod) []corev1.Pod {
	t.Helper()
	requireGuardedTestBoundary(t)
	primaries := make(map[string]int)
	primaryPods := make(map[string]bool)
	for _, pod := range pods {
		if strings.Contains(l.command(t, pod, "INFO", "replication"), "role:master") {
			primaries[pod.Spec.NodeName]++
			primaryPods[pod.Name] = true
		}
	}
	if len(primaryPods) != 3 {
		t.Fatal("worker outage requires three live voting primaries")
	}
	var primary, replica corev1.Pod
	var fallbackPrimary, fallbackReplica corev1.Pod
	for _, member := range pods {
		if !primaryPods[member.Name] {
			continue
		}
		owner := metav1.GetControllerOf(&member)
		if owner == nil || !strings.Contains(member.Spec.NodeName, "-worker") {
			continue
		}
		for _, peer := range pods {
			peerOwner := metav1.GetControllerOf(&peer)
			if peer.Spec.NodeName == member.Spec.NodeName || peerOwner == nil || peerOwner.UID != owner.UID || primaryPods[peer.Name] {
				continue
			}
			if primaries[member.Spec.NodeName] == 1 {
				primary, replica = member, peer
			} else if len(primaries) == 1 && strings.Contains(peer.Spec.NodeName, "-worker") {
				fallbackPrimary, fallbackReplica = member, peer
			}
			break
		}
		if primary.UID != "" {
			break
		}
	}
	// Pod anti-affinity separates each replica from its own primary. Move one
	// primary gracefully if all three voting members landed on the same worker.
	if primary.UID == "" && fallbackReplica.UID != "" {
		if result := l.command(t, fallbackReplica, "CLUSTER", "FAILOVER"); result != "OK" {
			t.Fatal("could not distribute voting members before the worker outage: ", result)
		}
		l.h.await(t, "controlled placement preserves a surviving primary quorum", func() (bool, error) {
			newRole, newErr := l.podOutput(fallbackReplica, "valkey-cli", "--raw", "INFO", "replication")
			oldRole, oldErr := l.podOutput(fallbackPrimary, "valkey-cli", "--raw", "INFO", "replication")
			return newErr == nil && oldErr == nil && strings.Contains(newRole, "role:master") && strings.Contains(oldRole, "role:slave"), nil
		})
		primary, replica = fallbackReplica, fallbackPrimary
		l.readData(t, primary)
	}
	node := primary.Spec.NodeName
	wantID := l.h.cfg.HalterDockerNodes[node]
	if primary.UID == "" || wantID == "" {
		t.Fatal("the primary requires a bootstrap-owned worker and a replica on a separate worker")
	}
	check := func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "docker", "--context", "desktop-linux", "inspect", "--format",
			`{{.Id}}|{{index .Config.Labels "io.x-k8s.kind.cluster"}}|{{.State.Paused}}`, node).CombinedOutput()
		if err != nil {
			return "", err
		}
		identity := strings.TrimSpace(string(out))
		prefix := wantID + "|" + strings.TrimPrefix(l.h.cfg.SecondContext, "kind-") + "|"
		paused, ok := strings.CutPrefix(identity, prefix)
		if !ok || (paused != "true" && paused != "false") {
			return "", fmt.Errorf("Docker worker identity changed")
		}
		return paused, nil
	}
	run := func(operation string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, "docker", "--context", "desktop-linux", operation, node).Run()
	}
	state, err := check()
	if err != nil || state != "false" {
		t.Fatalf("verify the selected live worker before fault injection: %v", err)
	}
	resume := func() {
		state, err := check()
		if err == nil && state == "true" {
			err = run("unpause")
		}
		if err != nil {
			t.Error("restore the exact test-owned worker: ", err)
		}
	}
	t.Cleanup(resume)
	if err := run("pause"); err != nil {
		t.Fatal("pause the exact owned worker: ", err)
	}
	h := l.h
	h.await(t, "worker loss and primary promotion in a different worker", func() (bool, error) {
		var lost corev1.Node
		if err := l.target.Get(h.ctx, client.ObjectKey{Name: node}, &lost); err != nil {
			return false, err
		}
		down := false
		for _, condition := range lost.Status.Conditions {
			down = down || condition.Type == corev1.NodeReady && condition.Status != corev1.ConditionTrue
		}
		if !down {
			return false, nil
		}
		info, err := l.podOutput(replica, "valkey-cli", "--raw", "INFO", "replication")
		if err != nil || !strings.Contains(info, "role:master") {
			return false, nil
		}
		cluster, err := l.podOutput(replica, "valkey-cli", "--raw", "CLUSTER", "INFO")
		return err == nil && strings.Contains(cluster, "cluster_state:ok") && strings.Contains(cluster, "cluster_slots_ok:16384"), nil
	})
	l.readData(t, replica)
	resume()
	pods = l.ready(t, "worker-recovered", 3, 1)
	l.readData(t, pods[0])
	if !meta.IsStatusConditionTrue(l.environment.Status.Conditions, "Ready") {
		t.Fatal("platform readiness did not recover after the worker returned")
	}
	recordGateEvidence(t, h.namespace, "halter-worker-recovered", map[string]any{
		"worker": node, "dockerID": wantID, "originalPrimaryUID": primary.UID, "promotedReplicaUID": replica.UID,
		"promotedWorker": replica.Spec.NodeName, "keysReadDuringFailure": 12, "keysReadAfterRecovery": 12,
	})
	return pods
}
