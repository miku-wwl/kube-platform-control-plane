package e2e

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/wait"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestInfrastructureLifecycle(t *testing.T) {
	if os.Getenv("KPCP_SMOKE") != "1" {
		t.Skip("requires a Guard-admitted lab with a dedicated smoke Class and namespace")
	}
	cfg := admittedLab(t)
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
	defer cancel()
	scheme := runtime.NewScheme()
	must(t, corev1.AddToScheme(scheme))
	must(t, platform.AddToScheme(scheme))
	kube, err := client.New(cfg.kubeREST(t, cfg.Context), client.Options{Scheme: scheme})
	must(t, err)

	var class platform.EnvironmentClass
	var namespace corev1.Namespace
	if !strings.HasPrefix(cfg.SmokeNamespace, "kpcp-smoke-") || cfg.SmokeClass == "" {
		t.Fatal("set SmokeNamespace and SmokeClass in the private fixture")
	}
	must(t, kube.Get(ctx, client.ObjectKey{Name: cfg.SmokeNamespace}, &namespace))
	must(t, kube.Get(ctx, client.ObjectKey{Name: cfg.SmokeClass}, &class))
	profile := class.Spec.ExecutionProfile
	bucket := class.Spec.Inputs["bucket_name"]
	const account = "000000000000"
	if cfg.HostEndpoint != "http://127.0.0.1:4566" || cfg.HostEndpoint != os.Getenv("KPCP_INFRA_HOST_LOCALSTACK") ||
		cfg.PodEndpoint != "http://host.docker.internal:4566" || cfg.PodEndpoint != os.Getenv("KPCP_INFRA_POD_LOCALSTACK") ||
		profile == nil || profile.Mode != "emulator" || profile.AccountID != account ||
		profile.S3Endpoint != cfg.PodEndpoint || profile.STSEndpoint != cfg.PodEndpoint ||
		class.Spec.ApprovalPolicy != platform.ApprovalPolicyManual || !strings.HasPrefix(bucket, "kpcp-smoke-") ||
		class.Spec.Source.Path != "test/fixtures/terraform/aws-compatible-basic" || namespace.DeletionTimestamp != nil {
		t.Fatal("the fixture must use a dedicated bucket, the S3 fixture module, manual approval and the admitted LocalStack endpoints")
	}
	var environments platform.PlatformEnvironmentList
	must(t, kube.List(ctx, &environments))
	for _, env := range environments.Items {
		if env.Namespace == namespace.Name || (env.Spec.ClassRef != nil && env.Spec.ClassRef.Name == class.Name) {
			t.Fatal("the smoke namespace and Class must be unused")
		}
	}
	mockAWS := aws.Config{Region: profile.Region, Credentials: credentials.NewStaticCredentialsProvider(account, "test", "")}
	identity, err := sts.NewFromConfig(mockAWS, func(o *sts.Options) {
		o.BaseEndpoint = aws.String(cfg.HostEndpoint)
	}).GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	must(t, err)
	if aws.ToString(identity.Account) != account {
		t.Fatal("LocalStack did not report the isolated emulator account")
	}
	buckets := s3.NewFromConfig(mockAWS, func(o *s3.Options) {
		o.BaseEndpoint, o.UsePathStyle = aws.String(cfg.HostEndpoint), true
	})
	checkBucket := func(want bool) {
		t.Helper()
		_, err := buckets.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)})
		var response interface{ HTTPStatusCode() int }
		if (want && err != nil) || (!want && (!errors.As(err, &response) || response.HTTPStatusCode() != 404)) {
			t.Fatalf("bucket existence should be %t: %v", want, err)
		}
	}
	checkBucket(false)

	env := &platform.PlatformEnvironment{
		ObjectMeta: metav1.ObjectMeta{Name: "smoke", Namespace: namespace.Name},
		Spec: platform.PlatformEnvironmentSpec{
			ClassRef: &corev1.LocalObjectReference{Name: class.Name},
			Region:   class.Spec.Target.Region,
			Capacity: platform.CapacitySpec{NodeCount: 1},
		},
	}
	var valkey *halterSmoke
	if class.Spec.RuntimeProfile.OperatorManifestRef != "" {
		env.Spec.Valkey = platform.ValkeyIntentSpec{Enabled: true, Shards: 3, Replicas: 1}
		valkey = newHalterSmoke(t, ctx, cfg, &class)
	}

	requireMutationStage(t)
	must(t, kube.Create(ctx, env))
	t.Logf("smoke environment %s UID %s", client.ObjectKeyFromObject(env), env.UID)
	key := client.ObjectKeyFromObject(env)
	stackKey := client.ObjectKey{Namespace: env.Namespace, Name: env.Name + "-infra"}
	ownedPlan := func(mode string) platform.TerraformRun {
		t.Helper()
		var plan platform.TerraformRun
		eventually(t, ctx, mode+" saved Plan awaiting approval", func(ctx context.Context) (bool, error) {
			var stack platform.InfraStack
			if err := kube.Get(ctx, stackKey, &stack); err != nil {
				return false, client.IgnoreNotFound(err)
			}
			owner := metav1.GetControllerOf(&stack)
			if owner == nil || owner.UID != env.UID {
				return false, fmt.Errorf("InfraStack is not owned by the smoke Environment")
			}
			ready := meta.FindStatusCondition(stack.Status.Conditions, "Ready")
			ref := stack.Status.LatestPlanRunRef
			if ready == nil || ready.Reason != "WaitingApproval" || ready.ObservedGeneration != stack.Generation || ref == nil {
				return false, nil
			}
			if err := kube.Get(ctx, client.ObjectKey{Namespace: env.Namespace, Name: ref.Name}, &plan); err != nil {
				return false, client.IgnoreNotFound(err)
			}
			owner = metav1.GetControllerOf(&plan)
			return owner != nil && owner.UID == stack.UID && plan.Spec.PlanMode == mode &&
				plan.Spec.Operation == "Plan" && plan.Spec.Inputs["bucket_name"] == bucket &&
				plan.Status.ExecutionOutcome == "ChangesPresent" && plan.Status.ArtifactsReady && plan.Status.EvidenceCaptured &&
				plan.Status.PlanDigest != "" && plan.Status.PlanReportDigest != "", nil
		})
		return plan
	}
	applyRuns := func(plan platform.TerraformRun) []platform.TerraformRun {
		t.Helper()
		var runs platform.TerraformRunList
		must(t, kube.List(ctx, &runs, client.InNamespace(env.Namespace)))
		var applies []platform.TerraformRun
		for _, run := range runs.Items {
			if run.Spec.PlanRunUID == string(plan.UID) && run.Spec.Operation == "Apply" {
				applies = append(applies, run)
			}
		}
		return applies
	}
	approve := func(plan platform.TerraformRun, name, digest string) *platform.ChangeApproval {
		t.Helper()
		if len(applyRuns(plan)) != 0 {
			t.Fatal("Apply appeared before the exact approval")
		}
		approval := &platform.ChangeApproval{
			ObjectMeta: metav1.ObjectMeta{Name: env.Name + "-" + name, Namespace: env.Namespace},
			Spec: platform.ChangeApprovalSpec{
				PlanRunRef: corev1.LocalObjectReference{Name: plan.Name}, PlanRunUID: string(plan.UID),
				PlanDigest: digest, ExecutionContextDigest: plan.Spec.ExecutionContextDigest,
				EffectivePlanInputDigest: plan.Status.EffectivePlanInputDigest,
				PlanReportRef:            plan.Status.PlanReportRef, PlanReportDigest: plan.Status.PlanReportDigest,
			},
		}
		requireMutationStage(t)
		must(t, kube.Create(ctx, approval))
		return approval
	}

	plan := ownedPlan("Reconcile")
	approve(plan, "wrong-digest", "sha256:"+strings.Repeat("0", 64))
	// Give the controller time to process the mismatched approval first.
	observeUntil := time.Now().Add(12 * time.Second)
	eventually(t, ctx, "mismatched approval remains fenced", func(context.Context) (bool, error) {
		if len(applyRuns(plan)) != 0 {
			return false, fmt.Errorf("the mismatched approval admitted an Apply")
		}
		return time.Now().After(observeUntil), nil
	})
	checkBucket(false)
	approved := approve(plan, "create", plan.Status.PlanDigest)
	eventually(t, ctx, "Environment Ready", func(ctx context.Context) (bool, error) {
		var current platform.PlatformEnvironment
		if err := kube.Get(ctx, key, &current); err != nil {
			return false, err
		}
		if current.UID != env.UID {
			return false, fmt.Errorf("the Environment was replaced")
		}
		ready := meta.FindStatusCondition(current.Status.Conditions, "Ready")
		env.Status = current.Status
		return ready != nil && ready.Status == metav1.ConditionTrue && ready.ObservedGeneration == current.Generation, nil
	})
	applies := applyRuns(plan)
	if len(applies) != 1 || applies[0].Spec.ApprovalUID != string(approved.UID) ||
		applies[0].Spec.PlanDigest != plan.Status.PlanDigest || applies[0].Status.ExecutionOutcome != "Succeeded" {
		t.Fatal("expected one successful Apply bound to the saved Plan and approval")
	}
	checkBucket(true)
	if valkey != nil {
		valkey.checkReady(t, ctx, kube, env)
	}

	requireMutationStage(t)
	must(t, kube.Delete(ctx, env, client.Preconditions{UID: &env.UID}))
	destroyPlan := ownedPlan("Destroy")
	checkBucket(true)
	approve(destroyPlan, "destroy", destroyPlan.Status.PlanDigest)
	eventually(t, ctx, "normal Environment and InfraStack finalization", func(ctx context.Context) (bool, error) {
		err := kube.Get(ctx, key, &platform.PlatformEnvironment{})
		if !apierrors.IsNotFound(err) {
			return false, err
		}
		err = kube.Get(ctx, stackKey, &platform.InfraStack{})
		return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
	})
	checkBucket(false)
	if valkey != nil {
		valkey.checkPruned(t, ctx)
	}
}

func eventually(t *testing.T, ctx context.Context, what string, predicate wait.ConditionWithContextFunc) {
	t.Helper()
	if err := wait.PollUntilContextCancel(ctx, time.Second, true, predicate); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
