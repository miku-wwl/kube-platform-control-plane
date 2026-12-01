package e2e

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
)

// Finish observing the in-flight execution. A Guard stop closes admission for
// the next test-owned mutation and leaves the current evidence intact.
func requireGuardedTestBoundary(t *testing.T) {
	t.Helper()
	file := os.Getenv("KPCP_INFRA_STOP_FILE")
	if file == "" {
		return
	}
	body, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		t.Fatalf("read Infrastructure Guard stop signal: %v", err)
	}
	var signal struct {
		RunID string `json:"runId"`
		Level string `json:"level"`
	}
	if err := json.Unmarshal(body, &signal); err != nil || signal.RunID == "" ||
		signal.RunID != os.Getenv("KPCP_INFRA_RUN_ID") || (signal.Level != "STOP" && signal.Level != "EMERGENCY") {
		t.Fatal("Infrastructure Guard stop signal does not match the admitted run")
	}
	t.Skipf("Infrastructure Guard %s at the next test mutation boundary", signal.Level)
}
