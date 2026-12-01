package terraform

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// StateStamp identifies the backend state without persisting sensitive state
// contents in reports. The workspace and backend digest are bound by the Run.
type StateStamp struct {
	Lineage string `json:"lineage"`
	Serial  uint64 `json:"serial"`
	Digest  string `json:"digest"`
}

type ObservedState struct {
	Stamp          StateStamp
	TrackedBuckets []string
	Unsupported    bool
}

type BucketObservation struct {
	Name    string `json:"name"`
	Tracked bool   `json:"tracked"`
	Exists  bool   `json:"exists"`
}

type RecoveryObservation struct {
	RunUID    string              `json:"runUID"`
	JobUID    string              `json:"jobUID"`
	Workspace string              `json:"workspace"`
	Backend   string              `json:"backendDigest"`
	State     StateStamp          `json:"state"`
	Buckets   []BucketObservation `json:"buckets"`
}

type RecoveryPlanReport struct {
	PlanDigest         string               `json:"planDigest"`
	State              StateStamp           `json:"state"`
	RecoverableBuckets []string             `json:"recoverableBuckets,omitempty"`
	Recovery           *RecoveryObservation `json:"recovery,omitempty"`
}

var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)

func (e Executor) ReadState(ctx context.Context, dir string) (ObservedState, error) {
	result, err := e.run(ctx, dir, "state", "pull")
	if err != nil || result.ExitCode != 0 {
		return ObservedState{}, fmt.Errorf("could not read the selected Terraform backend state")
	}
	raw := strings.TrimSpace(result.Stdout)
	if raw == "" {
		return ObservedState{}, nil
	}
	var state struct {
		Version   uint   `json:"version"`
		Lineage   string `json:"lineage"`
		Serial    uint64 `json:"serial"`
		Resources []struct {
			Mode      string `json:"mode"`
			Type      string `json:"type"`
			Provider  string `json:"provider"`
			Instances []struct {
				Attributes struct {
					ID string `json:"id"`
				} `json:"attributes"`
			} `json:"instances"`
		} `json:"resources"`
	}
	if err := json.Unmarshal([]byte(raw), &state); err != nil || state.Version != 4 || state.Lineage == "" {
		return ObservedState{}, fmt.Errorf("Terraform backend state has no supported lineage")
	}
	observed := ObservedState{Stamp: StateStamp{Lineage: state.Lineage, Serial: state.Serial, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(raw)))}}
	for _, resource := range state.Resources {
		if resource.Mode == "data" {
			continue
		}
		if resource.Mode != "managed" || resource.Type != "aws_s3_bucket" || resource.Provider != `provider["registry.terraform.io/hashicorp/aws"]` {
			observed.Unsupported = true
			continue
		}
		for _, instance := range resource.Instances {
			if !bucketName.MatchString(instance.Attributes.ID) {
				observed.Unsupported = true
				continue
			}
			observed.TrackedBuckets = append(observed.TrackedBuckets, instance.Attributes.ID)
		}
	}
	return observed, nil
}

// RecoverableBuckets derives the scope from the original saved Plan. A missing
// concrete name or an unfamiliar managed resource makes that Plan ineligible.
func RecoverableBuckets(planJSON []byte) []string {
	type bucket struct {
		Name string `json:"bucket"`
	}
	var plan struct {
		ResourceChanges []struct {
			Mode     string `json:"mode"`
			Type     string `json:"type"`
			Provider string `json:"provider_name"`
			Change   struct {
				Before *bucket `json:"before"`
				After  *bucket `json:"after"`
			} `json:"change"`
		} `json:"resource_changes"`
	}
	if json.Unmarshal(planJSON, &plan) != nil {
		return nil
	}
	var names []string
	for _, resource := range plan.ResourceChanges {
		if resource.Mode == "data" {
			continue
		}
		if resource.Mode != "managed" || resource.Type != "aws_s3_bucket" || resource.Provider != "registry.terraform.io/hashicorp/aws" ||
			(resource.Change.Before == nil && resource.Change.After == nil) {
			return nil
		}
		for _, side := range []*bucket{resource.Change.Before, resource.Change.After} {
			if side == nil {
				continue
			}
			if !bucketName.MatchString(side.Name) {
				return nil
			}
			names = append(names, side.Name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func ObserveRecoverableBuckets(ctx context.Context, current ObservedState, baseline StateStamp, names []string, exists func(context.Context, string) (bool, error)) ([]BucketObservation, error) {
	if baseline.Lineage == "" || baseline.Digest == "" || current.Stamp.Lineage != baseline.Lineage ||
		current.Stamp.Serial < baseline.Serial || (current.Stamp.Serial == baseline.Serial && current.Stamp.Digest != baseline.Digest) {
		return nil, fmt.Errorf("backend state lineage, serial or digest is inconsistent with the approved source")
	}
	if current.Unsupported || len(names) == 0 {
		return nil, fmt.Errorf("recovery has no complete supported resource inventory")
	}
	for _, name := range current.TrackedBuckets {
		if !slices.Contains(names, name) {
			return nil, fmt.Errorf("backend state tracks a resource outside the recovery scope")
		}
	}
	observed := make([]BucketObservation, 0, len(names))
	for _, name := range names {
		if !bucketName.MatchString(name) {
			return nil, fmt.Errorf("invalid bucket identity in recovery scope")
		}
		present, err := exists(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("read recovery bucket identity: %w", err)
		}
		tracked := slices.Contains(current.TrackedBuckets, name)
		if present && !tracked {
			return nil, fmt.Errorf("a recovery bucket exists outside Terraform state")
		}
		observed = append(observed, BucketObservation{Name: name, Tracked: tracked, Exists: present})
	}
	return observed, nil
}
