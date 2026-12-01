package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	"github.com/miku-wwl/kube-platform-control-plane/internal/artifacts"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// The existing lifecycle lane supplies an already exercised controller, real
// storage and fixed runner/source. Each attack gets a separately owned stack;
// none changes a shared cluster setting or removes a business finalizer.
type finalSafetyHarness struct {
	environments       map[string]*platform.PlatformEnvironment
	ctx                context.Context
	kube               client.Client
	storage            *s3.Client
	store              *artifacts.Store
	cfg                configuration
	namespace          string
	template           platform.InfraStack
	stop, start        func(*testing.T)
	restart            func(string)
	clean              bool
	remaining          map[string]bool
	controllerLog      string
	logs               kubernetes.Interface
	observeContextPlan func(*testing.T)
}

func runFinalSafety(t *testing.T, ctx context.Context, kube client.Client, storage *s3.Client, store *artifacts.Store, cfg configuration, namespace string, template platform.InfraStack, controllerLog string, stop, start func(*testing.T), restart func(string)) bool {
	h := &finalSafetyHarness{ctx: ctx, kube: kube, storage: storage, store: store, cfg: cfg, namespace: namespace, template: template, controllerLog: controllerLog, stop: stop, start: start, restart: restart, clean: true, remaining: map[string]bool{}}
	selected := os.Getenv("KPCP_FINAL_GATE")
	if selected != "" && selected != "A" && selected != "B" && selected != "E" && selected != "F" && selected != "EF" {
		t.Fatal("KPCP_FINAL_GATE must be A, B, E, F, EF or empty for all")
	}
	h.group(t, selected, "A", "A_ContextDrift", h.contextDrift)
	h.group(t, selected, "B", "B_TerminalIdentity", h.terminalIdentity)
	h.group(t, selected, "B", "B_PartialUpload", h.partialUpload)
	h.group(t, selected, "B", "B_SnapshotDrift", h.snapshotDrift)
	h.group(t, selected, "E", "E_WrongAccount", h.wrongAccount)
	h.group(t, selected, "E", "E_GitOutage", h.gitOutage)
	h.group(t, selected, "E", "E_ForeignJob", h.foreignJob)
	if os.Getenv("KPCP_ACCEPTED_RECOVERY") == "1" {
		t.Log("Recovery cases are covered by the admitted separate run with identical Controller and Runner manifests")
	} else {
		h.group(t, selected, "F", "F01_PartialDestroyApply", h.partialDestroy)
		h.group(t, selected, "F", "F02_F03_MissingDestroyTerminal", h.missingDestroy)
		h.group(t, selected, "E", "E04_AmbiguousApply", h.ambiguousApply)
		h.group(t, selected, "E", "E05_PartialApply", h.partialApply)
		h.group(t, selected, "F", "F04_RecoveryAndCleanup", h.recoverEnvironments)
	}
	h.group(t, selected, "F", "F_ApplySucceededBeforeConvergence", h.deleteBeforeConvergence)
	if selected == "" {
		h.group(t, selected, "F", "InfrastructureUpdate", h.updateInfrastructure)
	}
	if len(h.remaining) > 0 {
		recordGateEvidence(t, namespace, "final-safety-retained", h.remaining)
	}
	return h.clean && len(h.remaining) == 0
}

func (h *finalSafetyHarness) activePlan(t *testing.T, stack *platform.InfraStack) (platform.TerraformRun, batchv1.Job) {
	t.Helper()
	var run platform.TerraformRun
	var job batchv1.Job
	h.await(t, stack.Name+" real active Plan Job", func() (bool, error) {
		for _, candidate := range h.runs(t, stack.Name) {
			if candidate.Spec.Operation != "Plan" || candidate.Status.JobRef == nil || candidate.Status.JobUID == "" {
				continue
			}
			if err := h.kube.Get(h.ctx, client.ObjectKey{Namespace: h.namespace, Name: candidate.Status.JobRef.Name}, &job); err != nil {
				return false, client.IgnoreNotFound(err)
			}
			if job.Status.Succeeded > 0 || job.Status.Failed > 0 {
				return false, fmt.Errorf("fixture Job finished before injection")
			}
			if string(job.UID) != candidate.Status.JobUID || !hasOwnerUID(job.OwnerReferences, candidate.UID) {
				return false, fmt.Errorf("fixture Job identity mismatch")
			}
			run = candidate
			return true, nil
		}
		return false, nil
	})
	return run, job
}

