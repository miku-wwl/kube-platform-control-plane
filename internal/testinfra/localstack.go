// Package testinfra manages disposable Terraform-owned integration fixtures.
package testinfra

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// TerraformCommand excludes ambient Terraform and AWS configuration in opt-in fixtures.
func TerraformCommand(ctx context.Context, work, config string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "terraform", args...)
	cmd.Dir = work
	for _, pair := range os.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		key = strings.ToUpper(key)
		if strings.HasPrefix(key, "AWS_") || strings.HasPrefix(key, "TF_") ||
			key == "TEMP" || key == "TMP" || key == "TMPDIR" {
			continue
		}
		cmd.Env = append(cmd.Env, pair)
	}
	cmd.Env = append(cmd.Env, "TF_CLI_CONFIG_FILE="+config, "TF_IN_AUTOMATION=1", "AWS_EC2_METADATA_DISABLED=true",
		"TEMP="+work, "TMP="+work, "TMPDIR="+work)
	return cmd
}

// Bootstrap creates fresh test buckets. Its local Terraform state survives
// failed runs, so the owner can inspect and resume cleanup.
func Bootstrap(t testing.TB, ctx context.Context, s3Client *s3.Client, module, endpoint, artifactBucket, stateBucket string) func() {
	t.Helper()
	route, err := url.Parse(endpoint)
	if err != nil || route.Scheme != "http" || (route.Hostname() != "127.0.0.1" && route.Hostname() != "localhost") ||
		route.Port() == "" || route.Path != "" || route.User != nil || route.RawQuery != "" || route.Fragment != "" {
		t.Fatal("test storage requires an explicit HTTP loopback LocalStack endpoint")
	}
	buckets := []string{artifactBucket}
	if stateBucket != "" {
		buckets = append(buckets, stateBucket)
	}
	for _, bucket := range buckets {
		_, err := s3Client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)})
		var status interface{ HTTPStatusCode() int }
		if !errors.As(err, &status) || status.HTTPStatusCode() != 404 {
			t.Fatalf("refusing to provision test bucket %q without a confirmed 404: %v", bucket, err)
		}
	}
	root := os.Getenv("KPCP_TEST_STORAGE_DIR")
	if root != "" {
		if !filepath.IsAbs(root) {
			t.Fatal("KPCP_TEST_STORAGE_DIR must be absolute")
		}
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
	}
	work, err := os.MkdirTemp(root, artifactBucket+"-bootstrap-")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"main.tf", ".terraform.lock.hcl"} {
		data, err := os.ReadFile(filepath.Join(module, file))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, file), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	config := filepath.Join(work, "terraform.rc")
	cliConfig := "disable_checkpoint = true\n"
	if mirror := os.Getenv("KPCP_TEST_PROVIDER_MIRROR"); mirror != "" {
		info, err := os.Stat(mirror)
		if !filepath.IsAbs(mirror) || err != nil || !info.IsDir() {
			t.Fatal("KPCP_TEST_PROVIDER_MIRROR must name an absolute local provider directory")
		}
		cliConfig += fmt.Sprintf("provider_installation {\n  filesystem_mirror {\n    path = %q\n  }\n}\n", filepath.ToSlash(mirror))
	} else if os.Getenv("KPCP_INFRA_RUN_ID") != "" {
		t.Fatal("a guarded fixture requires an offline Terraform provider mirror")
	}
	if err := os.WriteFile(config, []byte(cliConfig), 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("local bootstrap state retained at %s", work)
	run := func(ctx context.Context, args ...string) error {
		cmd := TerraformCommand(ctx, work, config, args...)
		cmd.Env = append(cmd.Env, "TF_VAR_endpoint="+endpoint, "TF_VAR_artifact_bucket="+artifactBucket,
			"TF_VAR_state_bucket="+stateBucket)
		output, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("Terraform %s: %w\n%s", args[0], err, output)
		}
		t.Logf("Terraform %s completed for %v", args[0], buckets)
		return nil
	}
	if err := run(ctx, "init", "-input=false", "-lockfile=readonly", "-no-color"); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, "apply", "-input=false", "-auto-approve", "-no-color"); err != nil {
		t.Fatal(err)
	}
	return func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		for _, bucket := range buckets {
			list := s3.NewListObjectsV2Paginator(s3Client, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
			for list.HasMorePages() {
				page, err := list.NextPage(cleanup)
				if err != nil {
					t.Errorf("list owned test objects for cleanup: %v", err)
					return
				}
				for _, object := range page.Contents {
					if _, err := s3Client.DeleteObject(cleanup, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: object.Key}); err != nil {
						t.Errorf("delete owned test object: %v", err)
						return
					}
				}
			}
		}
		if err := run(cleanup, "destroy", "-input=false", "-auto-approve", "-no-color"); err != nil {
			t.Error(err)
			return
		}
		// Keep the state and contract. Discard only the provider cache created in this private fixture.
		if err := os.RemoveAll(filepath.Join(work, ".terraform")); err != nil {
			t.Errorf("remove test-owned provider cache: %v", err)
		}
	}
}
