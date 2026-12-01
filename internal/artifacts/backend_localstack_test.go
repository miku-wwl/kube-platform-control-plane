package artifacts

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/miku-wwl/kube-platform-control-plane/internal/testinfra"
)

func verifyTerraformLock(t *testing.T, ctx context.Context, store *Store, endpoint string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("main.tf", "terraform {\n  backend \"s3\" {}\n}\noutput \"test_workspace\" { value = terraform.workspace }\n")
	write("terraform.rc", "disable_checkpoint = true\n")
	key := "lock-contract/state.tfstate"
	write("backend.hcl", fmt.Sprintf("bucket = %q\nkey = %q\nregion = \"us-east-1\"\n"+
		"use_lockfile = true\nuse_path_style = true\nskip_credentials_validation = true\nskip_region_validation = true\n"+
		"skip_requesting_account_id = true\nskip_metadata_api_check = true\nendpoints = { s3 = %q, sts = %q }\n",
		store.bucket, key, endpoint, endpoint))
	run := func(args ...string) (string, error) {
		t.Helper()
		cmd := testinfra.TerraformCommand(ctx, dir, filepath.Join(dir, "terraform.rc"), args...)
		cmd.Env = append(cmd.Env, "AWS_ACCESS_KEY_ID=000000000000", "AWS_SECRET_ACCESS_KEY=test")
		output, err := cmd.CombinedOutput()
		return string(output), err
	}
	check := func(args ...string) {
		t.Helper()
		output, err := run(args...)
		if err != nil {
			t.Fatalf("terraform %v: %v\n%s", args, err, output)
		}
	}
	check("init", "-input=false", "-no-color", "-backend-config=backend.hcl")
	lock := key + ".tflock"
	if _, err := store.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(store.bucket), Key: aws.String(lock), IfNoneMatch: aws.String("*"),
		Body: strings.NewReader(`{"ID":"kpcp-contract","Operation":"OperationTypeApply","Who":"test fixture","Created":"2026-01-01T00:00:00Z"}`),
	}); err != nil {
		t.Fatal(err)
	}
	args := []string{"plan", "-input=false", "-no-color", "-lock-timeout=1s"}
	if output, err := run(args...); err == nil || !strings.Contains(output, "Error acquiring the state lock") || !strings.Contains(output, "kpcp-contract") {
		t.Fatalf("Terraform must be blocked by the existing native S3 lock: %v\n%s", err, output)
	}
	check("workspace", "new", "independent")
	check(args...)
	check("workspace", "select", "default")
	if _, err := store.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(store.bucket), Key: aws.String(lock)}); err != nil {
		t.Fatal(err)
	}
	check(args...)
	t.Log("Terraform refused the occupied native S3 lock, planned a separate workspace, then planned the original workspace after lock release")
}