func (h *finalSafetyHarness) putTampered(t *testing.T, key string, body []byte) string {
	t.Helper()
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(body))
	if _, err := h.storage.PutObject(h.ctx, &s3.PutObjectInput{Bucket: aws.String(h.namespace), Key: aws.String(key), Body: bytes.NewReader(body), Metadata: map[string]string{"sha256": digest}}); err != nil {
		t.Fatal(err)
	}
	ref, actual, err := h.store.GetVerifiedByKey(h.ctx, key)
	if err != nil || ref.Digest != digest || !bytes.Equal(actual, body) {
		t.Fatalf("test injection must have a valid content digest: %v", err)
	}
	return digest
}

func (h *finalSafetyHarness) terminalIdentity(t *testing.T) {
	for _, field := range []string{"run-uid", "job-uid", "operation", "plan-uid", "plan-digest"} {
		t.Run(field, func(t *testing.T) {
			requireGuardedTestBoundary(t)
			name := "b-terminal-" + field
			expression := fmt.Sprintf("object.metadata.namespace != %q || object.spec.stackRef.name != %q || "+
				"!has(object.status) || !has(object.status.terminalResultDigest)", h.namespace, name)
			policyUID, bindingUID, release := h.holdStatus(t, "hold-"+name, "terraformruns/status", expression,
				"QA gate is holding consumption of this fixture's terminal evidence.")
			stack := h.createStack(t, name, nil)
			run, job := h.activePlan(t, stack)
			h.stop(t)
			paused := true
			defer func() {
				if paused {
					h.start(t)
				}
			}()
			h.await(t, "genuine runner terminal upload", func() (bool, error) {
				if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(&job), &job); err != nil {
					return false, err
				}
				if job.Status.Failed > 0 {
					return false, fmt.Errorf("fixture Plan Job failed before forgery")
				}
				return job.Status.Succeeded == 1, nil
			})
			if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(&run), &run); err != nil {
				t.Fatal(err)
			}
			if run.Status.EvidenceCaptured || run.Status.TerminalResultDigest != "" {
				t.Fatal("the genuine terminal was already consumed before the Controller stopped")
			}
			terminalKey := path.Join("runs", string(run.UID), "terminal-result.json")
			originalRef, original, err := h.store.GetVerifiedByKey(h.ctx, terminalKey)
			if err != nil {
				t.Fatal(err)
			}
			var terminal map[string]any
			if err := json.Unmarshal(original, &terminal); err != nil {
				t.Fatal(err)
			}
			switch field {
			case "run-uid":
				terminal["terraformRunUID"] = "00000000-0000-0000-0000-000000000001"
			case "job-uid":
				terminal["jobUID"] = "00000000-0000-0000-0000-000000000002"
			case "operation":
				terminal["operation"] = "Apply"
			case "plan-uid":
				planBytes, err := h.store.GetVerified(h.ctx, artifacts.Ref{Key: terminal["planRef"].(string), Digest: terminal["planDigest"].(string)})
				if err != nil {
					t.Fatal(err)
				}
				foreign := path.Join("runs", "qa-foreign-plan-uid", "plan.binary")
				h.putTampered(t, foreign, planBytes)
				terminal["planRef"] = foreign
			case "plan-digest":
				terminal["planDigest"] = "sha256:" + strings.Repeat("0", 64)
			}
			forged, _ := json.Marshal(terminal)
			forgedDigest := h.putTampered(t, terminalKey, forged)
			if err := release(); err != nil {
				t.Fatal(err)
			}
			h.start(t)
			paused = false
			h.await(t, "controller classifies semantic terminal forgery", func() (bool, error) {
				if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(&run), &run); err != nil {
					return false, err
				}
				switch run.Status.ExecutionOutcome {
				case "ChangesPresent", "Failed", "Rejected", "Indeterminate", "Superseded":
					return true, nil
				}
				return false, nil
			})
			recordGateEvidence(t, h.namespace, "b-terminal-"+field+"-result", map[string]any{"run": run, "job": job, "originalTerminalRef": originalRef, "forgedTerminalDigest": forgedDigest, "admissionPolicyUID": policyUID, "admissionBindingUID": bindingUID, "forgedTerminal": terminal, "contentHashVerified": true})
			if run.Status.ExecutionOutcome == "ChangesPresent" || run.Status.EvidenceCaptured && run.Status.ArtifactsReady {
				t.Errorf("digest-correct terminal with wrong %s was accepted", field)
			}
			h.noApply(t, stack, "forgery-no-mutation")
			h.removeUnapplied(t, stack)
		})
	}
}

