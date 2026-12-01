package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	"github.com/miku-wwl/kube-platform-control-plane/internal/cloud"
	"os"
	"path"
	"path/filepath"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/miku-wwl/kube-platform-control-plane/internal/artifacts"
	"github.com/miku-wwl/kube-platform-control-plane/internal/planview"
	"github.com/miku-wwl/kube-platform-control-plane/internal/terraform"
)

type terminalResult struct {
	Recovery                 *terraform.RecoveryObservation `json:"recovery,omitempty"`
	RunUID                   string                         `json:"terraformRunUID"`
	JobUID                   string                         `json:"jobUID,omitempty"`
	StartedAt                time.Time                      `json:"startedAt"`
	FinishedAt               time.Time                      `json:"finishedAt"`
	Operation                string                         `json:"operation"`
	TerraformExitCode        int                            `json:"terraformExitCode"`
	ExecutionOutcome         string                         `json:"executionOutcome"`
	MutationClassification   string                         `json:"mutationClassification,omitempty"`
	MutationMayHaveOccurred  bool                           `json:"mutationMayHaveOccurred"`
	ArtifactsReady           bool                           `json:"artifactsReady"`
	HasChanges               bool                           `json:"hasChanges"`
	Error                    string                         `json:"error,omitempty"`
	PlanRef                  string                         `json:"planRef,omitempty"`
	PlanDigest               string                         `json:"planDigest,omitempty"`
	SourceBundleRef          string                         `json:"sourceBundleRef,omitempty"`
	SourceBundleDigest       string                         `json:"sourceBundleDigest,omitempty"`
	BackendConfigRef         string                         `json:"backendConfigRef,omitempty"`
	BackendConfigDigest      string                         `json:"backendConfigDigest,omitempty"`
	PlanReportRef            string                         `json:"planReportRef,omitempty"`
	PlanReportDigest         string                         `json:"planReportDigest,omitempty"`
	TerminalResultRef        string                         `json:"terminalResultRef,omitempty"`
	EffectivePlanInputDigest string                         `json:"effectivePlanInputDigest,omitempty"`
	TargetDiscoveryRef       string                         `json:"targetDiscoveryRef,omitempty"`
	TargetDiscoveryDigest    string                         `json:"targetDiscoveryDigest,omitempty"`
}

