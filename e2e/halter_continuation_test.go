package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	"github.com/miku-wwl/kube-platform-control-plane/internal/artifacts"
	runtimer "github.com/miku-wwl/kube-platform-control-plane/internal/runtime"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type halterCheckpoint struct {
	Namespace, NamespaceUID, ManagementUID, TargetUID      string
	EnvironmentUID, ClassUID, BaselineUID, ResourceUID     string
	StackUID, AppUID, ControllerUID, RoleUID, BindingUID   string
	PlanUID, ApplyUID, JobUID, ApprovalUID, TerminalDigest string
	StateLineage, StateSHA256                              string
	StateSerial                                            int
	ExpandedPodUID                                         string
	ExpandedKiB                                            int64
	Isolated                                               *halterIsolatedCheckpoint
	Upgrade                                                *halterUpgradeCheckpoint
}

type halterUpgradeCheckpoint struct {
	ControllerImage, RunnerImage string
	PendingEnvironmentGeneration int64
	RetainedVolumes              map[string]string
	ResumedControllerUpgrade     bool
	ManagementNodeID             string
	ResumedAppGeneration         int64
	ResumedNoChangeUID           string
	ResumedAfterShardContraction bool
	ResumedAfterFailedRollout    bool
	ResumedEnvironmentGeneration int64
	EarlierReceipts              map[string]string
}

type halterIsolatedCheckpoint struct {
	EnvironmentUID, ClassUID, StackUID, ResourceUID, AppUID string
	PlanUID, ApplyUID, JobUID, ApprovalUID, TerminalDigest  string
	FixtureName, StateLineage, StateSHA256                  string
	StateSerial                                             int
}

