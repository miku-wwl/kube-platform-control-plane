package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	platform "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	"github.com/miku-wwl/kube-platform-control-plane/internal/artifacts"
	"github.com/miku-wwl/kube-platform-control-plane/internal/terraform"
)

func TestRecoveryExcludesBackendBucketAndRequiresDirectIdentity(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "000000000000")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_SESSION_TOKEN", "")
	const report = `{"planDigest":"sha256:saved","recoverableBuckets":["owned-state"]}`
	source := &platform.RecoverySource{RunUID: "original-run", JobUID: "original-job", PlanUID: "original-plan", ReportDigest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(report)))}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/artifacts/runs/original-plan/plan-report.json" {
			t.Errorf("unexpected recovery request: %s %s", request.Method, request.URL.Path)
			http.NotFound(writer, request)
			return
		}
		fmt.Fprint(writer, report)
	}))
	defer server.Close()
	store, err := artifacts.NewS3StoreWithKMS(server.URL, "us-east-1", "artifacts", "")
	if err != nil {
		t.Fatal(err)
	}
	request := &terraform.Request{Workspace: "owned-workspace", Destroy: true}
	for _, scenario := range []struct {
		name, bucket, role, expected string
	}{
		{name: "backend bucket", bucket: "owned-state", expected: "backend bucket is outside"},
		{name: "role", bucket: "other-state", role: "delegated", expected: "direct emulator identity"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			request.InfrastructureExecutionRoleARN = scenario.role
			_, err := configureRecovery(context.Background(), store, request, source, "sha256:backend", scenario.bucket, artifacts.Ref{})
			if err == nil || !strings.Contains(err.Error(), scenario.expected) || request.CheckState != nil {
				t.Fatalf("recovery accepted unsafe scope or identity: %v", err)
			}
		})
	}
}

func TestSanitizeTargetDiscoveryAllowlist(t *testing.T) {
	content, err := sanitizeTargetDiscovery([]byte(`{"target_discovery":{"value":{"provider":"kind","accountId":"local","region":"local","clusterName":"kind-target","incarnationId":"kind-target","endpoint":"kubeconfig:kind-target","authMode":"kind-context","kubeContext":"kind-target","caCertificateData":"must-be-preserved-for-aws","sourceClosureDigest":"sha256:source","backendSnapshotDigest":"sha256:backend","effectivePlanInputDigest":"sha256:input","secret":"must-not-survive"}}}`))
	if err != nil {
		t.Fatalf("sanitizeTargetDiscovery() error = %v", err)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(content, &values); err != nil {
		t.Fatalf("decode sanitized output: %v", err)
	}
	if _, ok := values["secret"]; ok {
		t.Fatal("sanitized discovery retained a non-allowlisted field")
	}
	if string(values["provider"]) != `"kind"` {
		t.Fatalf("provider = %s, want kind", values["provider"])
	}
	if string(values["caCertificateData"]) != `"must-be-preserved-for-aws"` {
		t.Fatalf("caCertificateData = %s, want preserved value", values["caCertificateData"])
	}
}

func TestSanitizeTargetDiscoveryRejectsEmptyOutput(t *testing.T) {
	if _, err := sanitizeTargetDiscovery([]byte(`{"bucket_name":{"value":"not-a-target"}}`)); err == nil {
		t.Fatal("sanitizeTargetDiscovery accepted output without target fields")
	}
}