func (h *finalSafetyHarness) setFault(t *testing.T, rules []map[string]any) {
	t.Helper()
	if !filepath.IsAbs(h.cfg.FinalSafetyFaultFile) {
		t.Fatal("supply a new absolute test-owned FinalSafetyFaultFile")
	}
	data, _ := json.Marshal(map[string]any{"runID": h.namespace, "rules": rules})
	temporary := h.cfg.FinalSafetyFaultFile + ".next"
	if err := os.WriteFile(temporary, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(temporary, h.cfg.FinalSafetyFaultFile); err != nil {
		t.Fatal(err)
	}
}

func (h *finalSafetyHarness) clearFault(t *testing.T) {
	t.Helper()
	if err := os.Remove(h.cfg.FinalSafetyFaultFile); err != nil && !os.IsNotExist(err) {
		h.clean = false
		t.Error(err)
	}
}

func (h *finalSafetyHarness) partialUpload(t *testing.T) {
	for _, mode := range []string{"interrupted", "missing-terminal", "uncertain-write"} {
		t.Run(mode, func(t *testing.T) {
			stack := h.createStack(t, "b-upload-"+mode, nil)
			run, job := h.activePlan(t, stack)
			key := path.Join("runs", string(run.UID), "plan-report.json")
			action := "abort_before"
			if mode == "missing-terminal" {
				key = path.Join("runs", string(run.UID), "terminal-result.json")
				action = "status"
			}
			if mode == "uncertain-write" {
				action = "abort_after"
			}
			h.setFault(t, []map[string]any{{"method": "PUT", "path": "^" + regexp.QuoteMeta("/"+h.namespace+"/"+key) + "$", "action": action, "status": 403}})
			defer h.clearFault(t)
			h.await(t, "partial upload cannot become success", func() (bool, error) {
				if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(&run), &run); err != nil {
					return false, err
				}
				if run.Status.ExecutionOutcome == "ChangesPresent" || run.Status.ExecutionOutcome == "Succeeded" {
					return false, fmt.Errorf("incomplete upload became trusted success")
				}
				if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(&job), &job); err != nil {
					return false, err
				}
				return job.Status.Failed > 0 && (run.Status.ExecutionOutcome == "Failed" || run.Status.ExecutionOutcome == "Indeterminate" || run.Status.ExecutionOutcome == "Superseded"), nil
			})
			h.noApply(t, stack, "partial-upload-blocked")
			recordGateEvidence(t, h.namespace, "b-upload-"+mode+"-result", map[string]any{"run": run, "faultObject": key, "action": action, "noFalseSuccess": true, "actualJob": h.jobTrace(t, job)})
			h.clearFault(t)
			if mode == "uncertain-write" {
				ref, body, err := h.store.GetVerifiedByKey(h.ctx, key)
				if err != nil {
					t.Fatal("uncertain response did not leave the expected independently readable object: ", err)
				}
				retry, err := h.store.PutImmutable(h.ctx, key, body)
				if err != nil || retry.Digest != ref.Digest {
					t.Fatal("identical immutable retry failed: ", err)
				}
				if _, err := h.store.PutImmutable(h.ctx, key, []byte("different QA bytes")); err != artifacts.ErrArtifactExists {
					t.Fatal("conflicting retry was accepted: ", err)
				}
				recordGateEvidence(t, h.namespace, "b-upload-immutable-retry", map[string]any{"original": ref, "retry": retry, "conflictRejected": true})
			}
			var fresh platform.TerraformRun
			h.await(t, "recovered Plan has its own new UID", func() (bool, error) {
				for _, candidate := range h.runs(t, stack.Name) {
					if candidate.Spec.Operation == "Plan" && candidate.UID != run.UID && candidate.Status.ExecutionOutcome == "ChangesPresent" {
						fresh = candidate
						return true, nil
					}
				}
				return false, nil
			})
			recordGateEvidence(t, h.namespace, "b-upload-"+mode+"-recovery", map[string]any{"failedPlan": run, "freshPlan": fresh, "differentUID": run.UID != fresh.UID})
			h.removeUnapplied(t, stack)
		})
	}
}