// Continue only the exact app whose initial Terraform Apply completed before
// the upstream metrics sidecar was available. No initial Apply is replayed.
func TestHalterContinuation(t *testing.T) {
	file := os.Getenv("KPCP_HALTER_CONTINUATION")
	if file == "" {
		t.Skip("set an explicit Guard-admitted Halter checkpoint")
	}
	requireGuardedTestBoundary(t)
	if os.Getenv("KPCP_INFRA_RUN_ID") == "" || !filepath.IsAbs(file) {
		t.Fatal("the continuation needs a guarded, absolute checkpoint path")
	}
	var checkpoint halterCheckpoint
	var cfg configuration
	for _, input := range []struct {
		file string
		out  any
	}{{file, &checkpoint}, {os.Getenv("KPCP_E2E_CONFIG"), &cfg}} {
		data, err := os.ReadFile(input.file)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, input.out); err != nil {
			t.Fatal(err)
		}
	}
	if !regexp.MustCompile("^kpcp-[0-9]{15,20}$").MatchString(checkpoint.Namespace) ||
		cfg.HostEndpoint != "http://127.0.0.1:4566" || cfg.PodEndpoint != "http://host.docker.internal:14566" ||
		!filepath.IsAbs(cfg.TransportScopeFile) || cfg.HalterStorageClass == "" || len(cfg.HalterDockerNodes) != 4 {
		t.Fatal("the checkpoint does not describe a dedicated, scoped stateful fixture")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Minute)
	defer cancel()
	scheme := runtime.NewScheme()
	for _, register := range []func(*runtime.Scheme) error{
		platform.AddToScheme, corev1.AddToScheme, appsv1.AddToScheme, batchv1.AddToScheme,
		coordinationv1.AddToScheme, rbacv1.AddToScheme,
	} {
		if err := register(scheme); err != nil {
			t.Fatal(err)
		}
	}
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = cfg.Kubeconfig
	selectAPI := func(name, uid string) (client.Client, *rest.Config) {
		connection, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{CurrentContext: name}).ClientConfig()
		if err != nil {
			t.Fatal(err)
		}
		connection.Timeout = 15 * time.Second
		kube, err := client.New(connection, client.Options{Scheme: scheme})
		if err != nil {
			t.Fatal(err)
		}
		verifyHalterObject(t, ctx, kube, client.ObjectKey{Name: "kube-system"}, &corev1.Namespace{}, uid)
		return kube, connection
	}
	kube, management := selectAPI(cfg.Context, checkpoint.ManagementUID)
	target, targetREST := selectAPI(cfg.SecondContext, checkpoint.TargetUID)
	ns := &corev1.Namespace{}
	verifyHalterObject(t, ctx, kube, client.ObjectKey{Name: checkpoint.Namespace}, ns, checkpoint.NamespaceUID)
	if ns.Labels["platform.example.io/e2e"] != ns.Name || checkpoint.ManagementUID == checkpoint.TargetUID {
		t.Fatal("this is not the original dedicated experiment")
	}
	assertIndependentTargetCredentials(t, ctx, ns.Name, management, targetREST)

	key := func(name string) client.ObjectKey { return client.ObjectKey{Namespace: ns.Name, Name: name} }
	env, baseline, class := &platform.PlatformEnvironment{}, &platform.EnvironmentClass{}, &platform.EnvironmentClass{}
	stack, set := &platform.InfraStack{}, &platform.ResourceSet{}
	verifyHalterObject(t, ctx, kube, key("cache"), env, checkpoint.EnvironmentUID)
	verifyHalterObject(t, ctx, kube, client.ObjectKey{Name: ns.Name}, baseline, checkpoint.BaselineUID)
	verifyHalterObject(t, ctx, kube, client.ObjectKey{Name: ns.Name + "-halter"}, class, checkpoint.ClassUID)
	verifyHalterObject(t, ctx, kube, key("cache-infra"), stack, checkpoint.StackUID)
	verifyHalterObject(t, ctx, kube, key("cache-resources"), set, checkpoint.ResourceUID)
	expectedShards, expectedGeneration := int32(3), int64(1)
	expectedAppGeneration, expectedConvergedUID := int64(1), checkpoint.ApplyUID
	planOutcome := "ChangesPresent"
	if checkpoint.Upgrade != nil {
		upgrade := checkpoint.Upgrade
		if !regexp.MustCompile("^docker\\.io/library/kpcp-controller@sha256:[a-f0-9]{64}$").MatchString(upgrade.ControllerImage) ||
			!regexp.MustCompile("^docker\\.io/library/kpcp-runner@sha256:[a-f0-9]{64}$").MatchString(upgrade.RunnerImage) ||
			upgrade.ControllerImage == cfg.ControllerImage || upgrade.RunnerImage == cfg.RunnerImage ||
			upgrade.PendingEnvironmentGeneration != 2 ||
			(checkpoint.Isolated != nil && (!upgrade.ResumedControllerUpgrade || checkpoint.Isolated.FixtureName != "cache-isolated-final")) ||
			len(upgrade.RetainedVolumes) != 6 || checkpoint.ExpandedKiB <= 0 {
			t.Fatal("the approved candidate upgrade does not match the closed legacy checkpoint")
		}
		expectedShards, expectedGeneration = 4, upgrade.PendingEnvironmentGeneration
		if upgrade.ResumedControllerUpgrade {
			expectedShards, expectedGeneration = 3, upgrade.PendingEnvironmentGeneration+1
			expectedAppGeneration, expectedConvergedUID = upgrade.ResumedAppGeneration, upgrade.ResumedNoChangeUID
			if expectedAppGeneration <= 0 || expectedConvergedUID == "" {
				t.Fatal("the resumed runtime generation and NoChange Plan must be recorded")
			}
			planOutcome = "Superseded"
		}
		if upgrade.ResumedAfterShardContraction {
			advances, receipts := int64(2), 4
			if upgrade.ResumedAfterFailedRollout {
				advances, receipts = 4, 9
			}
			if !upgrade.ResumedControllerUpgrade || upgrade.ResumedEnvironmentGeneration != expectedGeneration+advances ||
				checkpoint.Isolated == nil || len(upgrade.EarlierReceipts) != receipts {
				t.Fatal("the contracted topology requires the retained isolation and scale receipts")
			}
			expectedGeneration = upgrade.ResumedEnvironmentGeneration
		}
	}
	if env.Spec.ClassRef == nil || env.Spec.ClassRef.Name != class.Name || !env.Spec.Valkey.Enabled ||
		env.Spec.Valkey.Shards != expectedShards || env.Spec.Valkey.Replicas != 1 || env.Generation != expectedGeneration ||
		class.Spec.Source.Revision != cfg.SourceRevision || class.Spec.Target.IncarnationID != checkpoint.TargetUID ||
		class.Spec.RuntimeProfile.ValkeyImage != cfg.HalterValkeyImage ||
		!hasOwnerUID(stack.OwnerReferences, env.UID) || !hasOwnerUID(set.OwnerReferences, env.UID) ||
		stack.Spec.MutationFence || stack.Spec.DesiredState == platform.DesiredStateDestroy ||
		stack.Spec.Workspace != "cache" || stack.Status.LastConverged == nil ||
		stack.Status.LastConverged.TerraformRunUID != expectedConvergedUID {
		t.Fatal("the retained application or reconstructed Terraform closure changed")
	}
	app := &unstructured.Unstructured{}
	app.SetGroupVersionKind(schema.FromAPIVersionAndKind(runtimer.HalterValkeyAPIVersion, "ValkeyCluster"))
	verifyHalterObject(t, ctx, target, client.ObjectKey{Namespace: "valkey-cache-" + string(env.UID), Name: "valkey"}, app, checkpoint.AppUID)
	shards, supplied, err := unstructured.NestedInt64(app.Object, "spec", "shards")
	if err != nil || !supplied || shards != 3 || app.GetGeneration() != expectedAppGeneration {
		t.Fatal("the initial three-shard Valkey topology changed before its continuation")
	}

	var runs platform.TerraformRunList
	expectedRuns := 2
	if expectedConvergedUID != checkpoint.ApplyUID {
		expectedRuns++
	}
	if checkpoint.Isolated != nil {
		if checkpoint.ExpandedPodUID == "" || checkpoint.ExpandedKiB <= 0 {
			t.Fatal("an isolated application continuation requires the original expanded volume")
		}
		if checkpoint.Upgrade == nil || !checkpoint.Upgrade.ResumedAfterShardContraction {
			expectedRuns += 2
		}
	}
	if err := kube.List(ctx, &runs); err != nil || len(runs.Items) != expectedRuns {
		t.Fatalf("the fixture must contain only its recorded Plan and Apply operations: %v", err)
	}
	var plan, apply, noChange platform.TerraformRun
	for _, run := range runs.Items {
		switch string(run.UID) {
		case checkpoint.PlanUID:
			plan = run
		case checkpoint.ApplyUID:
			apply = run
		case expectedConvergedUID:
			noChange = run
		}
	}
	approval := &platform.ChangeApproval{}
	verifyHalterObject(t, ctx, kube, key("cache-infra-reconcile-approval"), approval, checkpoint.ApprovalUID)
	if plan.UID == "" || plan.Namespace != ns.Name || plan.Spec.Operation != "Plan" || plan.Spec.PlanMode != "Reconcile" ||
		plan.Status.ExecutionOutcome != planOutcome || apply.UID == "" || apply.Namespace != ns.Name ||
		apply.Spec.StackRef.Name != stack.Name || apply.Spec.PlanRunUID != checkpoint.PlanUID ||
		apply.Spec.ApprovalUID != checkpoint.ApprovalUID || apply.Spec.PlanDigest != plan.Status.PlanDigest ||
		approval.Spec.PlanRunUID != checkpoint.PlanUID || approval.Spec.PlanDigest != apply.Spec.PlanDigest ||
		apply.Spec.Executor.Image != cfg.RunnerImage || plan.Spec.Source.Revision != cfg.SourceRevision ||
		apply.Spec.Source.Type != "RetainedBundle" || apply.Spec.Source.Ref != "runs/"+checkpoint.PlanUID+"/source-bundle.tar.zst" ||
		apply.Spec.ExecutionContextDigest != plan.Spec.ExecutionContextDigest ||
		apply.Status.ExecutionOutcome != "Succeeded" || apply.Status.JobRef == nil ||
		apply.Status.TerminalResultDigest != checkpoint.TerminalDigest {
		t.Fatal("the original exact approval or successful Terraform Apply changed")
	}
	job := &batchv1.Job{}
	verifyHalterObject(t, ctx, kube, key(apply.Status.JobRef.Name), job, checkpoint.JobUID)
	if job.Status.Succeeded != 1 || job.Status.Active != 0 {
		t.Fatal("the original Terraform Job is not settled")
	}

	storage := s3.NewFromConfig(aws.Config{Region: "us-east-1", Credentials: credentials.NewStaticCredentialsProvider("000000000000", "test", "")},
		func(o *s3.Options) { o.BaseEndpoint = aws.String(cfg.HostEndpoint); o.UsePathStyle = true })
	store, err := artifacts.NewS3StoreWithKMS(cfg.HostEndpoint, "us-east-1", ns.Name, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetVerified(ctx, artifacts.Ref{Key: apply.Spec.Source.Ref, Digest: apply.Spec.Source.Digest}); err != nil {
		t.Fatal("the saved-plan source bundle did not verify: ", err)
	}
	h := &finalSafetyHarness{ctx: ctx, kube: kube, storage: storage, store: store, cfg: cfg, namespace: ns.Name, clean: true, remaining: map[string]bool{}}
	h.verifySuccessfulApply(t, apply, *job)
	if expectedConvergedUID != checkpoint.ApplyUID {
		if noChange.UID == "" || noChange.Namespace != ns.Name || noChange.Spec.Operation != "Plan" ||
			noChange.Spec.PlanMode != "Reconcile" || noChange.Status.ExecutionOutcome != "NoChange" ||
			noChange.Status.HasChanges || noChange.Spec.StackRef.Name != stack.Name ||
			noChange.Spec.Workspace != plan.Spec.Workspace || noChange.Spec.Source.Revision != plan.Spec.Source.Revision ||
			noChange.Spec.Executor.Image != cfg.RunnerImage || noChange.Spec.InfraStackGeneration != stack.Generation ||
			noChange.Spec.ExecutionContextDigest != plan.Spec.ExecutionContextDigest {
			t.Fatal("the refreshed Plan did not prove NoChange under the original execution context")
		}
		verifyHalterPlanTerminal(t, ctx, kube, store, plan, "ChangesPresent", 2, cfg.RunnerImage)
		verifyHalterPlanTerminal(t, ctx, kube, store, noChange, "NoChange", 0, cfg.RunnerImage)
		for _, ref := range []artifacts.Ref{
			{Key: plan.Status.PlanRef, Digest: plan.Status.PlanDigest},
			{Key: plan.Status.PlanReportRef, Digest: plan.Status.PlanReportDigest},
			{Key: plan.Status.ResolvedBackendConfigRef, Digest: plan.Status.ResolvedBackendConfigDigest},
		} {
			if _, err := store.GetVerified(ctx, ref); err != nil {
				t.Fatal("the earlier approved Plan artifact failed verification: ", err)
			}
		}
		recordGateEvidence(t, ns.Name, "halter-resumed-no-change", map[string]any{
			"plan": plan, "freshPlan": noChange, "originalApplyUID": apply.UID, "applicationUID": app.GetUID(),
		})
	}
	state, err := storage.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(ns.Name + "-state"), Key: aws.String("env:/cache/" + ns.Name + "/state.tfstate")})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(io.LimitReader(state.Body, 1<<20))
	_ = state.Body.Close()
	var stamp struct {
		Lineage string
		Serial  int
	}
	if err != nil || json.Unmarshal(raw, &stamp) != nil ||
		fmt.Sprintf("%x", sha256.Sum256(raw)) != checkpoint.StateSHA256 ||
		checkpoint.StateLineage == "" || stamp.Lineage != checkpoint.StateLineage || stamp.Serial != checkpoint.StateSerial {
		t.Fatal("the original Terraform workspace state changed")
	}
	if _, err := storage.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(ns.Name + "-halter-cloud")}); err != nil {
		t.Fatal("the original Terraform-owned business bucket is absent: ", err)
	}

	deployment, role, binding := &appsv1.Deployment{}, &rbacv1.ClusterRole{}, &rbacv1.ClusterRoleBinding{}
	name := ns.Name + "-controller"
	verifyHalterObject(t, ctx, kube, key(name), deployment, checkpoint.ControllerUID)
	verifyHalterObject(t, ctx, kube, client.ObjectKey{Name: name}, role, checkpoint.RoleUID)
	verifyHalterObject(t, ctx, kube, client.ObjectKey{Name: name}, binding, checkpoint.BindingUID)
	expectedController := cfg.ControllerImage
	if checkpoint.Upgrade != nil && checkpoint.Upgrade.ResumedControllerUpgrade {
		expectedController = checkpoint.Upgrade.ControllerImage
	}
	if deployment.Spec.Replicas == nil || *deployment.Spec.Replicas != 0 ||
		len(deployment.Spec.Template.Spec.Containers) != 1 || deployment.Spec.Template.Spec.Containers[0].Image != expectedController {
		t.Fatal("the retained Controller must be stopped on the exact checkpoint image")
	}
	logs, err := kubernetes.NewForConfig(management)
	if err != nil {
		t.Fatal(err)
	}
	driver := &controllerDeployment{kube: kube, logs: logs, namespace: ns.Name, name: name, deployment: deployment}
	h.restart = func(phase string) { driver.failover(t, ctx, phase) }

	requireGuardedTestBoundary(t)
	scope, err := os.OpenFile(cfg.TransportScopeFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := scope.WriteString(ns.Name)
	if closeErr := scope.Close(); writeErr != nil || closeErr != nil {
		t.Fatalf("bind the private relay scope: %v %v", writeErr, closeErr)
	}
	stopped := false
	t.Cleanup(func() {
		if stopped {
			return
		}
		cleanup, done := context.WithTimeout(context.Background(), 90*time.Second)
		defer done()
		driver.captureLogs(t, cleanup, "halter-continuation-final")
		driver.scaleForFixture(t, cleanup, 0)
	})
	if upgrade := checkpoint.Upgrade; upgrade != nil {
		if !upgrade.ResumedControllerUpgrade {
			// Close the previous, unapplied four-shard intent at three shards
			// before the candidate verifies the existing data plane.
			previousEnv := env.DeepCopy()
			env.Spec.Valkey.Shards = 3
			if err := kube.Patch(ctx, env, client.MergeFromWithOptions(previousEnv, client.MergeFromWithOptimisticLock{})); err != nil {
				t.Fatal("close the superseded shard intent: ", err)
			}
			previousDeployment := deployment.DeepCopy()
			deployment.Spec.Template.Spec.Containers[0].Image = upgrade.ControllerImage
			if err := kube.Patch(ctx, deployment, client.MergeFromWithOptions(previousDeployment, client.MergeFromWithOptimisticLock{})); err != nil {
				t.Fatal("roll the exact owned Controller forward: ", err)
			}
		}
		recordGateEvidence(t, ns.Name, "halter-candidate-upgrade", map[string]any{
			"deploymentUID": deployment.UID, "previousControllerImage": cfg.ControllerImage, "candidateControllerImage": upgrade.ControllerImage,
			"originalApprovedRunnerImage": cfg.RunnerImage, "independentRunnerImage": upgrade.RunnerImage,
			"previousEnvironmentGeneration": upgrade.PendingEnvironmentGeneration, "nextEnvironmentGeneration": env.Generation,
			"resumedControllerUpgrade": upgrade.ResumedControllerUpgrade,
			"originalValkeyUID":        app.GetUID(), "originalApplyUID": apply.UID,
		})
	}
	driver.scaleForFixture(t, ctx, 2)
	if upgrade := checkpoint.Upgrade; upgrade != nil {
		node := strings.TrimPrefix(cfg.Context, "kind-") + "-control-plane"
		docker, err := halterManagementDocker(ctx, node, upgrade.ManagementNodeID)
		if err != nil {
			t.Fatal(err)
		}
		manifest := strings.SplitN(upgrade.ControllerImage, "@", 2)[1]
		verified := make(map[string]string)
		h.await(t, "two real candidate Controller Pods", func() (bool, error) {
			var pods corev1.PodList
			if err := kube.List(ctx, &pods, client.InNamespace(ns.Name), client.MatchingLabels{"app.kubernetes.io/name": name}); err != nil {
				return false, err
			}
			if len(pods.Items) != 2 {
				return false, nil
			}
			observations := make([]map[string]string, 0, len(pods.Items))
			for _, pod := range pods.Items {
				if !driver.ownsPod(ctx, &pod) || len(pod.Status.ContainerStatuses) != 1 ||
					!pod.Status.ContainerStatuses[0].Ready {
					return false, nil
				}
				if pod.Spec.NodeName != node || len(pod.Spec.Containers) != 1 || pod.Spec.Containers[0].Image != upgrade.ControllerImage {
					return false, fmt.Errorf("candidate Pod %s is not pinned on the reviewed node", pod.Name)
				}
				status := pod.Status.ContainerStatuses[0]
				if _, ok := verified[status.ImageID]; !ok {
					digest, err := verifyHalterRegistryImage(ctx, docker, status.ImageID, manifest)
					if err != nil {
						return false, err
					}
					verified[status.ImageID] = digest
				}
				observations = append(observations, map[string]string{
					"name": pod.Name, "uid": string(pod.UID), "node": pod.Spec.NodeName,
					"requestedImage": pod.Spec.Containers[0].Image, "liveImageID": status.ImageID,
					"liveDescriptorDigest": verified[status.ImageID],
				})
			}
			recordGateEvidence(t, ns.Name, "halter-candidate-controller-pods", map[string]any{
				"pods": observations, "manifestDigest": manifest, "managementNodeID": upgrade.ManagementNodeID,
			})
			return true, nil
		})
	}
	recordGateEvidence(t, ns.Name, "halter-continuation-verified", map[string]any{
		"namespaceUID": ns.UID, "targetUID": checkpoint.TargetUID, "appUID": app.GetUID(),
		"planUID": plan.UID, "approvalUID": approval.UID, "runUID": apply.UID,
		"jobUID": job.UID, "terminalDigest": apply.Status.TerminalResultDigest,
		"stateLineage": stamp.Lineage, "stateSerial": stamp.Serial, "stateSHA256": checkpoint.StateSHA256,
	})
	if checkpoint.Upgrade != nil && checkpoint.Upgrade.ResumedAfterShardContraction {
		verifyPriorHalterScaleReceipts(t, ns.Name, checkpoint.Upgrade.EarlierReceipts, checkpoint.Upgrade.ResumedAfterFailedRollout)
	}
	if !verifyHalterApplication(t, h, baseline, class, env, stack, target, checkpoint.TargetUID, &checkpoint) {
		t.Fatal("the continued Halter application did not close")
	}
	driver.captureLogs(t, ctx, "halter-continuation-complete")
	driver.scaleForFixture(t, ctx, 0)
	stopped = true
	for _, object := range []client.Object{binding, role, ns} {
		uid := object.GetUID()
		if err := kube.Delete(ctx, object, client.Preconditions{UID: &uid}); err != nil {
			t.Fatal(err)
		}
	}
	h.await(t, "normal management namespace deletion", func() (bool, error) {
		err := kube.Get(ctx, client.ObjectKey{Name: ns.Name}, &corev1.Namespace{})
		return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
	})
	if err := os.Remove(cfg.TransportScopeFile); err != nil {
		t.Fatal(err)
	}
	recordGateEvidence(t, ns.Name, "halter-continuation-closed", map[string]any{"namespaceUID": ns.UID, "namespaceAbsent": true})
}

