package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	"github.com/miku-wwl/kube-platform-control-plane/internal/artifacts"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type coreCheckpoint struct {
	Namespace, NamespaceUID, ManagementUID, TargetUID      string
	EnvironmentUID, ClassUID, ResourceUID, StackUID        string
	ControllerUID, RoleUID, BindingUID                     string
	PlanUID, ApplyUID, JobUID, ApprovalUID, TerminalDigest string
	NoChangeUID, PreviousNoChangeUID, WorkspaceLedger      string
	WorkspaceCount                                         int
	CompletedGates                                         []string
}

type coreWorkspaceStamp struct {
	Workspace, Key, Lineage, SHA256 string
	Serial                          int
	OwnedS3                         []string
}

// Resume an admitted Core experiment without replaying its original mutation.
func TestCoreContinuation(t *testing.T) {
	file := os.Getenv("KPCP_CORE_CONTINUATION")
	if file == "" {
		t.Skip("set an explicit Guard-admitted Core checkpoint")
	}
	requireGuardedTestBoundary(t)
	if os.Getenv("KPCP_INFRA_RUN_ID") == "" || !filepath.IsAbs(file) {
		t.Fatal("the continuation needs a guarded, absolute checkpoint path")
	}

	var cp coreCheckpoint
	var cfg configuration
	loadCoreJSON(t, file, &cp)
	loadCoreJSON(t, os.Getenv("KPCP_E2E_CONFIG"), &cfg)
	if !regexp.MustCompile("^kpcp-[0-9]{15,20}$").MatchString(cp.Namespace) ||
		cfg.HostEndpoint != "http://127.0.0.1:4566" || cfg.PodEndpoint != "http://host.docker.internal:14566" ||
		!filepath.IsAbs(cfg.TransportScopeFile) || !filepath.IsAbs(cfg.FinalSafetyFaultFile) ||
		!filepath.IsAbs(cp.WorkspaceLedger) || cp.ManagementUID == cp.TargetUID {
		t.Fatal("the checkpoint does not describe an independent, scoped Core fixture")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Minute)
	defer cancel()
	scheme := runtime.NewScheme()
	for _, register := range []func(*runtime.Scheme) error{
		platform.AddToScheme, appsv1.AddToScheme, batchv1.AddToScheme, coordinationv1.AddToScheme, corev1.AddToScheme, rbacv1.AddToScheme,
	} {
		if err := register(scheme); err != nil {
			t.Fatal(err)
		}
	}
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = cfg.Kubeconfig
	api := func(name, uid string) (client.Client, *rest.Config) {
		config, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{CurrentContext: name}).ClientConfig()
		if err != nil {
			t.Fatal(err)
		}
		config.Timeout = 15 * time.Second
		kube, err := client.New(config, client.Options{Scheme: scheme})
		if err != nil {
			t.Fatal(err)
		}
		verifyHalterObject(t, ctx, kube, client.ObjectKey{Name: "kube-system"}, &corev1.Namespace{}, uid)
		return kube, config
	}
	kube, management := api(cfg.Context, cp.ManagementUID)
	_, peer := api(cfg.SecondContext, cp.TargetUID)
	assertIndependentTargetCredentials(t, ctx, cp.Namespace, management, peer)
	logs, err := kubernetes.NewForConfig(management)
	if err != nil {
		t.Fatal(err)
	}

	ns := &corev1.Namespace{}
	env, class, stack, set := &platform.PlatformEnvironment{}, &platform.EnvironmentClass{}, &platform.InfraStack{}, &platform.ResourceSet{}
	name := cp.Namespace + "-controller"
	deployment, role, binding := &appsv1.Deployment{}, &rbacv1.ClusterRole{}, &rbacv1.ClusterRoleBinding{}
	key := func(name string) client.ObjectKey { return client.ObjectKey{Namespace: cp.Namespace, Name: name} }
	for _, item := range []struct {
		key client.ObjectKey
		obj client.Object
		uid string
	}{
		{client.ObjectKey{Name: cp.Namespace}, ns, cp.NamespaceUID},
		{client.ObjectKey{Name: cp.Namespace}, class, cp.ClassUID},
		{key("environment"), env, cp.EnvironmentUID},
		{key("environment-infra"), stack, cp.StackUID},
		{key("environment-resources"), set, cp.ResourceUID},
		{key(name), deployment, cp.ControllerUID},
		{client.ObjectKey{Name: name}, role, cp.RoleUID},
		{client.ObjectKey{Name: name}, binding, cp.BindingUID},
	} {
		verifyHalterObject(t, ctx, kube, item.key, item.obj, item.uid)
	}
	if ns.Labels["platform.example.io/e2e"] != ns.Name || deployment.Spec.Replicas == nil || *deployment.Spec.Replicas != 0 ||
		len(deployment.Spec.Template.Spec.Containers) != 1 || deployment.Spec.Template.Spec.Containers[0].Image != cfg.ControllerImage ||
		!hasOwnerUID(stack.OwnerReferences, env.UID) || !hasOwnerUID(set.OwnerReferences, env.UID) ||
		env.Generation != 2 || stack.Generation != 2 || stack.Spec.Workspace != "environment" || stack.Spec.MutationFence ||
		stack.Spec.DesiredState != platform.DesiredStatePresent || stack.Status.LastConverged == nil ||
		stack.Status.LastConverged.TerraformRunUID != cp.NoChangeUID || class.Spec.Source.Revision != cfg.SourceRevision {
		t.Fatal("the original stopped deployment, live generation, or converged fixture changed")
	}

	storage := s3.NewFromConfig(aws.Config{Region: "us-east-1", Credentials: credentials.NewStaticCredentialsProvider("000000000000", "test", "")},
		func(o *s3.Options) { o.BaseEndpoint = aws.String(cfg.HostEndpoint); o.UsePathStyle = true })
	store, err := artifacts.NewS3StoreWithKMS(cfg.HostEndpoint, "us-east-1", ns.Name, "")
	if err != nil {
		t.Fatal(err)
	}
	driver := &controllerDeployment{kube: kube, logs: logs, namespace: ns.Name, name: name, deployment: deployment}
	h := &finalSafetyHarness{ctx: ctx, kube: kube, storage: storage, store: store, cfg: cfg, namespace: ns.Name, template: *stack,
		clean: true, remaining: map[string]bool{}, logs: logs,
		stop:    func(test *testing.T) { driver.scaleForFixture(test, ctx, 0) },
		start:   func(test *testing.T) { driver.scaleForFixture(test, ctx, 2) },
		restart: func(phase string) { driver.failover(t, ctx, phase) },
	}
	approval := verifyCoreBaseline(t, h, cp, stack)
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
		driver.captureLogs(t, cleanup, "core-continuation-final")
		driver.scaleForFixture(t, cleanup, 0)
	})
	h.start(t)
	t.Setenv("KPCP_FINAL_CASES", "target,backend,runner,inputs,profile")
	for _, gate := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"A_ContextDrift", func(test *testing.T) {
			h.observeContextPlan = func(t *testing.T) { verifyCoreProviderPods(t, h, cfg) }
			defer func() { h.observeContextPlan = nil }()
			h.contextDrift(test)
		}},
		{"B_TerminalIdentity", h.terminalIdentity},
		{"B_PartialUpload", h.partialUpload},
		{"B_SnapshotDrift", h.snapshotDrift},
		{"E_WrongAccount", h.wrongAccount},
		{"E_GitOutage", h.gitOutage},
		{"E_ForeignJob", h.foreignJob},
		{"F01_PartialDestroyApply", h.partialDestroy},
		{"F02_F03_MissingDestroyTerminal", h.missingDestroy},
		{"E04_AmbiguousApply", h.ambiguousApply},
		{"E05_PartialApply", h.partialApply},
		{"RecoveryClosure", h.recoverEnvironments},
		{"F_ApplySucceededBeforeConvergence", h.deleteBeforeConvergence},
		{"InfrastructureUpdate", h.updateInfrastructure},
		{"F_DestroyFinalizer", func(test *testing.T) {
			verifyIndependentDestroy(test, h, env, *approval, newLifecycleConsole(test, ctx, kube, store), h.restart)
		}},
	} {
		requireGuardedTestBoundary(t)
		if slices.Contains(cp.CompletedGates, gate.name) {
			t.Logf("reused same-candidate settled gate %s", gate.name)
			continue
		}
		if !t.Run(gate.name, gate.run) {
			return
		}
		requireGuardedTestBoundary(t)
		recordGateEvidence(t, ns.Name, gate.name+"-settled", map[string]string{"guardRunID": os.Getenv("KPCP_INFRA_RUN_ID")})
	}
	if !h.clean || len(h.remaining) != 0 {
		t.Fatal("unfinished safety fixtures remain: ", h.remaining)
	}
	console := newLifecycleConsole(t, ctx, kube, store)
	console(t, http.MethodDelete, "/api/classes/"+class.Name, map[string]string{"uid": string(class.UID), "confirmName": class.Name}, http.StatusAccepted)
	h.await(t, "normal baseline Class cleanup", func() (bool, error) {
		err := kube.Get(ctx, client.ObjectKeyFromObject(class), &platform.EnvironmentClass{})
		return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
	})
	driver.captureLogs(t, ctx, "core-continuation-complete")
	h.stop(t)
	stopped = true
	requireGuardedTestBoundary(t)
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
	recordGateEvidence(t, ns.Name, "core-continuation-closed", map[string]any{
		"namespaceUID": ns.UID, "namespaceAbsent": true, "initialApplyReplayed": false, "guardRunID": os.Getenv("KPCP_INFRA_RUN_ID"),
	})
}