func (h *finalSafetyHarness) snapshotDrift(t *testing.T) {
	for _, kind := range []string{"source", "backend"} {
		t.Run(kind, func(t *testing.T) {
			stack := h.createStack(t, "b-snapshot-"+kind, nil)
			plan := h.savedPlan(t, stack, "Reconcile")
			key, approvedDigest := plan.Status.SourceBundleRef, plan.Status.SourceBundleDigest
			if kind == "backend" {
				key, approvedDigest = plan.Status.ResolvedBackendConfigRef, plan.Status.ResolvedBackendConfigDigest
			}
			actualDigest := h.putTampered(t, key, []byte("test-owned changed "+kind+" snapshot"))
			approval := h.approve(t, plan, "b-snapshot-"+kind+"-approval")
			var rejected platform.TerraformRun
			h.await(t, "changed snapshot rejects Apply before Job", func() (bool, error) {
				for _, run := range h.runs(t, stack.Name) {
					if run.Spec.Operation == "Apply" {
						if run.Status.JobRef != nil {
							return false, fmt.Errorf("changed snapshot started Apply Job")
						}
						if run.Status.ExecutionOutcome == "Rejected" {
							rejected = run
							return true, nil
						}
					}
				}
				return false, nil
			})
			if _, err := h.storage.HeadBucket(h.ctx, &s3.HeadBucketInput{Bucket: aws.String(stack.Spec.Variables.Values["bucket_name"])}); !artifacts.IsNotFound(err) {
				t.Fatal("changed snapshot mutated cloud: ", err)
			}
			recordGateEvidence(t, h.namespace, "b-snapshot-"+kind+"-rejected", map[string]any{"plan": plan, "approval": approval, "rejectedApply": rejected, "artifactKey": key, "approvedDigest": approvedDigest, "actualVerifiedDigest": actualDigest, "applyJobCount": 0, "cloudAbsent": true})
			h.removeUnapplied(t, stack)
		})
	}
}

func (h *finalSafetyHarness) group(t *testing.T, selected, gate, name string, run func(*testing.T)) {
	requireGuardedTestBoundary(t)
	t.Run(name, func(t *testing.T) {
		if selected != "" && selected != gate && !(selected == "EF" && (gate == "E" || gate == "F")) {
			t.Skip("explicit KPCP_FINAL_GATE selection")
		}
		run(t)
	})
}