func (l halterLab) verifyRetainedExpansion(t *testing.T, checkpoint *halterCheckpoint, pods []corev1.Pod) {
	t.Helper()
	var mounted corev1.Pod
	for _, pod := range pods {
		if string(pod.UID) == checkpoint.ExpandedPodUID {
			mounted = pod
			break
		}
	}
	if mounted.UID == "" {
		if checkpoint.Upgrade == nil || len(pods) == 0 {
			t.Fatal("the original expanded Pod was replaced")
		}
		mounted = pods[0]
	}
	total, _, _ := l.volumeGeometry(t, mounted)
	var claims corev1.PersistentVolumeClaimList
	if err := l.target.List(l.h.ctx, &claims, client.InNamespace(l.key.Namespace)); err != nil ||
		len(claims.Items) != 6 || total != checkpoint.ExpandedKiB {
		t.Fatalf("the retained mount or PVC set changed: %v", err)
	}
	volumeUIDs := make(map[string]string, len(claims.Items))
	for _, claim := range claims.Items {
		capacity := claim.Status.Capacity[corev1.ResourceStorage]
		if capacity.Value() < 2<<30 || claim.Status.Phase != corev1.ClaimBound {
			t.Fatal("the retained expanded PVC is not bound at its measured capacity")
		}
		if upgrade := checkpoint.Upgrade; upgrade != nil {
			var volume corev1.PersistentVolume
			if upgrade.RetainedVolumes[string(claim.UID)] != claim.Spec.VolumeName ||
				l.target.Get(l.h.ctx, client.ObjectKey{Name: claim.Spec.VolumeName}, &volume) != nil ||
				volume.Spec.ClaimRef == nil || volume.Spec.ClaimRef.UID != claim.UID ||
				volume.Spec.PersistentVolumeReclaimPolicy != corev1.PersistentVolumeReclaimRetain ||
				volume.Spec.StorageClassName != l.h.cfg.HalterStorageClass ||
				volume.Spec.CSI == nil || volume.Spec.CSI.VolumeHandle == "" {
				t.Fatal("the original claim lost its exact retained Rawfile volume: ", claim.Name)
			}
			volumeUIDs[string(claim.UID)] = string(volume.UID)
		}
	}
	recordGateEvidence(t, l.h.namespace, "halter-expansion-retained", map[string]any{
		"originalPodUID": checkpoint.ExpandedPodUID, "podUID": mounted.UID, "mount": "/data", "expandedKiB": total,
		"boundClaims": len(claims.Items), "claimAndVolumeUIDs": volumeUIDs, "keysRead": 12,
	})
}

