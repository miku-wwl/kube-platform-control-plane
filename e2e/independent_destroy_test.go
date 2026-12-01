package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	"github.com/miku-wwl/kube-platform-control-plane/internal/artifacts"
	"github.com/miku-wwl/kube-platform-control-plane/internal/console"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func newLifecycleConsole(t *testing.T, ctx context.Context, kube client.Client, store *artifacts.Store) func(*testing.T, string, string, any, int) []byte {
	t.Helper()
	api, err := console.NewServer(kube, store, "deterministic", console.DeterministicDraftGenerator{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	apiServer := httptest.NewServer(api.Handler())
	t.Cleanup(apiServer.Close)
	return func(t *testing.T, method, path string, payload any, expected int) []byte {
		if method != http.MethodGet {
			requireGuardedTestBoundary(t)
		}
		t.Helper()
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		request, err := http.NewRequestWithContext(ctx, method, apiServer.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := apiServer.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		content, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != expected {
			t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, response.StatusCode, expected, content)
		}
		return content
	}
}

func consoleApprovalPayload(p platform.TerraformRun) console.ApprovalRequest {
	return console.ApprovalRequest{PlanRunUID: string(p.UID), PlanDigest: p.Status.PlanDigest, ExecutionContextDigest: p.Spec.ExecutionContextDigest, EffectivePlanInputDigest: p.Status.EffectivePlanInputDigest, PlanReportRef: p.Status.PlanReportRef, PlanReportDigest: p.Status.PlanReportDigest}
}

func exactApproval(name, prefix string, current platform.TerraformRun) *platform.ChangeApproval {
	return &platform.ChangeApproval{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: prefix}, Spec: platform.ChangeApprovalSpec{PlanRunRef: corev1.LocalObjectReference{Name: current.Name}, PlanRunUID: string(current.UID), PlanDigest: current.Status.PlanDigest, ExecutionContextDigest: current.Spec.ExecutionContextDigest, EffectivePlanInputDigest: current.Status.EffectivePlanInputDigest, PlanReportRef: current.Status.PlanReportRef, PlanReportDigest: current.Status.PlanReportDigest}}
}

func verifyIndependentDestroy(t *testing.T, h *finalSafetyHarness, environment *platform.PlatformEnvironment,
	approvalBefore platform.ChangeApproval, apiRequest func(*testing.T, string, string, any, int) []byte,
	restart func(string)) {
	t.Helper()
	requireGuardedTestBoundary(t)
	ctx, kube, storage, store, cfg, prefix := h.ctx, h.kube, h.storage, h.store, h.cfg, h.namespace
	stateBucket := prefix + "-state"
	runtimeKey := client.ObjectKey{Namespace: prefix, Name: "runtime"}
	var plan platform.TerraformRun
	countApply := func() int {
		count := 0
		for _, run := range h.runs(t, "environment-infra") {
			if run.Spec.Operation == "Apply" {
				count++
			}
		}
		return count
	}
	scopedFault := cfg.FinalSafetyFaultFile != "" && cfg.FaultFile == ""
	hasFault := scopedFault || cfg.FaultFile != ""
	faultHarness := &finalSafetyHarness{cfg: cfg, namespace: prefix, clean: true}
	if scopedFault {
		faultHarness.setFault(t, []map[string]any{{
			"method": "GET", "path": "^/" + regexp.QuoteMeta(stateBucket) + "/.*state\\.tfstate$", "action": "status", "status": 503,
		}})
		defer faultHarness.clearFault(t)
	}
	if cfg.FaultFile != "" {
		if !filepath.IsAbs(cfg.FaultFile) {
			t.Fatal("FaultFile must be an absolute test-owned path")
		}
		fault, err := os.OpenFile(cfg.FaultFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer os.Remove(cfg.FaultFile)
		if _, err := fault.Write([]byte(prefix)); err != nil {
			_ = fault.Close()
			t.Fatal(err)
		}
		if err := fault.Close(); err != nil {
			t.Fatal(err)
		}
	}
	apiRequest(t, "DELETE", "/api/environments/"+prefix+"/environment", console.DeleteEnvironmentRequest{UID: "stale"}, http.StatusConflict)
	apiRequest(t, "DELETE", "/api/environments/"+prefix+"/environment", console.DeleteEnvironmentRequest{UID: string(environment.UID)}, http.StatusAccepted)
	if hasFault {
		h.await(t, "transient Destroy Plan failure", func() (bool, error) {
			var jobs batchv1.JobList
			if err := kube.List(ctx, &jobs, client.InNamespace(prefix)); err != nil {
				return false, err
			}
			for _, job := range jobs.Items {
				if strings.HasPrefix(job.Name, "environment-infra-destroy-") && job.Status.Failed > 0 {
					t.Logf("transient cloud failure Job UID=%s", job.UID)
					return true, nil
				}
			}
			return false, nil
		})
		if err := kube.Get(ctx, client.ObjectKeyFromObject(environment), environment); err != nil || len(environment.Finalizers) == 0 {
			t.Fatal("transient cloud error released deletion finalizer: ", err)
		}
		if _, err := storage.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(prefix + "-cloud")}); err != nil {
			t.Fatal("cloud resource was removed before approved Destroy: ", err)
		}
		if countApply() != 1 {
			t.Fatal("transient failure admitted an unapproved Destroy Apply")
		}
		if scopedFault {
			faultHarness.clearFault(t)
		} else if err := os.Remove(cfg.FaultFile); err != nil {
			t.Fatal(err)
		}
		h.await(t, "recovered Destroy Plan", func() (bool, error) {
			var runs platform.TerraformRunList
			if err := kube.List(ctx, &runs, client.InNamespace(prefix)); err != nil {
				return false, err
			}
			for _, run := range runs.Items {
				if run.Spec.StackRef.Name == "environment-infra" && run.Spec.Operation == "Plan" && run.Spec.PlanMode == "Destroy" && run.Status.ExecutionOutcome == "ChangesPresent" {
					plan = run
					return true, nil
				}
			}
			return false, nil
		})
	} else {
		plan = h.savedPlan(t, &platform.InfraStack{ObjectMeta: metav1.ObjectMeta{Name: "environment-infra"}}, "Destroy")
	}
	if err := kube.Get(ctx, runtimeKey, &corev1.ConfigMap{}); !apierrors.IsNotFound(err) {
		t.Fatal("owned runtime must be pruned before Destroy approval: ", err)
	}
	if err := kube.Get(ctx, client.ObjectKeyFromObject(environment), environment); err != nil {
		t.Fatal("finalizer released before destroy approval: ", err)
	}
	if len(environment.Finalizers) == 0 {
		t.Fatal("missing deletion finalizer")
	}
	h.await(t, "Destroy approval admission", func() (bool, error) {
		var stack platform.InfraStack
		if err := kube.Get(ctx, client.ObjectKey{Namespace: prefix, Name: "environment-infra"}, &stack); err != nil {
			return false, err
		}
		condition := meta.FindStatusCondition(stack.Status.Conditions, "Ready")
		return stack.Status.LatestPlanRunRef != nil && stack.Status.LatestPlanRunRef.Name == plan.Name && condition != nil && condition.Reason == "WaitingApproval", nil
	})
	badDestroy := exactApproval("wrong-destroy-digest", prefix, plan)
	badDestroy.Spec.PlanDigest = "sha256:not-the-destroy-plan"
	if err := kube.Create(ctx, badDestroy); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)
	if countApply() != 1 {
		t.Fatal("Reconcile approval or mismatched Destroy approval authorized Destroy")
	}
	if _, err := storage.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(prefix + "-cloud")}); err != nil {
		t.Fatal("unapproved Destroy changed the cloud resource: ", err)
	}
	recordGateEvidence(t, prefix, "destroy-approval-blocked", map[string]any{"environment": environment, "plan": plan, "badApproval": badDestroy, "existingReconcileApproval": approvalBefore, "applyCount": countApply()})
	restart("destroy-pending-approval")
	apiRequest(t, "POST", "/api/terraform-runs/"+prefix+"/"+plan.Name+"/approve", consoleApprovalPayload(plan), http.StatusCreated)
	var destroyApply platform.TerraformRun
	h.await(t, "active Destroy Apply Job", func() (bool, error) {
		var runs platform.TerraformRunList
		if err := kube.List(ctx, &runs, client.InNamespace(prefix)); err != nil {
			return false, err
		}
		for _, run := range runs.Items {
			if run.Spec.StackRef.Name == "environment-infra" && run.Spec.Operation == "Apply" && run.Spec.PlanMode == "Destroy" && run.Status.JobRef != nil {
				var job batchv1.Job
				if err := kube.Get(ctx, client.ObjectKey{Namespace: prefix, Name: run.Status.JobRef.Name}, &job); err != nil {
					if apierrors.IsNotFound(err) && run.Status.JobUID == "" {
						recordGateEvidence(t, prefix, "destroy-intent-before-job", run)
						return false, nil
					}
					return false, err
				}
				if run.Status.JobUID == "" {
					return false, nil
				}
				if run.Status.JobUID != string(job.UID) || !hasOwnerUID(job.OwnerReferences, run.UID) {
					return false, fmt.Errorf("Destroy Job identity does not match the durable intent")
				}
				destroyApply = run
				if job.Status.Succeeded > 0 || job.Status.Failed > 0 {
					return false, fmt.Errorf("Destroy was no longer active before restart")
				}
				recordGateEvidence(t, prefix, "destroy-active-before-restart", map[string]any{"run": run, "job": job})
				return true, nil
			}
		}
		return false, nil
	})
	restart("active-destroy")
	h.await(t, "verified environment deletion", func() (bool, error) {
		err := kube.Get(ctx, client.ObjectKeyFromObject(environment), environment)
		return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
	})
	apiRequest(t, "GET", "/api/environments/"+prefix+"/environment", nil, http.StatusNotFound)
	if _, err := storage.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(prefix + "-cloud")}); !artifacts.IsNotFound(err) {
		t.Fatal("Terraform resource deletion is not verified: ", err)
	}
	terminalRef, terminalBytes, err := store.GetVerifiedByKey(ctx, "runs/"+string(destroyApply.UID)+"/terminal-result.json")
	if err != nil {
		t.Fatal("Destroy terminal evidence missing after recovery: ", err)
	}
	var terminal struct {
		RunUID                                                   string `json:"terraformRunUID"`
		JobUID, Operation, ExecutionOutcome, PlanRef, PlanDigest string
		TerraformExitCode                                        int
		ArtifactsReady                                           bool
	}
	if err := json.Unmarshal(terminalBytes, &terminal); err != nil || terminal.RunUID != string(destroyApply.UID) || terminal.JobUID != destroyApply.Status.JobUID || terminal.Operation != "Apply" || terminal.ExecutionOutcome != "Succeeded" || terminal.TerraformExitCode != 0 || !terminal.ArtifactsReady || terminal.PlanRef != plan.Status.PlanRef || terminal.PlanDigest != plan.Status.PlanDigest {
		t.Fatalf("Destroy did not retain the exact saved-plan terminal identity: %+v %v", terminal, err)
	}
	recordGateEvidence(t, prefix, "destroy-recovered-terminal", map[string]any{"terminal": terminal, "ref": terminalRef, "environmentNotFound": true, "cloudNotFound": true})
	var sentinel corev1.ConfigMap
	if err := kube.Get(ctx, client.ObjectKey{Namespace: prefix, Name: "unrelated"}, &sentinel); err != nil || sentinel.Data["sentinel"] != prefix {
		t.Fatal("unrelated runtime resource changed: ", err)
	}
}