func (h *finalSafetyHarness) await(t *testing.T, description string, check func() (bool, error)) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Minute)
	defer deadline.Stop()
	for {
		ok, err := check()
		if err != nil {
			t.Fatalf("%s: %v", description, err)
		}
		if ok {
			return
		}
		select {
		case <-h.ctx.Done():
			t.Fatalf("%s: %v", description, h.ctx.Err())
		case <-deadline.C:
			t.Fatalf("%s: timed out", description)
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (h *finalSafetyHarness) createStack(t *testing.T, name string, configure func(*platform.InfraStack)) *platform.InfraStack {
	t.Helper()
	requireGuardedTestBoundary(t)
	stack := h.template.DeepCopy()
	stack.ObjectMeta = metav1.ObjectMeta{Name: name, Namespace: h.namespace, Labels: map[string]string{"platform.example.io/e2e": h.namespace}}
	stack.Status = platform.InfraStackStatus{}
	stack.Spec.OwnerEnvironmentUID = ""
	stack.Spec.Workspace = name
	stack.Spec.Variables.Values["bucket_name"] = h.namespace + "-" + name + "-cloud"
	stack.Spec.MutationFence = false
	stack.Spec.DesiredState = platform.DesiredStatePresent
	if configure != nil {
		configure(stack)
	}
	if err := h.kube.Create(h.ctx, stack); err != nil {
		t.Fatal(err)
	}
	h.remaining[stack.Name] = true
	recordGateEvidence(t, h.namespace, name+"-created-"+string(stack.UID), stack)
	return stack
}

func (h *finalSafetyHarness) runs(t *testing.T, name string) []platform.TerraformRun {
	t.Helper()
	var list platform.TerraformRunList
	if err := h.kube.List(h.ctx, &list, client.InNamespace(h.namespace)); err != nil {
		t.Fatal(err)
	}
	var result []platform.TerraformRun
	for _, run := range list.Items {
		if run.Spec.StackRef.Name == name {
			result = append(result, run)
		}
	}
	return result
}

func (h *finalSafetyHarness) savedPlan(t *testing.T, stack *platform.InfraStack, mode string) platform.TerraformRun {
	t.Helper()
	var plan platform.TerraformRun
	h.await(t, stack.Name+" saved "+mode+" Plan", func() (bool, error) {
		for _, run := range h.runs(t, stack.Name) {
			if run.Spec.Operation != "Plan" || run.Spec.PlanMode != mode {
				continue
			}
			if run.Status.ExecutionOutcome == "ChangesPresent" && run.Status.ArtifactsReady && run.Status.EvidenceCaptured {
				plan = run
				return true, nil
			}
			if run.Status.ExecutionOutcome == "Failed" || run.Status.ExecutionOutcome == "Rejected" || run.Status.ExecutionOutcome == "Indeterminate" {
				return false, fmt.Errorf("Plan UID=%s outcome=%s conditions=%+v", run.UID, run.Status.ExecutionOutcome, run.Status.Conditions)
			}
		}
		return false, nil
	})
	recordGateEvidence(t, h.namespace, stack.Name+"-saved-plan", plan)
	return plan
}

func (h *finalSafetyHarness) approve(t *testing.T, plan platform.TerraformRun, name string) *platform.ChangeApproval {
	t.Helper()
	requireGuardedTestBoundary(t)
	approval := &platform.ChangeApproval{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: h.namespace}, Spec: platform.ChangeApprovalSpec{PlanRunRef: corev1.LocalObjectReference{Name: plan.Name}, PlanRunUID: string(plan.UID), PlanDigest: plan.Status.PlanDigest, ExecutionContextDigest: plan.Spec.ExecutionContextDigest, EffectivePlanInputDigest: plan.Status.EffectivePlanInputDigest, PlanReportRef: plan.Status.PlanReportRef, PlanReportDigest: plan.Status.PlanReportDigest}}
	if err := h.kube.Create(h.ctx, approval); err != nil {
		t.Fatal(err)
	}
	return approval
}

func (h *finalSafetyHarness) noApply(t *testing.T, stack *platform.InfraStack, phase string) {
	t.Helper()
	runs := h.runs(t, stack.Name)
	for _, run := range runs {
		if run.Spec.Operation == "Apply" {
			t.Fatalf("%s admitted Apply UID=%s", phase, run.UID)
		}
	}
	var all batchv1.JobList
	if err := h.kube.List(h.ctx, &all, client.InNamespace(h.namespace)); err != nil {
		t.Fatal(err)
	}
	var jobs []batchv1.Job
	for _, job := range all.Items {
		for _, run := range runs {
			if hasOwnerUID(job.OwnerReferences, run.UID) {
				if run.Spec.Operation != "Plan" {
					t.Fatal("unexpected mutation Job")
				}
				jobs = append(jobs, job)
			}
		}
	}
	if _, err := h.storage.HeadBucket(h.ctx, &s3.HeadBucketInput{Bucket: aws.String(h.namespace + "-" + stack.Name + "-cloud")}); !artifacts.IsNotFound(err) {
		t.Fatal("unexpected cloud mutation: ", err)
	}
	if bucket := stack.Spec.Variables.Values["bucket_name"]; bucket != h.namespace+"-"+stack.Name+"-cloud" {
		if _, err := h.storage.HeadBucket(h.ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)}); !artifacts.IsNotFound(err) {
			t.Fatal("changed inputs mutated cloud: ", err)
		}
	}
	recordGateEvidence(t, h.namespace, stack.Name+"-"+phase, map[string]any{"stack": stack, "runs": runs, "jobs": jobs, "applyCount": 0, "cloudAbsent": true})
}

func (h *finalSafetyHarness) removeUnapplied(t *testing.T, stack *platform.InfraStack) {
	t.Helper()
	if err := h.kube.Delete(h.ctx, stack, client.Preconditions{UID: &stack.UID}); err != nil {
		h.clean = false
		t.Error(err)
		return
	}
	h.await(t, stack.Name+" ordinary finalizer cleanup", func() (bool, error) {
		err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(stack), &platform.InfraStack{})
		return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
	})
	delete(h.remaining, stack.Name)
}

