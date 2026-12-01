package e2e

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
)

func startupImageNamespace(t *testing.T, ctx context.Context, kube kubernetes.Interface, cfg configuration) string {
	t.Helper()
	config, err := os.ReadFile(cfg.ControllerKubeconfig)
	if err != nil {
		t.Fatal(err)
	}
	namespaces := kube.CoreV1().Namespaces()
	ns, err := namespaces.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
		GenerateName: "kpcp-target-startup-", Labels: map[string]string{"platform.example.io/e2e": "target-startup"},
	}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := namespaces.Delete(cleanup, ns.Name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &ns.UID}}); err != nil && !apierrors.IsNotFound(err) {
			t.Error(err)
			return
		}
		if err := wait.PollUntilContextCancel(cleanup, time.Second, true, func(ctx context.Context) (bool, error) {
			_, err := namespaces.Get(ctx, ns.Name, metav1.GetOptions{})
			return apierrors.IsNotFound(err), nil
		}); err != nil {
			t.Errorf("owned target probe namespace did not finish normally: %v", err)
		}
	})
	if _, err := kube.CoreV1().Secrets(ns.Name).Create(ctx, &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "controller-kubeconfig"}, Data: map[string][]byte{"kubeconfig": config},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	return ns.Name
}

func startupInControllerImage(ctx context.Context, kube kubernetes.Interface, cfg configuration, ns, name string, profile []byte) (map[string]any, string, error) {
	core := kube.CoreV1()
	settings, err := core.ConfigMaps(ns).Create(ctx, &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: name}, Data: map[string]string{"targets.json": string(profile)},
	}, metav1.CreateOptions{})
	if err != nil {
		return nil, "", err
	}
	mount := "/startup"
	no := false
	yes := true
	pod, err := core.Pods(ns).Create(ctx, &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever, AutomountServiceAccountToken: &no,
			Containers: []corev1.Container{{
				Name: "controller", Image: cfg.ControllerImage, ImagePullPolicy: corev1.PullNever,
				Args: []string{"--leader-elect=true", "--health-probe-bind-address=0", "--metrics-bind-address=0"},
				Env: []corev1.EnvVar{
					{Name: "KUBECONFIG", Value: mount + "/identity/kubeconfig"},
					{Name: "PCP_KUBECONFIG", Value: mount + "/identity/kubeconfig"},
					{Name: "PCP_TARGETS_FILE", Value: mount + "/profile/targets.json"},
					{Name: "PCP_ENABLE_AWS_EKS", Value: "false"},
					{Name: "PCP_ENABLE_TERRAFORM_EXECUTION", Value: "true"},
				},
				SecurityContext: &corev1.SecurityContext{RunAsNonRoot: &yes, AllowPrivilegeEscalation: &no, ReadOnlyRootFilesystem: &yes,
					Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}}},
				VolumeMounts: []corev1.VolumeMount{
					{Name: "identity", MountPath: mount + "/identity", ReadOnly: true},
					{Name: "profile", MountPath: mount + "/profile", ReadOnly: true},
				},
			}},
			Volumes: []corev1.Volume{
				{Name: "identity", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "controller-kubeconfig"}}},
				{Name: "profile", VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: settings.Name}}}},
			},
		},
	}, metav1.CreateOptions{})
	if err != nil {
		return nil, "", err
	}
	var state corev1.ContainerStatus
	if err := wait.PollUntilContextCancel(ctx, time.Second, true, func(ctx context.Context) (bool, error) {
		status, err := core.Pods(ns).Get(ctx, pod.Name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		if status.UID != pod.UID {
			return false, fmt.Errorf("the startup probe Pod identity changed")
		}
		if len(status.Status.ContainerStatuses) == 1 {
			state = status.Status.ContainerStatuses[0]
			return state.State.Terminated != nil, nil
		}
		return false, nil
	}); err != nil {
		return nil, "", err
	}
	summary := map[string]any{"podUID": pod.UID, "image": cfg.ControllerImage, "imageID": state.ImageID, "exitCode": state.State.Terminated.ExitCode}
	raw, err := core.Pods(ns).GetLogs(pod.Name, &corev1.PodLogOptions{Container: "controller"}).DoRaw(ctx)
	if err != nil {
		return summary, "", err
	}
	if state.State.Terminated.ExitCode != 1 || state.ImageID == "" {
		return summary, string(raw), fmt.Errorf("expected controller startup exit 1, got %d", state.State.Terminated.ExitCode)
	}
	return summary, string(raw), nil
}
