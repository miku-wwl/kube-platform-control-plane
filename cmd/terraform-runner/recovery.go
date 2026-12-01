package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"reflect"
	"slices"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	"github.com/miku-wwl/kube-platform-control-plane/internal/artifacts"
	"github.com/miku-wwl/kube-platform-control-plane/internal/terraform"
)

func configureRecovery(ctx context.Context, store *artifacts.Store, request *terraform.Request, source *platform.RecoverySource, backendDigest, stateBucket string, approvedReport artifacts.Ref) (*terraform.RecoveryObservation, error) {
	if source == nil || !request.Destroy || source.RunUID == "" || source.JobUID == "" || source.PlanUID == "" || source.ReportDigest == "" || backendDigest == "" || stateBucket == "" {
		return nil, fmt.Errorf("complete recovery source, retained backend and Destroy mode are required")
	}
	if request.InfrastructureExecutionRoleARN != "" {
		return nil, fmt.Errorf("recovery requires the direct emulator identity used for S3 observation")
	}
	original := artifacts.Ref{Key: path.Join("runs", source.PlanUID, "plan-report.json"), Digest: source.ReportDigest}
	var baseline terraform.RecoveryPlanReport
	if err := readRecoveryReport(ctx, store, original, &baseline); err != nil {
		return nil, err
	}
	if slices.Contains(baseline.RecoverableBuckets, stateBucket) {
		return nil, fmt.Errorf("the Terraform backend bucket is outside the recovery scope")
	}
	var approved terraform.RecoveryPlanReport
	if approvedReport.Key != "" {
		if err := readRecoveryReport(ctx, store, approvedReport, &approved); err != nil {
			return nil, err
		}
		if approved.Recovery == nil {
			return nil, fmt.Errorf("approved Plan has no recovery observation")
		}
	}
	observation := &terraform.RecoveryObservation{RunUID: source.RunUID, JobUID: source.JobUID, Workspace: request.Workspace, Backend: backendDigest}
	request.CheckState = func(ctx context.Context, state terraform.ObservedState) error {
		buckets, err := terraform.ObserveRecoverableBuckets(ctx, state, baseline.State, baseline.RecoverableBuckets, store.BucketExists)
		if err != nil {
			return err
		}
		current := terraform.RecoveryObservation{RunUID: source.RunUID, JobUID: source.JobUID, Workspace: request.Workspace, Backend: backendDigest, State: state.Stamp, Buckets: buckets}
		if approved.Recovery != nil && !reflect.DeepEqual(approved.Recovery, &current) {
			return fmt.Errorf("fresh backend or cloud observation differs from the approved recovery Plan")
		}
		if observation.State.Lineage != "" && !reflect.DeepEqual(observation, &current) {
			return fmt.Errorf("backend or cloud observation changed during planning")
		}
		*observation = current
		return nil
	}
	return observation, nil
}

func readRecoveryReport(ctx context.Context, store *artifacts.Store, ref artifacts.Ref, report *terraform.RecoveryPlanReport) error {
	content, err := store.GetVerified(ctx, ref)
	if err != nil {
		return fmt.Errorf("read recovery Plan report: %w", err)
	}
	if err := json.Unmarshal(content, report); err != nil || report.PlanDigest == "" {
		return fmt.Errorf("invalid recovery Plan report")
	}
	return nil
}

func verifyRecoveryDestroyed(ctx context.Context, executor terraform.Executor, request terraform.Request, store *artifacts.Store, approved *terraform.RecoveryObservation) (*terraform.RecoveryObservation, error) {
	state, err := executor.ReadState(ctx, request.WorkingDir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(approved.Buckets))
	for _, bucket := range approved.Buckets {
		names = append(names, bucket.Name)
	}
	buckets, err := terraform.ObserveRecoverableBuckets(ctx, state, approved.State, names, store.BucketExists)
	if err != nil {
		return nil, err
	}
	for _, bucket := range buckets {
		if bucket.Tracked || bucket.Exists {
			return nil, fmt.Errorf("recovery Destroy left a tracked or existing bucket")
		}
	}
	result := *approved
	result.State = state.Stamp
	result.Buckets = buckets
	return &result, nil
}
