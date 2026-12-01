package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

const (
	region    = "us-east-1"
	host      = "host.docker.internal"
	port      = "4566"
	relayPort = "14566"
	endpoint  = "http://" + host + ":" + port
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) == 2 && os.Args[1] == "idle" {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
		defer stop()
		<-ctx.Done()
		return nil
	}
	if len(os.Args) == 2 && os.Args[1] == "rw" {
		const file = "/infra-acceptance-proof"
		const value = "docker-ext4-write-read"
		if err := os.WriteFile(file, []byte(value), 0600); err != nil {
			return err
		}
		read, err := os.ReadFile(file)
		if err != nil || string(read) != value {
			return fmt.Errorf("container layer readback failed: %v", err)
		}
		fmt.Println(value)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if len(os.Args) == 2 && os.Args[1] == "recovery-relay" {
		return checkRecoveryRelay(ctx)
	}
	if len(os.Args) == 4 && os.Args[1] == "kube-api" {
		return checkKindAPI(ctx, os.Args[2], os.Args[3])
	}
	if len(os.Args) != 1 {
		return fmt.Errorf("invalid probe arguments")
	}
	kube, err := net.DefaultResolver.LookupIP(ctx, "ip4", "kubernetes.default.svc")
	if err != nil || len(kube) == 0 {
		return fmt.Errorf("Pod service DNS: %v", err)
	}
	fmt.Printf("Kubernetes DNS: %v\n", kube)
	client, err := dialLocalStack(ctx, port)
	if err != nil {
		return err
	}
	if err := checkHealth(ctx, client); err != nil {
		return err
	}
	creds := aws.Credentials{AccessKeyID: "test", SecretAccessKey: "test", Source: "mock-only"}
	conf := aws.Config{
		Region: region, HTTPClient: client, RetryMaxAttempts: 1,
		Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) { return creds, nil }),
	}
	identity, err := sts.NewFromConfig(conf, func(o *sts.Options) {
		o.BaseEndpoint = aws.String(endpoint)
	}).GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil || aws.ToString(identity.Account) != "000000000000" {
		return fmt.Errorf("STS mock account verification failed: %v", err)
	}
	fmt.Println("STS GetCallerIdentity: mock account 000000000000")
	buckets, err := s3.NewFromConfig(conf, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(endpoint)
		o.UsePathStyle = true
	}).ListBuckets(ctx, &s3.ListBucketsInput{})
	if err != nil {
		return fmt.Errorf("S3 ListBuckets: %w", err)
	}
	expected := os.Getenv("PROBE_EXPECT_BUCKET")
	found := expected == ""
	for _, bucket := range buckets.Buckets {
		found = found || aws.ToString(bucket.Name) == expected
	}
	if !found {
		return fmt.Errorf("S3 ListBuckets is missing the acceptance bucket")
	}
	fmt.Printf("S3 ListBuckets: OK (%d buckets)\n", len(buckets.Buckets))
	return checkIAM(ctx, client, creds)
}

func dialLocalStack(ctx context.Context, selectedPort string) (*http.Client, error) {
	prefix := "192.168.65.0/24"
	if v := os.Getenv("PROBE_DOCKER_SUBNET"); v != "" {
		prefix = v
	}
	_, allowed, err := net.ParseCIDR(prefix)
	if err != nil || !allowed.IP.IsPrivate() {
		return nil, fmt.Errorf("expected a private Docker network")
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil || len(ips) == 0 {
		return nil, fmt.Errorf("LocalStack DNS: %v", err)
	}
	for _, ip := range ips {
		if !ip.IsPrivate() || !allowed.Contains(ip) {
			return nil, fmt.Errorf("LocalStack DNS address %s is outside the Docker network", ip)
		}
	}
	fmt.Printf("LocalStack DNS: %s %v\n", host, ips)
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	address := net.JoinHostPort(ips[0].String(), selectedPort)
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("LocalStack TCP: %w", err)
	}
	conn.Close()
	fmt.Printf("TCP: %s OK\n", address)
	client := &http.Client{
		Timeout: 9 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, target string) (net.Conn, error) {
			if target != host+":"+selectedPort {
				return nil, fmt.Errorf("rejected unexpected destination %s", target)
			}
			return dialer.DialContext(ctx, "tcp", address)
		}},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	return client, nil
}

func checkRecoveryRelay(ctx context.Context) error {
	client, err := dialLocalStack(ctx, relayPort)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+host+":"+relayPort+"/", nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 128))
	if err != nil || response.StatusCode != http.StatusForbidden || strings.TrimSpace(string(body)) != "unknown test resource scope" {
		return fmt.Errorf("expected the scoped recovery relay to deny the unowned request, HTTP %d", response.StatusCode)
	}
	fmt.Println("Private LocalStack recovery relay: unscoped request denied (403)")
	return nil
}

func checkKindAPI(ctx context.Context, ipText, caText string) error {
	ip, err := netip.ParseAddr(ipText)
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		return fmt.Errorf("expected a private Docker bridge IPv4 address")
	}
	ca, err := base64.StdEncoding.DecodeString(caText)
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(ca) {
		return fmt.Errorf("invalid Kind API CA")
	}
	client := &http.Client{
		Timeout:       8 * time.Second,
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+net.JoinHostPort(ip.String(), "6443")+"/livez", nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 64))
	if err != nil || response.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "ok" {
		return fmt.Errorf("Kind API liveness check: HTTP %d", response.StatusCode)
	}
	fmt.Println("Private Kind API TLS: OK")
	return nil
}

func checkHealth(ctx context.Context, client *http.Client) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/_localstack/health", nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("LocalStack health: %w", err)
	}
	defer res.Body.Close()
	var health struct{ Edition, Version string }
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&health) != nil || health.Edition != "pro" {
		return fmt.Errorf("LocalStack health: expected Pro, HTTP %d", res.StatusCode)
	}
	fmt.Printf("HTTP health: %d %s %s\n", res.StatusCode, health.Edition, health.Version)
	return nil
}

func checkIAM(ctx context.Context, client *http.Client, creds aws.Credentials) error {
	payload := "Action=ListRoles&Version=2010-05-08&MaxItems=1"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/", strings.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	digest := sha256.Sum256([]byte(payload))
	if err := v4.NewSigner().SignHTTP(ctx, creds, req, hex.EncodeToString(digest[:]), "iam", region, time.Now()); err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("IAM ListRoles: %w", err)
	}
	defer res.Body.Close()
	var result struct{ XMLName xml.Name }
	if res.StatusCode != http.StatusOK || xml.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&result) != nil ||
		result.XMLName.Local != "ListRolesResponse" {
		return fmt.Errorf("IAM ListRoles: expected signed Query success, HTTP %d", res.StatusCode)
	}
	fmt.Println("IAM ListRoles: OK")
	return nil
}