func (l halterLab) verifyIsolatedCheckpoint(t *testing.T, checkpoint *halterIsolatedCheckpoint, upgrade *halterUpgradeCheckpoint) (*platform.PlatformEnvironment, *platform.InfraStack) {
	t.Helper()
	h := l.h
	key := func(name string) client.ObjectKey { return client.ObjectKey{Namespace: h.namespace, Name: name} }
	shadow, class := &platform.PlatformEnvironment{}, &platform.EnvironmentClass{}
	stack, set := &platform.InfraStack{}, &platform.ResourceSet{}
	name, image := checkpoint.FixtureName, h.cfg.RunnerImage
	if upgrade != nil {
		image = upgrade.RunnerImage
	}
	if name == "" {
		name = "cache-isolated"
	}
	verifyHalterObject(t, h.ctx, h.kube, key(name), shadow, checkpoint.EnvironmentUID)
	verifyHalterObject(t, h.ctx, h.kube, client.ObjectKey{Name: h.namespace + "-halter-" + strings.TrimPrefix(name, "cache-")}, class, checkpoint.ClassUID)
	verifyHalterObject(t, h.ctx, h.kube, key(name+"-infra"), stack, checkpoint.StackUID)
	verifyHalterObject(t, h.ctx, h.kube, key(name+"-resources"), set, checkpoint.ResourceUID)
	if shadow.Spec.ClassRef == nil || shadow.Spec.ClassRef.Name != class.Name || shadow.Spec.Valkey.Shards != 3 ||
		shadow.Spec.Valkey.Replicas != 0 || class.Spec.Source.Revision != h.cfg.SourceRevision ||
		!hasOwnerUID(stack.OwnerReferences, shadow.UID) || !hasOwnerUID(set.OwnerReferences, shadow.UID) ||
		stack.Spec.Workspace != name || stack.Spec.MutationFence ||
		stack.Status.LastConverged == nil || stack.Status.LastConverged.TerraformRunUID != checkpoint.ApplyUID {
		t.Fatal("the isolated application's Terraform or ownership snapshot changed")
	}
	_, app := l.ownedHalterApplication(t, shadow)
	if string(app.GetUID()) != checkpoint.AppUID {
		t.Fatal("the isolated application UID changed before continuation")
	}
	var plan, apply platform.TerraformRun
	runs := h.runs(t, stack.Name)
	for _, run := range runs {
		switch string(run.UID) {
		case checkpoint.PlanUID:
			plan = run
		case checkpoint.ApplyUID:
			apply = run
		}
	}
	approval, job := &platform.ChangeApproval{}, &batchv1.Job{}
	verifyHalterObject(t, h.ctx, h.kube, key(stack.Name+"-reconcile-approval"), approval, checkpoint.ApprovalUID)
	if len(runs) != 2 || plan.UID == "" || plan.Spec.Operation != "Plan" || plan.Spec.PlanMode != "Reconcile" ||
		plan.Spec.Source.Revision != h.cfg.SourceRevision || plan.Status.ExecutionOutcome != "ChangesPresent" ||
		apply.UID == "" || apply.Spec.PlanRunUID != checkpoint.PlanUID || apply.Spec.ApprovalUID != checkpoint.ApprovalUID ||
		approval.Spec.PlanRunUID != checkpoint.PlanUID || approval.Spec.PlanDigest != plan.Status.PlanDigest ||
		apply.Spec.PlanDigest != plan.Status.PlanDigest || apply.Spec.ExecutionContextDigest != plan.Spec.ExecutionContextDigest ||
		apply.Status.JobRef == nil || apply.Status.ExecutionOutcome != "Succeeded" ||
		apply.Status.TerminalResultDigest != checkpoint.TerminalDigest || apply.Spec.Executor.Image != image || plan.Spec.Executor.Image != image {
		t.Fatal("the isolated app did not retain its exact approved infrastructure Apply")
	}
	verifyHalterObject(t, h.ctx, h.kube, key(apply.Status.JobRef.Name), job, checkpoint.JobUID)
	if job.Status.Succeeded != 1 || job.Status.Active != 0 {
		t.Fatal("the isolated fixture's exact Terraform Job did not settle")
	}
	h.verifySuccessfulApply(t, apply, *job)
	if upgrade != nil {
		if checkpoint.StateLineage == "" || checkpoint.StateSHA256 == "" || checkpoint.StateSerial <= 0 {
			t.Fatal("the new isolated workspace is missing its state identity")
		}
		object, err := h.storage.GetObject(h.ctx, &s3.GetObjectInput{Bucket: aws.String(h.namespace + "-state"),
			Key: aws.String("env:/" + name + "/" + h.namespace + "/state.tfstate")})
		if err != nil {
			t.Fatal(err)
		}
		blob, err := io.ReadAll(io.LimitReader(object.Body, 1<<20))
		_ = object.Body.Close()
		var stamp struct {
			Lineage string
			Serial  int
		}
		if err != nil || json.Unmarshal(blob, &stamp) != nil || fmt.Sprintf("%x", sha256.Sum256(blob)) != checkpoint.StateSHA256 ||
			stamp.Lineage != checkpoint.StateLineage || stamp.Serial != checkpoint.StateSerial {
			t.Fatal("the isolated application's Terraform state changed")
		}
		l.verifyIsolatedRunner(t, job, upgrade)
	}
	recordGateEvidence(t, h.namespace, "halter-isolated-checkpoint", map[string]any{
		"appUID": app.GetUID(), "environmentUID": shadow.UID, "planUID": plan.UID,
		"approvalUID": approval.UID, "runUID": apply.UID, "jobUID": job.UID,
	})
	return shadow, stack
}