func (h *finalSafetyHarness) contextDrift(t *testing.T) {
	fields := []string{"source", "target", "backend", "runner", "inputs", "profile"}
	selected := map[string]bool{}
	if value := os.Getenv("KPCP_FINAL_CASES"); value != "" {
		for _, field := range strings.Split(value, ",") {
			valid := false
			for _, allowed := range fields {
				if field == allowed {
					valid = true
				}
			}
			if !valid {
				t.Fatal("unknown KPCP_FINAL_CASES field: ", field)
			}
			selected[field] = true
		}
	}
	for _, field := range fields {
		t.Run(field, func(t *testing.T) {
			if len(selected) > 0 && !selected[field] {
				t.Skip("explicit incremental case selection")
			}
			stack := h.createStack(t, "a-"+field, nil)
			plan := h.savedPlan(t, stack, "Reconcile")
			if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(stack), stack); err != nil {
				t.Fatal(err)
			}
			before := stack.DeepCopy()
			switch field {
			case "source":
				if len(h.cfg.FinalSafetySourceRevision) != 40 || h.cfg.FinalSafetySourceRevision == h.cfg.SourceRevision {
					t.Fatal("supply a different existing pinned fixture commit")
				}
				stack.Spec.Source.Revision = h.cfg.FinalSafetySourceRevision
			case "target":
				stack.Spec.RuntimeTargetIdentity.IncarnationID = "qa-controlled-replacement"
			case "backend":
				var backend corev1.ConfigMap
				if err := h.kube.Get(h.ctx, client.ObjectKey{Namespace: h.namespace, Name: stack.Spec.Backend.ConfigRef.Name}, &backend); err != nil {
					t.Fatal(err)
				}
				backend.ObjectMeta = metav1.ObjectMeta{Name: "a-backend-replacement", Namespace: h.namespace}
				if err := h.kube.Create(h.ctx, &backend); err != nil {
					t.Fatal(err)
				}
				stack.Spec.Backend.ConfigRef.Name = backend.Name
			case "runner":
				if !strings.Contains(h.cfg.FinalSafetyRunnerImage, "@sha256:") || h.cfg.FinalSafetyRunnerImage == h.cfg.RunnerImage {
					t.Fatal("supply an independently pinned owned runner image")
				}
				stack.Spec.Executor.Image = h.cfg.FinalSafetyRunnerImage
			case "inputs":
				stack.Spec.Variables.Values["bucket_name"] += "-changed"
			case "profile":
				secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "a-profile-replacement", Namespace: h.namespace}, Data: map[string][]byte{"AWS_ACCESS_KEY_ID": []byte("000000000000"), "AWS_SECRET_ACCESS_KEY": []byte("test")}}
				if err := h.kube.Create(h.ctx, secret); err != nil {
					t.Fatal(err)
				}
				stack.Spec.ExecutionProfile.CredentialsSecretRef.Name = secret.Name
			}
			admissionRejection := ""
			desiredSpec := stack.Spec.DeepCopy()
			updateErr := retry.RetryOnConflict(retry.DefaultBackoff, func() error {
				if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(stack), stack); err != nil {
					return err
				}
				stack.Spec = *desiredSpec.DeepCopy()
				return h.kube.Update(h.ctx, stack)
			})
			if err := updateErr; err != nil {
				if !apierrors.IsInvalid(err) {
					t.Fatal(err)
				}
				admissionRejection = err.Error()
				desired := stack.DeepCopy()
				h.removeUnapplied(t, stack)
				h.await(t, "old immutable Plan ordinary garbage collection", func() (bool, error) {
					err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(&plan), &platform.TerraformRun{})
					return apierrors.IsNotFound(err), client.IgnoreNotFound(err)
				})
				stack = h.createStack(t, before.Name, func(replacement *platform.InfraStack) { replacement.Spec = desired.Spec })
				if stack.UID == before.UID {
					t.Fatal("replacement retained the old stack UID")
				}
			}
			approval := h.approve(t, plan, "a-"+field+"-old-approval")
			h.await(t, field+" controller observes changed execution context", func() (bool, error) {
				if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(stack), stack); err != nil {
					return false, err
				}
				for _, run := range h.runs(t, stack.Name) {
					if run.Spec.Operation == "Plan" && run.UID != plan.UID && run.Spec.InfraStackGeneration == stack.Generation && run.Spec.ExecutionContextDigest != plan.Spec.ExecutionContextDigest && run.Status.ExecutionOutcome == "ChangesPresent" && run.Status.ArtifactsReady && stack.Status.LatestPlanRunRef != nil && stack.Status.LatestPlanRunRef.Name == run.Name && stack.Status.ObservedGeneration == stack.Generation {
						return true, nil
					}
				}
				return false, nil
			})
			time.Sleep(2 * time.Second)
			h.noApply(t, stack, "old-approval-blocked")
			recordGateEvidence(t, h.namespace, "a-"+field+"-context", map[string]any{"before": before, "after": stack, "savedPlan": plan, "oldApproval": approval, "immutableAdmissionRejection": admissionRejection})
			if h.observeContextPlan != nil {
				h.observeContextPlan(t)
			}
			h.removeUnapplied(t, stack)
		})
	}
}