func main() {
	var operation string
	var workingDir string
	var workspace string
	var backendConfig string
	var planPath string
	var terraformBinary string
	var lockTimeout time.Duration
	var parallelism int
	var destroy bool
	var artifactEndpoint string
	var artifactRegion string
	var artifactBucket string
	var artifactKMSKeyID string
	var infrastructureExecutionRoleARN string
	var artifactPrefix string
	var sourceRoot string
	var sourceBundleRef string
	var sourceBundleDigest string
	var planRef string
	var planDigest string
	var backendConfigRef string
	var backendConfigDigest string
	var targetDiscoveryRef string
	var targetDiscoveryDigest string
	var runUID string
	var expectedVersion, recoverySource, planReportRef, planReportDigest string

	flag.StringVar(&operation, "operation", "", "Terraform operation: Plan or Apply")
	flag.StringVar(&workingDir, "working-dir", "/workspace/terraform", "absolute Terraform working directory")
	flag.StringVar(&workspace, "workspace", "default", "Terraform workspace")
	flag.StringVar(&backendConfig, "backend-config", "", "resolved non-secret backend config path")
	flag.StringVar(&planPath, "plan", "plan.binary", "saved plan path")
	flag.StringVar(&terraformBinary, "terraform-binary", "terraform", "Terraform executable")
	flag.DurationVar(&lockTimeout, "lock-timeout", 0, "Terraform backend lock timeout")
	flag.IntVar(&parallelism, "parallelism", 0, "optional Terraform resource parallelism")
	flag.BoolVar(&destroy, "destroy", false, "create a Terraform destroy plan")
	flag.StringVar(&artifactEndpoint, "artifact-endpoint", "", "S3-compatible artifact endpoint")
	flag.StringVar(&artifactRegion, "artifact-region", "us-east-1", "artifact bucket region")
	flag.StringVar(&artifactBucket, "artifact-bucket", "", "artifact bucket")
	flag.StringVar(&artifactKMSKeyID, "artifact-kms-key-id", "", "optional AWS KMS key ID or ARN")
	flag.StringVar(&infrastructureExecutionRoleARN, "infrastructure-execution-role-arn", "", "optional Terraform AWS provider AssumeRole ARN")
	flag.StringVar(&artifactPrefix, "artifact-prefix", "", "immutable artifact key prefix")
	flag.StringVar(&sourceRoot, "source-root", "", "pristine source root for source bundle creation")
	flag.StringVar(&sourceBundleRef, "source-bundle-ref", "", "immutable source bundle object key")
	flag.StringVar(&sourceBundleDigest, "source-bundle-digest", "", "source bundle digest")
	flag.StringVar(&planRef, "plan-ref", "", "immutable saved plan object key")
	flag.StringVar(&planDigest, "plan-digest", "", "saved plan digest")
	flag.StringVar(&backendConfigRef, "backend-config-ref", "", "immutable backend snapshot object key")
	flag.StringVar(&backendConfigDigest, "backend-config-digest", "", "backend snapshot digest")
	flag.StringVar(&targetDiscoveryRef, "target-discovery-ref", "", "trusted target discovery object key to retain for Destroy")
	flag.StringVar(&targetDiscoveryDigest, "target-discovery-digest", "", "trusted target discovery digest to retain for Destroy")
	flag.StringVar(&runUID, "run-uid", "", "immutable TerraformRun UID")
	flag.StringVar(&expectedVersion, "expected-terraform-version", "", "expected Terraform version")
	flag.StringVar(&recoverySource, "recovery-source", "", "retained mutating execution identity")
	flag.StringVar(&planReportRef, "plan-report-ref", "", "approved recovery Plan report key")
	flag.StringVar(&planReportDigest, "plan-report-digest", "", "approved recovery Plan report digest")
	flag.Parse()
	startedAt := time.Now().UTC()

	request := terraform.Request{
		RecordState:                    operation == "Plan",
		WorkingDir:                     workingDir,
		Workspace:                      workspace,
		BackendConfigPath:              backendConfig,
		PlanPath:                       planPath,
		LockTimeout:                    lockTimeout,
		Destroy:                        destroy,
		InfrastructureExecutionRoleARN: infrastructureExecutionRoleARN,
	}
	if parallelism > 0 {
		value := int32(parallelism)
		request.Parallelism = &value
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	jobUID, err := resolveJobUID(ctx)
	if err != nil {
		emit(terminalResult{RunUID: runUID, Operation: operation, StartedAt: startedAt, FinishedAt: time.Now().UTC(), ExecutionOutcome: "Failed", MutationClassification: "FailedPreMutation", Error: err.Error()})
		os.Exit(2)
	}
	executor := terraform.Executor{Runner: terraform.OSCommandRunner{Binary: terraformBinary}}
	store, storeErr := buildArtifactStore(artifactEndpoint, artifactRegion, artifactBucket, artifactKMSKeyID)
	if storeErr != nil {
		emit(terminalResult{RunUID: runUID, JobUID: jobUID, Operation: operation, StartedAt: startedAt, FinishedAt: time.Now().UTC(), ExecutionOutcome: "Failed", MutationClassification: "FailedPreMutation", Error: storeErr.Error()})
		os.Exit(2)
	}
	if err := prepareArtifacts(ctx, store, request, sourceRoot, sourceBundleRef, sourceBundleDigest, planRef, planDigest, backendConfigRef, backendConfigDigest); err != nil {
		terminal := terminalResult{RunUID: runUID, JobUID: jobUID, Operation: operation, StartedAt: startedAt, FinishedAt: time.Now().UTC(), ExecutionOutcome: "Failed", MutationClassification: "FailedPreMutation", Error: err.Error()}
		_ = persistTerminalResult(ctx, store, artifactPrefix, &terminal)
		emit(terminal)
		os.Exit(2)
	}
	var inputs map[string]string
	var profile platform.ExecutionProfile
	prepareErr := json.Unmarshal([]byte(os.Getenv("PCP_MODULE_INPUTS")), &inputs)
	if prepareErr == nil {
		prepareErr = json.Unmarshal([]byte(os.Getenv("PCP_EXECUTION_PROFILE")), &profile)
	}
	if prepareErr == nil {
		prepareErr = cloud.ValidateExecutionProfile(&profile)
	}
	account := os.Getenv("AWS_ACCESS_KEY_ID")
	if account == "test" {
		account = "000000000000"
	}
	if prepareErr == nil && account != profile.AccountID {
		prepareErr = fmt.Errorf("runner credential account differs from frozen profile")
	}
	if prepareErr == nil && (profile.S3Endpoint != artifactEndpoint || profile.ArtifactBucket != artifactBucket || profile.Region != artifactRegion) {
		prepareErr = fmt.Errorf("artifact configuration differs from frozen execution profile")
	}
	if prepareErr == nil {
		inputs, prepareErr = terraform.BindModuleInputs(inputs, &profile, infrastructureExecutionRoleARN)
	}
	if prepareErr == nil {
		prepareErr = terraform.ValidateModule(request.WorkingDir, expectedVersion, inputs)
	}
	var stateBucket string
	if prepareErr == nil {
		content, err := os.ReadFile(request.BackendConfigPath)
		if err != nil {
			prepareErr = err
		} else {
			stateBucket, prepareErr = terraform.BackendBucketForProfile(content, &profile)
		}
	}
	var recovery *terraform.RecoveryObservation
	if prepareErr == nil && recoverySource != "" {
		var source platform.RecoverySource
		prepareErr = json.Unmarshal([]byte(recoverySource), &source)
		if prepareErr == nil {
			if operation == "Apply" && (planReportRef == "" || planReportDigest == "") {
				prepareErr = fmt.Errorf("recovery Apply requires the immutable approved Plan report")
			} else {
				recovery, prepareErr = configureRecovery(ctx, store, &request, &source, backendConfigDigest, stateBucket, artifacts.Ref{Key: planReportRef, Digest: planReportDigest})
			}
		}
	}
	inputContent, _ := json.Marshal(inputs)
	if prepareErr == nil {
		request.InputsPath = filepath.Join(os.TempDir(), "kpcp-inputs.tfvars.json")
		prepareErr = os.WriteFile(request.InputsPath, inputContent, 0600)
	}
	if prepareErr == nil {
		_, prepareErr = store.PutImmutable(ctx, artifactKey(artifactPrefix, "module-inputs.json"), inputContent)
	}
	if prepareErr != nil {
		terminal := terminalResult{RunUID: runUID, JobUID: jobUID, Operation: operation, StartedAt: startedAt, FinishedAt: time.Now().UTC(), ExecutionOutcome: "Failed", MutationClassification: "FailedPreMutation", Error: prepareErr.Error()}
		_ = persistTerminalResult(ctx, store, artifactPrefix, &terminal)
		emit(terminal)
		os.Exit(2)
	}
	if err := executor.VerifyTerraformVersion(ctx, expectedVersion, request.WorkingDir); err != nil {
		terminal := terminalResult{RunUID: runUID, JobUID: jobUID, Operation: operation, StartedAt: startedAt, FinishedAt: time.Now().UTC(), ExecutionOutcome: "Failed", MutationClassification: "FailedPreMutation", Error: err.Error()}
		_ = persistTerminalResult(ctx, store, artifactPrefix, &terminal)
		emit(terminal)
		os.Exit(2)
	}
	switch operation {
	case "Plan":
		result, err := executor.Plan(ctx, request)
		terminal := terminalResult{
			RunUID:            runUID,
			JobUID:            jobUID,
			StartedAt:         startedAt,
			FinishedAt:        time.Now().UTC(),
			Operation:         operation,
			TerraformExitCode: result.ExitCode,
			ExecutionOutcome:  string(result.Outcome),
			HasChanges:        result.HasChanges,
			ArtifactsReady:    result.ExitCode == 0 || result.ExitCode == 2,
		}
		if err != nil {
			terminal.Error = err.Error()
			terminal.ExecutionOutcome = string(terraform.PlanFailed)
		}
		terminal.MutationClassification = "NoMutation"
		terminal.Recovery = recovery
		if err == nil && store != nil {
			if uploadErr := uploadPlanArtifacts(ctx, store, artifactPrefix, request, sourceRoot, result, &terminal); uploadErr != nil {
				terminal.ArtifactsReady = false
				terminal.Error = uploadErr.Error()
			}
			if result.Outcome == terraform.PlanNoChange && terminal.ArtifactsReady && recovery == nil {
				terminal.EffectivePlanInputDigest = effectiveInputDigest(request, expectedVersion, terminal.SourceBundleDigest, terminal.BackendConfigDigest, terminal.PlanDigest)
				if uploadErr := uploadTargetDiscovery(ctx, store, artifactPrefix, request, discoveryEvidence{SourceClosureDigest: terminal.SourceBundleDigest, BackendSnapshotDigest: terminal.BackendConfigDigest, EffectivePlanInputDigest: terminal.EffectivePlanInputDigest}); uploadErr != nil {
					terminal.ArtifactsReady = false
					terminal.Error = uploadErr.Error()
				} else {
					terminal.TargetDiscoveryRef = artifactKey(artifactPrefix, "target-discovery.json")
					if ref, _, headErr := store.GetVerifiedByKey(ctx, terminal.TargetDiscoveryRef); headErr == nil {
						terminal.TargetDiscoveryDigest = ref.Digest
					}
				}
			}
		}
		terminal.EffectivePlanInputDigest = effectiveInputDigest(request, expectedVersion, terminal.SourceBundleDigest, terminal.BackendConfigDigest, terminal.PlanDigest)
		if result.PlanPath != "" {
			if _, statErr := os.Stat(result.PlanPath); statErr != nil {
				terminal.ArtifactsReady = false
			}
		}
		if persistErr := persistTerminalResult(ctx, store, artifactPrefix, &terminal); persistErr != nil {
			terminal.ArtifactsReady = false
			terminal.Error = persistErr.Error()
		}
		emit(terminal)
		if err != nil || !terminal.ArtifactsReady {
			os.Exit(1)
		}
	case "Apply":
		result, err := executor.Apply(ctx, request)
		outcome := "Succeeded"
		exitCode := 0
		if err != nil {
			exitCode = 1
			outcome = "Failed"
			if errors.Is(err, context.DeadlineExceeded) {
				outcome = "Indeterminate"
			}
		}
		terminal := terminalResult{
			RunUID: runUID, JobUID: jobUID, StartedAt: startedAt, FinishedAt: time.Now().UTC(),
			Operation:              operation,
			TerraformExitCode:      result.ExitCode,
			ExecutionOutcome:       outcome,
			ArtifactsReady:         result.Succeeded,
			Error:                  errorText(err),
			MutationClassification: "SucceededPostMutation",
			PlanRef:                planRef,
			PlanDigest:             planDigest,
			SourceBundleRef:        sourceBundleRef,
			SourceBundleDigest:     sourceBundleDigest,
			BackendConfigRef:       backendConfigRef,
			BackendConfigDigest:    backendConfigDigest,
		}
		if err != nil {
			terminal.MutationMayHaveOccurred = result.Invoked
			terminal.MutationClassification = "FailedPreMutation"
			if result.Invoked {
				terminal.MutationClassification = "FailedPostMutationPossible"
			}
			if result.Invoked && errors.Is(err, context.DeadlineExceeded) {
				terminal.MutationClassification = "Indeterminate"
			}
		}
		if result.Succeeded && store != nil {
			terminal.EffectivePlanInputDigest = effectiveInputDigest(request, expectedVersion, sourceBundleDigest, backendConfigDigest, planDigest)
			var discoveryErr error
			if recovery != nil {
				terminal.Recovery, discoveryErr = verifyRecoveryDestroyed(ctx, executor, request, store, recovery)
			} else if request.Destroy && targetDiscoveryRef != "" {
				discoveryErr = retainTargetDiscovery(ctx, store, targetDiscoveryRef, targetDiscoveryDigest)
				if discoveryErr == nil {
					terminal.TargetDiscoveryRef = targetDiscoveryRef
					terminal.TargetDiscoveryDigest = targetDiscoveryDigest
				}
			} else {
				discoveryErr = uploadTargetDiscovery(ctx, store, artifactPrefix, request, discoveryEvidence{SourceClosureDigest: sourceBundleDigest, BackendSnapshotDigest: backendConfigDigest, EffectivePlanInputDigest: terminal.EffectivePlanInputDigest})
				if discoveryErr == nil {
					terminal.TargetDiscoveryRef = artifactKey(artifactPrefix, "target-discovery.json")
					if ref, _, headErr := store.GetVerifiedByKey(ctx, terminal.TargetDiscoveryRef); headErr == nil {
						terminal.TargetDiscoveryDigest = ref.Digest
					}
				}
			}
			if discoveryErr != nil {
				terminal.MutationMayHaveOccurred = true
				terminal.ArtifactsReady = false
				terminal.Error = discoveryErr.Error()
			}
		}
		terminal.EffectivePlanInputDigest = effectiveInputDigest(request, expectedVersion, sourceBundleDigest, backendConfigDigest, planDigest)
		if persistErr := persistTerminalResult(ctx, store, artifactPrefix, &terminal); persistErr != nil {
			terminal.ArtifactsReady = false
			terminal.Error = persistErr.Error()
		}
		emit(terminal)
		if !terminal.ArtifactsReady {
			exitCode = 1
		}
		if exitCode != 0 {
			os.Exit(exitCode)
		}
	default:
		emit(terminalResult{Operation: operation, ExecutionOutcome: "Failed"})
		fmt.Fprintln(os.Stderr, "operation must be Plan or Apply")
		os.Exit(2)
	}
}

func resolveJobUID(ctx context.Context) (string, error) {
	config, err := rest.InClusterConfig()
	if err != nil {
		return "", fmt.Errorf("load in-cluster config for Job identity: %w", err)
	}
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return "", fmt.Errorf("create Kubernetes client for Job identity: %w", err)
	}
	podName := os.Getenv("PCP_POD_NAME")
	namespace := os.Getenv("PCP_POD_NAMESPACE")
	if podName == "" || namespace == "" {
		return "", fmt.Errorf("pod name and namespace are required for Job identity")
	}
	pod, err := clientset.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("read runner Pod for Job identity: %w", err)
	}
	for _, owner := range pod.OwnerReferences {
		if owner.Controller != nil && *owner.Controller && owner.Kind == "Job" && owner.UID != "" {
			return string(owner.UID), nil
		}
	}
	return "", fmt.Errorf("runner Pod has no controller-owned Job identity")
}