func TestHalterRetiredMarker(t *testing.T) {
	if os.Getenv("KPCP_HALTER_RETIRED_MARKER") != "1" {
		t.Skip("requires the Guard-admitted retired Halter fixture")
	}
	requireGuardedTestBoundary(t)
	var cfg configuration
	var checkpoint halterCheckpoint
	for _, input := range []struct {
		path string
		out  any
	}{{os.Getenv("KPCP_E2E_CONFIG"), &cfg}, {os.Getenv("KPCP_HALTER_CONTINUATION"), &checkpoint}} {
		raw, err := os.ReadFile(input.path)
		if err != nil || json.Unmarshal(raw, input.out) != nil {
			t.Fatal("the retired fixture identity is unavailable")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = cfg.Kubeconfig
	profile, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules,
		&clientcmd.ConfigOverrides{CurrentContext: cfg.SecondContext}).ClientConfig()
	if err != nil {
		t.Fatal(err)
	}
	kube, err := client.New(profile, client.Options{})
	if err != nil {
		t.Fatal(err)
	}
	verifyHalterObject(t, ctx, kube, client.ObjectKey{Name: "kube-system"}, &corev1.Namespace{}, checkpoint.TargetUID)
	app := &unstructured.Unstructured{}
	app.SetGroupVersionKind(schema.FromAPIVersionAndKind(runtimer.HalterValkeyAPIVersion, "ValkeyCluster"))
	app.SetNamespace("valkey-cache-" + checkpoint.EnvironmentUID)
	app.SetName("valkey")
	if err := kube.Get(ctx, client.ObjectKeyFromObject(app), app); !apierrors.IsNotFound(err) {
		t.Fatalf("expected the original application to be normally finalized: %v", err)
	}
	t.Cleanup(func() {
		if err := clearHalterDeletionHold(kube, app, types.UID(checkpoint.AppUID)); err != nil {
			t.Error(err)
		}
	})
}

func verifyPriorHalterScaleReceipts(t *testing.T, namespace string, prior map[string]string, resumedAfterRollout bool) {
	t.Helper()
	directory := os.Getenv("KPCP_E2E_EVIDENCE_DIR")
	if !filepath.IsAbs(directory) {
		t.Fatal("prior scale receipts need the exact guarded evidence directory")
	}
	names := []string{"halter-four-shards", "halter-environment-isolation",
		"halter-disposed-test-storage-cache-isolated-final", "halter-isolated-candidate-runner"}
	if resumedAfterRollout {
		names = append(names, "halter-two-replicas", "halter-one-replica", "halter-primary-pod-recovery",
			"halter-primary-recovered", "halter-worker-recovered")
	}
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(directory, namespace+"-"+name+".json"))
		var record struct {
			RunID     string
			SourceSHA string
			Test      string
		}
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != prior[name] ||
			json.Unmarshal(raw, &record) != nil || record.RunID != namespace ||
			record.SourceSHA != os.Getenv("KPCP_SOURCE_SHA") || record.Test != t.Name() {
			t.Fatal("the previous candidate receipt differs: ", name)
		}
	}
}

