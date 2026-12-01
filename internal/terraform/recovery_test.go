package terraform

import (
	"context"
	"fmt"
	"testing"
)

func TestRecoveryObservationRejectsInvalidStateAndUntrackedBuckets(t *testing.T) {
	baseline := StateStamp{Lineage: "lineage", Serial: 5, Digest: "sha256:old"}
	buckets := []string{"owned-bucket"}
	current := ObservedState{Stamp: StateStamp{Lineage: "lineage", Serial: 6, Digest: "sha256:new"}, TrackedBuckets: buckets}
	present := func(context.Context, string) (bool, error) { return true, nil }
	if observed, err := ObserveRecoverableBuckets(context.Background(), current, baseline, buckets, present); err != nil || len(observed) != 1 || !observed[0].Exists || !observed[0].Tracked {
		t.Fatalf("current tracked bucket was rejected: %+v, %v", observed, err)
	}
	for name, mutate := range map[string]func(*ObservedState){
		"lineage":           func(state *ObservedState) { state.Stamp.Lineage = "different" },
		"rolled back":       func(state *ObservedState) { state.Stamp.Serial = 4 },
		"same serial drift": func(state *ObservedState) { state.Stamp.Serial = 5 },
		"unsupported type":  func(state *ObservedState) { state.Unsupported = true },
		"cloud orphan":      func(state *ObservedState) { state.TrackedBuckets = nil },
		"unrelated state":   func(state *ObservedState) { state.TrackedBuckets = []string{"other-bucket"} },
	} {
		t.Run(name, func(t *testing.T) {
			state := current
			mutate(&state)
			if _, err := ObserveRecoverableBuckets(context.Background(), state, baseline, buckets, present); err == nil {
				t.Fatal("unsafe observation accepted")
			}
		})
	}
	if _, err := ObserveRecoverableBuckets(context.Background(), current, baseline, buckets,
		func(context.Context, string) (bool, error) { return false, fmt.Errorf("denied") }); err == nil {
		t.Fatal("failed bucket observation treated as absence")
	}
}
