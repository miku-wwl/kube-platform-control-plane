package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	platformv1alpha1 "github.com/miku-wwl/kube-platform-control-plane/api/v1alpha1"
	"github.com/miku-wwl/kube-platform-control-plane/internal/console"
)

func main() {
	probe := flag.String("probe", "", "check the running Console: live or ready")
	flag.Parse()
	if *probe != "" {
		if err := checkProbe(*probe); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		logger.Error("register core Kubernetes API", "error", err)
		os.Exit(1)
	}
	if err := platformv1alpha1.AddToScheme(scheme); err != nil {
		logger.Error("register platform API", "error", err)
		os.Exit(1)
	}

	config, err := ctrl.GetConfig()
	if err != nil {
		logger.Error("load management Kubernetes configuration")
		os.Exit(1)
	}
	config.Timeout = 15 * time.Second
	kubeClient, err := client.New(config, client.Options{Scheme: scheme})
	if err != nil {
		logger.Error("create Kubernetes API client", "error", err)
		os.Exit(1)
	}
	provider, generator, err := console.NewDraftGeneratorFromEnvironment()
	if err != nil {
		logger.Error("configure local AI draft provider", "error", err)
		os.Exit(1)
	}
	artifactStore, err := console.NewArtifactStoreFromEnvironment()
	if err != nil {
		logger.Error("configure local artifact reader", "error", err)
		os.Exit(1)
	}
	api, err := console.NewServer(kubeClient, artifactStore, provider, generator, logger)
	if err != nil {
		logger.Error("configure platform API", "error", err)
		os.Exit(1)
	}

	if namespace := os.Getenv("PCP_CLASS_TEMPLATE_NAMESPACE"); namespace != "" {
		if err := api.SetClassTemplateNamespace(namespace); err != nil {
			logger.Error("configure template storage", "error", err)
			os.Exit(1)
		}
	}
	var web fs.FS
	if webRoot := os.Getenv("PCP_WEB_ROOT"); webRoot != "" {
		web = os.DirFS(webRoot)
		info, err := fs.Stat(web, "index.html")
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			logger.Error("the packaged Console index is missing")
			os.Exit(1)
		}
	}
	address := strings.TrimSpace(os.Getenv("PCP_PLATFORM_API_ADDR"))
	if address == "" {
		address = runtimeAddress
	}
	host, _, addressErr := net.SplitHostPort(address)
	if addressErr != nil || !loopback(host) {
		logger.Error("platform API must bind to a loopback address", "address", address)
		os.Exit(1)
	}
	ready := func(ctx context.Context) error {
		return kubeClient.List(ctx, &platformv1alpha1.PlatformEnvironmentList{}, client.Limit(1))
	}
	server := &http.Server{
		Addr: address, Handler: productionHandler(api.Handler(), web, ready),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second,
		WriteTimeout: 75 * time.Second, IdleTimeout: 60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serveErr := make(chan error, 1)
	go func() {
		logger.Info("platform API listening", "address", address, "web", web != nil, "aiProvider", provider, "artifactPreview", artifactStore != nil)
		serveErr <- server.ListenAndServe()
	}()
	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("platform API stopped", "error", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			logger.Error("platform API shutdown failed", "error", err)
			os.Exit(1)
		}
	}
}

func checkProbe(name string) error {
	path := "/livez"
	if name == "ready" {
		path = "/readyz"
	} else if name != "live" {
		return errors.New("probe must be live or ready")
	}
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get("http://" + runtimeAddress + path)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Console probe %s returned HTTP %d", name, response.StatusCode)
	}
	return nil
}