func (l halterLab) verifyIsolatedRunner(t *testing.T, job *batchv1.Job, upgrade *halterUpgradeCheckpoint) {
	t.Helper()
	h := l.h
	node := strings.TrimPrefix(h.cfg.Context, "kind-") + "-control-plane"
	docker, err := halterManagementDocker(h.ctx, node, upgrade.ManagementNodeID)
	if err != nil {
		t.Fatal(err)
	}
	var pods corev1.PodList
	if err := h.kube.List(h.ctx, &pods, client.InNamespace(h.namespace), client.MatchingLabels{"job-name": job.Name}); err != nil {
		t.Fatal(err)
	}
	if len(pods.Items) != 1 {
		t.Fatal("the candidate Runner Job must retain its one actual Pod")
	}
	pod := pods.Items[0]
	if pod.Spec.NodeName != node || !hasOwnerUID(pod.OwnerReferences, job.UID) ||
		len(pod.Spec.Containers) != 1 || pod.Spec.Containers[0].Image != upgrade.RunnerImage ||
		len(pod.Status.ContainerStatuses) != 1 || pod.Status.ContainerStatuses[0].State.Terminated == nil ||
		pod.Status.ContainerStatuses[0].State.Terminated.ExitCode != 0 {
		t.Fatal("the executed candidate Runner Pod does not match the admitted Job")
	}
	manifest := strings.SplitN(upgrade.RunnerImage, "@", 2)[1]
	status := pod.Status.ContainerStatuses[0]
	observed, err := verifyHalterRegistryImage(h.ctx, docker, status.ImageID, manifest)
	if err != nil {
		t.Fatal(err)
	}
	recordGateEvidence(t, h.namespace, "halter-isolated-candidate-runner", map[string]any{
		"podUID": pod.UID, "jobUID": job.UID, "requestedImage": upgrade.RunnerImage,
		"manifestDigest": manifest, "liveImageID": status.ImageID, "liveDescriptorDigest": observed,
	})
}

