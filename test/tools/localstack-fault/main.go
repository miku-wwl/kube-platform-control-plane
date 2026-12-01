// localstack-fault is a reliability-test relay for an already running LocalStack.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
)

type faultRule struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Action string `json:"action"`
	Status int    `json:"status"`
}

var validScope = regexp.MustCompile(`^kpcp-[0-9]+$`)

func main() {
	listen := flag.String("listen", "127.0.0.1:14566", "test-only loopback listener")
	upstream := flag.String("upstream", "http://127.0.0.1:4566", "existing LocalStack loopback endpoint")
	scopeFile := flag.String("scope-file", "", "new file where the suite writes its owned namespace")
	faultFile := flag.String("fault-file", "", "test-owned scoped fault rules")
	flag.Parse()

	target, err := url.Parse(*upstream)
	if err != nil || target.Scheme != "http" || target.Hostname() != "127.0.0.1" || target.Port() == "" ||
		target.Path != "" || target.RawQuery != "" || target.User != nil || target.Fragment != "" || *scopeFile == "" || *faultFile == "" {
		log.Fatal("an explicit existing HTTP LocalStack loopback route and both test-owned files are required")
	}
	address, _, err := net.SplitHostPort(*listen)
	if err != nil || address != "127.0.0.1" {
		log.Fatal("the test relay must bind to loopback")
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	proxy.Transport = transport
	proxy.ModifyResponse = func(response *http.Response) error {
		rule, _ := response.Request.Context().Value(abortAfterKey{}).(faultRule)
		if rule.Action == "abort_after" {
			_, _ = io.Copy(io.Discard, response.Body)
			panic(http.ErrAbortHandler)
		}
		return nil
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scope, err := os.ReadFile(*scopeFile)
		if err != nil || !validScope.Match(scope) || !ownsRequest(r, string(scope)) {
			http.Error(w, "unknown test resource scope", http.StatusForbidden)
			return
		}
		rule, err := matchFault(*faultFile, string(scope), r)
		if err != nil {
			http.Error(w, "invalid test fault rules", http.StatusServiceUnavailable)
			return
		}
		if rule.Action != "" {
			log.Printf("fault=%s method=%s resource=%s status=%d", rule.Action, r.Method, r.URL.Path, rule.Status)
		}
		switch rule.Action {
		case "status":
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(rule.Status)
			_, _ = io.WriteString(w, "<Error><Code>AccessDenied</Code><Message>Scoped test fault</Message></Error>")
			return
		case "abort_before":
			panic(http.ErrAbortHandler)
		case "abort_after":
			r = r.WithContext(context.WithValue(r.Context(), abortAfterKey{}, rule))
		}
		proxy.ServeHTTP(w, r)
	})
	server := &http.Server{Addr: *listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	log.Printf("scoped test relay listening at %s", *listen)
	log.Fatal(server.ListenAndServe())
}

type abortAfterKey struct{}

func ownsRequest(r *http.Request, owner string) bool {
	if r.URL.Path == "/" && r.Method == http.MethodPost {
		body, err := io.ReadAll(io.LimitReader(r.Body, 65537))
		if err != nil || len(body) > 65536 {
			return false
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		form, err := url.ParseQuery(string(body))
		return err == nil && form.Get("Action") == "GetCallerIdentity"
	}
	if r.URL.Path != path.Clean(r.URL.Path) && r.URL.Path != path.Clean(r.URL.Path)+"/" {
		return false
	}
	bucket, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	return bucket == owner || strings.HasPrefix(bucket, owner+"-")
}

func matchFault(file, scope string, r *http.Request) (faultRule, error) {
	var rules struct {
		RunID string      `json:"runID"`
		Rules []faultRule `json:"rules"`
	}
	data, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return faultRule{}, nil
	}
	if err != nil || json.Unmarshal(data, &rules) != nil || rules.RunID != scope {
		return faultRule{}, fmt.Errorf("invalid fault scope")
	}
	for _, rule := range rules.Rules {
		expression, err := regexp.Compile(rule.Path)
		if err != nil {
			return faultRule{}, err
		}
		if rule.Method == r.Method && expression.MatchString(r.URL.Path) {
			if rule.Action == "abort_before" || rule.Action == "abort_after" ||
				(rule.Action == "status" && rule.Status >= 400 && rule.Status <= 599) {
				return rule, nil
			}
			return faultRule{}, fmt.Errorf("invalid fault action or status")
		}
	}
	return faultRule{}, nil
}
