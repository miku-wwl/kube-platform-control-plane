package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

type labConfig struct {
	Kubeconfig, Context, SecondContext string
	HostEndpoint, PodEndpoint          string
	SmokeNamespace, SmokeClass         string
}

func admittedLab(t *testing.T) labConfig {
	t.Helper()
	requireMutationStage(t)
	var cfg labConfig
	if err := readJSON(os.Getenv("KPCP_E2E_CONFIG"), &cfg); err != nil {
		t.Fatalf("read the Guard-admitted fixture: %v", err)
	}
	if !filepath.IsAbs(cfg.Kubeconfig) || cfg.Context != os.Getenv("KPCP_INFRA_KUBE_CONTEXT") ||
		cfg.Context != "kind-"+os.Getenv("KPCP_INFRA_CLUSTER") {
		t.Fatal("the fixture must use the admitted management kubeconfig and context")
	}
	return cfg
}

func (cfg labConfig) targetContext(t *testing.T) string {
	t.Helper()
	second := os.Getenv("KPCP_INFRA_SECOND_CLUSTER")
	if second == "" || cfg.SecondContext != "kind-"+second || cfg.SecondContext == cfg.Context {
		t.Fatal("the test requires a separate Guard-admitted target context")
	}
	return cfg.SecondContext
}

func (cfg labConfig) kubeREST(t *testing.T, kubeContext string) *rest.Config {
	t.Helper()
	rules := &clientcmd.ClientConfigLoadingRules{ExplicitPath: cfg.Kubeconfig}
	config, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{
		CurrentContext: kubeContext,
	}).ClientConfig()
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func readJSON(path string, into any) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(content, into)
}

func requireMutationStage(t *testing.T) {
	t.Helper()
	if err := checkMutationStage(); err != nil {
		t.Fatal(err)
	}
}

func checkMutationStage() error {
	run, nonce := os.Getenv("KPCP_INFRA_RUN_ID"), os.Getenv("KPCP_INFRA_STAGE_NONCE")
	directory := os.Getenv("KPCP_INFRA_RUN_DIRECTORY")
	leasePath, phasePath, stopPath := os.Getenv("KPCP_INFRA_LEASE"), os.Getenv("KPCP_INFRA_PHASE_FILE"), os.Getenv("KPCP_INFRA_STOP_FILE")
	var lease struct {
		RunID, RunDirectory, StageNonce, StagePhaseFile, StopFile, Phase string
		Clusters                                                         []string
	}
	var phase struct {
		RunID, Nonce, State string
	}
	primary, secondary := os.Getenv("KPCP_INFRA_CLUSTER"), os.Getenv("KPCP_INFRA_SECOND_CLUSTER")
	if run == "" || nonce == "" || primary == "" || !filepath.IsAbs(leasePath) || !filepath.IsAbs(directory) ||
		phasePath != filepath.Join(directory, nonce+".phase.json") || stopPath != filepath.Join(directory, "stop.json") ||
		readJSON(leasePath, &lease) != nil || readJSON(phasePath, &phase) != nil ||
		lease.RunID != run || lease.RunDirectory != directory || lease.StageNonce != nonce ||
		lease.StagePhaseFile != phasePath || lease.StopFile != stopPath || lease.Phase != "run" ||
		!slices.Contains(lease.Clusters, primary) || (secondary != "" && !slices.Contains(lease.Clusters, secondary)) ||
		phase.RunID != run || phase.Nonce != nonce || phase.State != "mutation" {
		return fmt.Errorf("the test requires an active external Guard mutation stage for the fixture")
	}
	if _, err := os.Stat(stopPath); !os.IsNotExist(err) {
		return fmt.Errorf("the Guard stop signal is present or cannot be checked")
	}
	return nil
}