func verifyHalterPlanTerminal(t *testing.T, ctx context.Context, kube client.Client, store *artifacts.Store, plan platform.TerraformRun, outcome string, exit int, image string) {
	t.Helper()
	if plan.Status.JobRef == nil || plan.Status.JobUID == "" ||
		plan.Status.TerminalResultRef != "runs/"+string(plan.UID)+"/terminal-result.json" {
		t.Fatal("the Plan is missing its original Job or terminal identity")
	}
	job := &batchv1.Job{}
	verifyHalterObject(t, ctx, kube, client.ObjectKey{Namespace: plan.Namespace, Name: plan.Status.JobRef.Name}, job, plan.Status.JobUID)
	if job.Status.Active != 0 || job.Status.Succeeded != 1 || !hasOwnerUID(job.OwnerReferences, plan.UID) ||
		len(job.Spec.Template.Spec.Containers) != 1 || job.Spec.Template.Spec.Containers[0].Image != image {
		t.Fatal("the Plan's original Runner Job differs")
	}
	blob, err := store.GetVerified(ctx, artifacts.Ref{Key: plan.Status.TerminalResultRef, Digest: plan.Status.TerminalResultDigest})
	var terminal struct {
		RunUID     string `json:"terraformRunUID"`
		JobUID     string `json:"jobUID"`
		Operation  string `json:"operation"`
		Outcome    string `json:"executionOutcome"`
		PlanDigest string `json:"planDigest"`
		ExitCode   *int   `json:"terraformExitCode"`
	}
	if err != nil || json.Unmarshal(blob, &terminal) != nil || terminal.RunUID != string(plan.UID) ||
		terminal.JobUID != string(job.UID) || terminal.Operation != "Plan" || terminal.Outcome != outcome ||
		terminal.PlanDigest != plan.Status.PlanDigest || terminal.ExitCode == nil || *terminal.ExitCode != exit {
		t.Fatal("the immutable Plan terminal does not match the exact retained execution")
	}
}