func effectiveInputDigest(request terraform.Request, expectedVersion, sourceBundleDigest, backendDigest, planDigest string) string {
	digest, err := terraform.Digest(struct {
		SourceBundleDigest string
		BackendDigest      string
		PlanDigest         string
		TerraformVersion   string
		WorkingDir         string
		Workspace          string
		Destroy            bool
		Inputs             string
	}{sourceBundleDigest, backendDigest, planDigest, expectedVersion, request.WorkingDir, request.Workspace, request.Destroy, os.Getenv("PCP_MODULE_INPUTS")})
	if err != nil {
		return ""
	}
	return digest
}

func buildArtifactStore(endpoint, region, bucket, kmsKeyID string) (*artifacts.Store, error) {
	if endpoint == "" || bucket == "" {
		return nil, fmt.Errorf("explicit emulator artifact store is required")
	}
	if region == "" || bucket == "" {
		return nil, fmt.Errorf("artifact region and bucket are required")
	}
	return artifacts.NewS3StoreWithKMS(endpoint, region, bucket, kmsKeyID)
}

func uploadPlanArtifacts(ctx context.Context, store *artifacts.Store, prefix string, request terraform.Request, sourceRoot string, result terraform.PlanResult, terminal *terminalResult) error {
	if _, err := os.Stat(result.PlanPath); err != nil {
		return fmt.Errorf("plan artifact is unavailable: %w", err)
	}
	planContent, err := os.ReadFile(result.PlanPath)
	if err != nil {
		return fmt.Errorf("read plan artifact: %w", err)
	}
	planRef, err := store.PutImmutable(ctx, artifactKey(prefix, "plan.binary"), planContent)
	if err != nil {
		return fmt.Errorf("upload plan artifact: %w", err)
	}
	terminal.PlanRef = planRef.Key
	terminal.PlanDigest = planRef.Digest
	report, visualization, err := buildPlanReport(ctx, request, result, planRef.Digest, path.Base(prefix))
	if err != nil {
		return err
	}
	report.Recovery = terminal.Recovery
	reportContent, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("marshal plan report: %w", err)
	}
	reportRef, err := store.PutImmutable(ctx, artifactKey(prefix, "plan-report.json"), reportContent)
	if err != nil {
		return fmt.Errorf("upload plan report: %w", err)
	}
	terminal.PlanReportRef = reportRef.Key
	terminal.PlanReportDigest = reportRef.Digest
	// Visualization is additive explanatory evidence only. Its absence must not
	// fail a Plan or change the exact saved-plan approval/apply contract.
	if len(visualization) > 0 {
		if _, visualizationErr := store.PutImmutable(ctx, artifactKey(prefix, "plan-visualization.json"), visualization); visualizationErr != nil {
			fmt.Fprintf(os.Stderr, "warning: optional plan visualization was not retained: %v\n", visualizationErr)
		}
	}
	if request.BackendConfigPath != "" {
		backendContent, err := os.ReadFile(request.BackendConfigPath)
		if err != nil {
			return fmt.Errorf("read backend snapshot: %w", err)
		}
		if err := terraform.ValidateBackendConfigContent(backendContent); err != nil {
			return fmt.Errorf("validate backend snapshot: %w", err)
		}
		backendRef, err := store.PutImmutable(ctx, artifactKey(prefix, "backend-config.hcl"), backendContent)
		if err != nil {
			return fmt.Errorf("upload backend snapshot: %w", err)
		}
		terminal.BackendConfigRef = backendRef.Key
		terminal.BackendConfigDigest = backendRef.Digest
	}
	if sourceRoot != "" {
		bundle, err := terraform.BuildSourceBundle(sourceRoot)
		if err != nil {
			return fmt.Errorf("build source bundle: %w", err)
		}
		bundleRef, err := store.PutImmutable(ctx, artifactKey(prefix, "source-bundle.tar.zst"), bundle.Content)
		if err != nil {
			return fmt.Errorf("upload source bundle: %w", err)
		}
		terminal.SourceBundleRef = bundleRef.Key
		terminal.SourceBundleDigest = bundleRef.Digest
	}
	return nil
}