func loadCoreJSON(t *testing.T, file string, out any) {
	t.Helper()
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatal(err)
	}
}

func verifyCoreBaseline(t *testing.T, h *finalSafetyHarness, cp coreCheckpoint, stack *platform.InfraStack) *platform.ChangeApproval {
	t.Helper()
	var plan, apply, noChange, previousNoChange platform.TerraformRun
	for _, run := range h.runs(t, stack.Name) {
		switch string(run.UID) {
		case cp.PlanUID:
			plan = run
		case cp.ApplyUID:
			apply = run
		case cp.NoChangeUID:
			noChange = run
		case cp.PreviousNoChangeUID:
			previousNoChange = run
		default:
			t.Fatal("a new run appeared before continuation: ", run.UID)
		}
	}
	if plan.UID == "" || apply.UID == "" || noChange.UID == "" || plan.Spec.Operation != "Plan" || plan.Spec.PlanMode != "Reconcile" ||
		plan.Spec.Source.Revision != h.cfg.SourceRevision || plan.Status.ExecutionOutcome != "ChangesPresent" ||
		apply.Spec.Operation != "Apply" || apply.Spec.PlanRef != plan.Status.PlanRef || apply.Spec.PlanDigest != plan.Status.PlanDigest ||
		apply.Spec.Source.Type != "RetainedBundle" || apply.Spec.Source.Ref != plan.Status.SourceBundleRef ||
		apply.Spec.Source.Digest != plan.Status.SourceBundleDigest ||
		apply.Spec.Executor.Image != h.cfg.RunnerImage || apply.Spec.PlanRunUID != cp.PlanUID || apply.Spec.ApprovalUID != cp.ApprovalUID ||
		apply.Spec.ExecutionContextDigest != plan.Spec.ExecutionContextDigest ||
		apply.Status.ExecutionOutcome != "Succeeded" || apply.Status.TerminalResultDigest != cp.TerminalDigest ||
		apply.Status.JobRef == nil || apply.Spec.ApprovalRef == nil || noChange.Status.ExecutionOutcome != "NoChange" ||
		noChange.Spec.InfraStackGeneration != stack.Generation {
		t.Fatal("the original exact approval, saved Apply, or NoChange run changed")
	}
	key := func(name string) client.ObjectKey { return client.ObjectKey{Namespace: h.namespace, Name: name} }
	approval, job := &platform.ChangeApproval{}, &batchv1.Job{}
	verifyHalterObject(t, h.ctx, h.kube, key(apply.Spec.ApprovalRef.Name), approval, cp.ApprovalUID)
	verifyHalterObject(t, h.ctx, h.kube, key(apply.Status.JobRef.Name), job, cp.JobUID)
	expected := exactApproval(approval.Name, h.namespace, plan)
	if approval.Spec != expected.Spec || job.Status.Succeeded != 1 || job.Status.Active != 0 ||
		len(job.Spec.Template.Spec.Containers) != 1 || job.Spec.Template.Spec.Containers[0].Image != h.cfg.RunnerImage {
		t.Fatal("the original approved context or settled Job changed")
	}
	expectedJobs := []platform.TerraformRun{plan, apply, noChange}
	if cp.PreviousNoChangeUID != "" {
		if previousNoChange.UID == "" || previousNoChange.Status.ExecutionOutcome != "Superseded" ||
			previousNoChange.Spec.ExecutionContextDigest != noChange.Spec.ExecutionContextDigest ||
			previousNoChange.Spec.InfraStackGeneration != stack.Generation ||
			noChange.Spec.Operation != "Plan" || noChange.Spec.PlanMode != "Reconcile" || noChange.Status.HasChanges ||
			noChange.Spec.Executor.Image != h.cfg.RunnerImage || noChange.Spec.Source.Revision != h.cfg.SourceRevision {
			t.Fatal("the renewed NoChange Plan did not retain the same execution context")
		}
		expectedJobs = append(expectedJobs, previousNoChange)
	}
	var jobs batchv1.JobList
	if err := h.kube.List(h.ctx, &jobs, client.InNamespace(h.namespace)); err != nil || len(jobs.Items) != len(expectedJobs) {
		t.Fatalf("the checkpoint's terminal Job inventory changed: %v", err)
	}
	for _, run := range expectedJobs {
		if run.Status.JobRef == nil || run.Status.JobUID == "" {
			t.Fatal("the retained run lacks the expected Job identity: ", run.Name)
		}
		var observed batchv1.Job
		verifyHalterObject(t, h.ctx, h.kube, key(run.Status.JobRef.Name), &observed, run.Status.JobUID)
		if observed.Status.Active > 0 || observed.Status.Succeeded != 1 || !hasOwnerUID(observed.OwnerReferences, run.UID) {
			t.Fatal("the checkpoint contains an unsettled or foreign Job: ", observed.Name)
		}
	}
	refs := []artifacts.Ref{
		{Key: plan.Status.PlanRef, Digest: plan.Status.PlanDigest},
		{Key: plan.Status.PlanReportRef, Digest: plan.Status.PlanReportDigest},
		{Key: plan.Status.SourceBundleRef, Digest: plan.Status.SourceBundleDigest},
		{Key: plan.Status.ResolvedBackendConfigRef, Digest: plan.Status.ResolvedBackendConfigDigest},
		{Key: apply.Status.TerminalResultRef, Digest: apply.Status.TerminalResultDigest},
	}
	for _, ref := range refs {
		if _, err := h.store.GetVerified(h.ctx, ref); err != nil {
			t.Fatalf("the retained artifact failed its digest check (%s): %v", ref.Key, err)
		}
	}
	h.verifySuccessfulApply(t, apply, *job)

	var stamps []coreWorkspaceStamp
	loadCoreJSON(t, cp.WorkspaceLedger, &stamps)
	expectedWorkspaces := cp.WorkspaceCount
	if expectedWorkspaces == 0 {
		expectedWorkspaces = 14
	}
	if len(stamps) != expectedWorkspaces {
		t.Fatal("the checkpoint's workspace inventory changed")
	}
	stateBucket := h.namespace + "-state"
	list, err := h.storage.ListObjectsV2(h.ctx, &s3.ListObjectsV2Input{Bucket: aws.String(stateBucket)})
	if err != nil || list == nil || aws.ToBool(list.IsTruncated) || len(list.Contents) != len(stamps) {
		t.Fatalf("the state bucket contains extra objects, missing state, or an active lock: %v", err)
	}
	seen := make(map[string]bool, len(stamps))
	for _, stamp := range stamps {
		if stamp.Key != "env:/"+stamp.Workspace+"/"+h.namespace+"/state.tfstate" || seen[stamp.Key] {
			t.Fatal("invalid workspace identity: ", stamp.Key)
		}
		seen[stamp.Key] = true
		object, err := h.storage.GetObject(h.ctx, &s3.GetObjectInput{Bucket: aws.String(stateBucket), Key: aws.String(stamp.Key)})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(io.LimitReader(object.Body, 1<<20))
		_ = object.Body.Close()
		var actual coreWorkspaceStamp
		if err != nil || json.Unmarshal(raw, &actual) != nil || stamp.Lineage == "" ||
			actual.Lineage != stamp.Lineage || actual.Serial != stamp.Serial || fmt.Sprintf("%x", sha256.Sum256(raw)) != stamp.SHA256 {
			t.Fatal("the original state lineage, serial, or digest changed: ", stamp.Key)
		}
	}
	if _, err := h.storage.HeadBucket(h.ctx, &s3.HeadBucketInput{Bucket: aws.String(h.namespace + "-cloud")}); err != nil {
		t.Fatal("the live fixture's Terraform-managed bucket is absent: ", err)
	}
	recordGateEvidence(t, h.namespace, "core-continuation-baseline", map[string]any{
		"checkpoint": cp, "originalPlan": plan, "originalApproval": approval, "originalApply": apply,
		"originalJob": job, "noChange": noChange, "previousNoChange": previousNoChange, "states": stamps, "refs": refs,
	})
	return approval
}

func verifyCoreProviderPods(t *testing.T, h *finalSafetyHarness, cfg configuration) {
	t.Helper()
	var pods corev1.PodList
	if err := h.kube.List(h.ctx, &pods, client.InNamespace(h.namespace)); err != nil {
		t.Fatal(err)
	}
	verified := map[string]string{}
	for _, pod := range pods.Items {
		for _, runner := range pod.Spec.Containers {
			if runner.Name != "terraform-runner" || (runner.Image != cfg.RunnerImage && runner.Image != cfg.FinalSafetyRunnerImage) {
				continue
			}
			for _, mount := range runner.VolumeMounts {
				if mount.Name == "kpcp-reviewed-provider-mirror" && mount.MountPath == "/opt/kpcp/terraform-providers" && mount.ReadOnly &&
					(pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed) {
					verified[string(pod.UID)] = runner.Image
				}
			}
		}
	}
	if len(verified) == 0 {
		t.Fatal("none of the surviving completed Runner Pods shows the admitted read-only provider mirror")
	}
	recordGateEvidence(t, h.namespace, "core-continuation-provider-pods", verified)
}