func halterManagementDocker(ctx context.Context, node, expectedID string) ([]string, error) {
	if !regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,44}-control-plane$").MatchString(node) ||
		!regexp.MustCompile("^[a-f0-9]{64}$").MatchString(expectedID) {
		return nil, fmt.Errorf("an exact Guard-admitted management node identity is required")
	}
	docker := []string{"--context", "desktop-linux"}
	check, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	actual, err := exec.CommandContext(check, "docker", append(docker, "inspect", "--format", "{{.Id}}", node)...).Output()
	if err != nil || strings.TrimSpace(string(actual)) != expectedID {
		return nil, fmt.Errorf("the reviewed Halter Docker node identity changed")
	}
	return append(docker, "exec", node), nil
}

func verifyHalterRegistryImage(ctx context.Context, docker []string, imageID, acceptedManifest string) (string, error) {
	_, observed, ok := strings.Cut(imageID, "@")
	if !ok || !regexp.MustCompile("^sha256:[a-f0-9]{64}$").MatchString(observed) {
		return "", fmt.Errorf("the kubelet did not report a local SHA-256 content descriptor")
	}
	check, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	blob, err := exec.CommandContext(check, "docker", append(docker, "ctr", "-n", "k8s.io", "content", "get", observed)...).Output()
	if err != nil || fmt.Sprintf("sha256:%x", sha256.Sum256(blob)) != observed {
		return "", fmt.Errorf("cannot hash the live image descriptor %s in the admitted node", observed)
	}
	if observed == acceptedManifest {
		return observed, nil
	}
	// Kind may report the single-manifest OCI index created while loading the
	// local image. Verify the index and its exact pinned manifest identity.
	var index struct {
		MediaType string
		Manifests []struct {
			Digest    string
			MediaType string
		}
	}
	if err := json.Unmarshal(blob, &index); err != nil ||
		index.MediaType != "application/vnd.oci.image.index.v1+json" ||
		len(index.Manifests) != 1 || index.Manifests[0].Digest != acceptedManifest ||
		index.Manifests[0].MediaType != "application/vnd.oci.image.manifest.v1+json" {
		return "", fmt.Errorf("live image descriptor %s does not refer exclusively to the accepted manifest %s", observed, acceptedManifest)
	}
	return observed, nil
}

func verifyHalterObject(t *testing.T, ctx context.Context, kube client.Client, key client.ObjectKey, object client.Object, uid string) {
	t.Helper()
	if err := kube.Get(ctx, key, object); err != nil || uid == "" || string(object.GetUID()) != uid || object.GetDeletionTimestamp() != nil {
		t.Fatalf("owned object %s does not match its retained UID %q: %v", key, uid, err)
	}
}