type discoveryEvidence struct {
	SourceClosureDigest      string
	BackendSnapshotDigest    string
	EffectivePlanInputDigest string
}

func uploadTargetDiscovery(ctx context.Context, store *artifacts.Store, prefix string, request terraform.Request, evidence discoveryEvidence) error {
	if store == nil {
		return fmt.Errorf("target discovery requires artifact store")
	}
	command, err := (terraform.OSCommandRunner{Binary: "terraform"}).Run(ctx, request.WorkingDir, "output", "-json")
	if err != nil {
		return fmt.Errorf("terraform output discovery: %w", err)
	}
	if command.ExitCode != 0 {
		return fmt.Errorf("terraform output discovery failed: %s", command.Stderr)
	}
	sanitized, err := sanitizeTargetDiscovery([]byte(command.Stdout))
	if err != nil {
		return err
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(sanitized, &values); err != nil {
		return fmt.Errorf("decode sanitized target discovery: %w", err)
	}
	for key, value := range map[string]string{
		"sourceClosureDigest": evidence.SourceClosureDigest, "backendSnapshotDigest": evidence.BackendSnapshotDigest, "effectivePlanInputDigest": evidence.EffectivePlanInputDigest,
	} {
		if value == "" {
			return fmt.Errorf("target discovery evidence %s is required", key)
		}
		encoded, marshalErr := json.Marshal(value)
		if marshalErr != nil {
			return marshalErr
		}
		values[key] = encoded
	}
	sanitized, err = json.Marshal(values)
	if err != nil {
		return fmt.Errorf("marshal target discovery evidence: %w", err)
	}
	if _, err := store.PutImmutable(ctx, artifactKey(prefix, "target-discovery.json"), sanitized); err != nil {
		return fmt.Errorf("upload target discovery: %w", err)
	}
	return nil
}

func retainTargetDiscovery(ctx context.Context, store *artifacts.Store, ref, digest string) error {
	if ref == "" || digest == "" {
		return fmt.Errorf("retained target discovery ref and digest are required")
	}
	if _, err := store.GetVerified(ctx, artifacts.Ref{Key: ref, Digest: digest}); err != nil {
		return fmt.Errorf("verify retained target discovery: %w", err)
	}
	return nil
}

func sanitizeTargetDiscovery(content []byte) ([]byte, error) {
	var values map[string]json.RawMessage
	if err := json.Unmarshal(content, &values); err != nil {
		return nil, fmt.Errorf("decode terraform target discovery output: %w", err)
	}
	allowed := map[string]struct{}{"provider": {}, "accountId": {}, "region": {}, "clusterArn": {}, "clusterName": {}, "incarnationId": {}, "endpoint": {}, "caCertificateData": {}, "caCertificateDigest": {}, "authMode": {}, "kubeContext": {}, "sourceClosureDigest": {}, "backendSnapshotDigest": {}, "effectivePlanInputDigest": {}}
	result := map[string]json.RawMessage{}
	for key, value := range values {
		if _, ok := allowed[key]; ok {
			result[key] = value
			continue
		}
		var wrapper struct {
			Value json.RawMessage `json:"value"`
		}
		if json.Unmarshal(value, &wrapper) == nil && len(wrapper.Value) > 0 {
			var nested map[string]json.RawMessage
			if json.Unmarshal(wrapper.Value, &nested) == nil {
				for nestedKey, nestedValue := range nested {
					if _, ok := allowed[nestedKey]; ok {
						result[nestedKey] = nestedValue
					}
				}
			}
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("terraform output does not contain an allowlisted target discovery object")
	}
	return json.Marshal(result)
}

type planReport struct {
	terraform.RecoveryPlanReport
	Outcome         string         `json:"outcome"`
	HasChanges      bool           `json:"hasChanges"`
	ResourceActions map[string]int `json:"resourceActions,omitempty"`
	GeneratedAt     time.Time      `json:"generatedAt"`
}

func buildPlanReport(ctx context.Context, request terraform.Request, result terraform.PlanResult, planDigest, runUID string) (planReport, []byte, error) {
	show := terraform.OSCommandRunner{Binary: "terraform"}
	command, err := show.Run(ctx, request.WorkingDir, "show", "-json", request.PlanPath)
	if err != nil {
		return planReport{}, nil, fmt.Errorf("terraform show plan report: %w", err)
	}
	if command.ExitCode != 0 {
		return planReport{}, nil, fmt.Errorf("terraform show plan report failed: %s", command.Stderr)
	}
	var payload struct {
		ResourceChanges []struct {
			Change struct {
				Actions []string `json:"actions"`
			} `json:"change"`
		} `json:"resource_changes"`
	}
	if err := json.Unmarshal([]byte(command.Stdout), &payload); err != nil {
		return planReport{}, nil, fmt.Errorf("parse terraform show plan report: %w", err)
	}
	actions := map[string]int{}
	for _, resource := range payload.ResourceChanges {
		for _, action := range resource.Change.Actions {
			actions[action]++
		}
	}
	report := planReport{RecoveryPlanReport: terraform.RecoveryPlanReport{PlanDigest: planDigest, State: result.State, RecoverableBuckets: terraform.RecoverableBuckets([]byte(command.Stdout))}, Outcome: string(result.Outcome), HasChanges: result.HasChanges, ResourceActions: actions, GeneratedAt: time.Now().UTC()}
	var visualization []byte
	if view, viewErr := planview.Parse([]byte(command.Stdout), runUID, planDigest); viewErr == nil {
		visualization, _ = json.Marshal(view)
	}
	return report, visualization, nil
}

func persistTerminalResult(ctx context.Context, store *artifacts.Store, prefix string, result *terminalResult) error {
	if store == nil || result == nil {
		return nil
	}
	result.TerminalResultRef = artifactKey(prefix, "terminal-result.json")
	content, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = store.PutImmutable(ctx, result.TerminalResultRef, content)
	return err
}

func artifactKey(prefix, name string) string {
	return path.Join(prefix, name)
}

func prepareArtifacts(ctx context.Context, store *artifacts.Store, request terraform.Request, sourceRoot, sourceBundleRef, sourceBundleDigest, planRef, planDigest, backendConfigRef, backendConfigDigest string) error {
	if sourceBundleRef != "" || planRef != "" || backendConfigRef != "" {
		if store == nil {
			return fmt.Errorf("artifact store is required to restore immutable artifacts")
		}
	}
	if sourceBundleRef != "" {
		if sourceRoot == "" || sourceBundleDigest == "" {
			return fmt.Errorf("source root and source bundle digest are required")
		}
		if err := os.MkdirAll(sourceRoot, 0o755); err != nil {
			return fmt.Errorf("create source root: %w", err)
		}
		content, err := store.GetVerified(ctx, artifacts.Ref{Key: sourceBundleRef, Digest: sourceBundleDigest})
		if err != nil {
			return fmt.Errorf("download source bundle: %w", err)
		}
		if _, err := terraform.RestoreSourceBundle(content, sourceRoot); err != nil {
			return fmt.Errorf("restore source bundle: %w", err)
		}
	}
	if planRef != "" {
		if planDigest == "" {
			return fmt.Errorf("plan digest is required")
		}
		content, err := store.GetVerified(ctx, artifacts.Ref{Key: planRef, Digest: planDigest})
		if err != nil {
			return fmt.Errorf("download saved plan: %w", err)
		}
		if err := writeImmutableFile(request.PlanPath, content); err != nil {
			return fmt.Errorf("restore saved plan: %w", err)
		}
	}
	if backendConfigRef != "" {
		if request.BackendConfigPath == "" || backendConfigDigest == "" {
			return fmt.Errorf("backend config path and digest are required")
		}
		content, err := store.GetVerified(ctx, artifacts.Ref{Key: backendConfigRef, Digest: backendConfigDigest})
		if err != nil {
			return fmt.Errorf("download backend snapshot: %w", err)
		}
		if err := writeImmutableFile(request.BackendConfigPath, content); err != nil {
			return fmt.Errorf("restore backend snapshot: %w", err)
		}
	}
	return nil
}

func writeImmutableFile(filePath string, content []byte) error {
	if existing, err := os.ReadFile(filePath); err == nil {
		actual, digestErr := terraform.Digest(existing)
		if digestErr != nil {
			return digestErr
		}
		expected, digestErr := terraform.Digest(content)
		if digestErr != nil {
			return digestErr
		}
		if actual != expected {
			return fmt.Errorf("refusing to overwrite existing file %q", filePath)
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(path.Dir(filePath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filePath, content, 0o600)
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func emit(result terminalResult) {
	encoded, err := json.Marshal(result)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	fmt.Println(string(encoded))
}
