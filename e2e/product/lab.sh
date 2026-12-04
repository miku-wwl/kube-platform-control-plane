#!/usr/bin/env bash
set -euo pipefail
test "$RUNNER_ENVIRONMENT" = github-hosted
test "$GITHUB_REPOSITORY" = miku-wwl/kube-platform-control-plane
umask 077
lab=$(mktemp -d /tmp/kpcp.XXXXXX)
export PRODUCT_LAB="$lab" PRODUCT_EVIDENCE="$RUNNER_TEMP/product-evidence"
export PRODUCT_NS="kpcp-$GITHUB_RUN_ID"
export PRODUCT_MGT=k3d-kpcp-product-management PRODUCT_TARGET=k3d-kpcp-product-target
export PRODUCT_EMULATOR=kpcp-product-emulator
export DOCKER_CONFIG="$lab/docker"
export KUBECONFIG="$lab/clusters"
mkdir -p "$PRODUCT_EVIDENCE" "$DOCKER_CONFIG" "$lab"/{web,source,bootstrap}
stage='anonymous image pulls'
lock=config/product.lock.json
backend=config/images.lock.json
controller=$(jq -er .controller.reference "$lock")
console=$(jq -er .console.reference "$lock")
runner=$(jq -er .images.runner "$backend")
halter=$(jq -er .images.halter "$backend")
operand=$(jq -er .operandImage config/halter/release.json)
export PRODUCT_IMAGES="$lab/images.json"
refs=( "$controller" "$console" "$runner" "$halter" "$operand" )
for ref in "${refs[@]}"; do
  [[ "$ref" =~ ^ghcr.io/(miku-wwl|halter)/[a-z0-9-]+(:[a-z0-9.]+)?@sha256:[a-f0-9]{64}$ ]]
  docker pull --platform linux/amd64 "$ref" >/dev/null
done
docker image inspect "${refs[@]}" | jq '[.[] | {config: .Id, manifests: .RepoDigests, user: .Config.User, revision: .Config.Labels["org.opencontainers.image.revision"]}]' > "$PRODUCT_IMAGES"

cli="$lab/k3d"
curl -fsSL --retry 3 https://github.com/k3d-io/k3d/releases/download/v5.9.0/k3d-linux-amd64 -o "$cli"
echo "06d8f25bc3a971c4eb29e0ff08429b180402db0f4dec838c9eac427e296800a0  $cli" | sha256sum --check
chmod +x "$cli"
k3s=ghcr.io/k3s-io/k3s:v1.36.6-k3s1@sha256:88d3fac10eb4a429d3c5275f4868fe4b13620f6bbca5bdb5dca0627ac76ae2a0
emulator=localstack/localstack:4.14.0@sha256:75ba7a4bda54a3020019fba23e99c61bbff7dbf23eea12919e5b75b15c6f03f2
probe=busybox:1.37.0-musl@sha256:f6a95d611e0a8780fabdb2aec43e31275b2720dfefa3e41b16835bfc42454478
pids=()
localstack_created=false
network_created=false
mgt_created=false
target_created=false
trap 'finish' EXIT
finish() {
  status=$?
  trap - EXIT
  if (( status != 0 )) && [[ -s "$KUBECONFIG" ]]; then
    kubectl --context "$PRODUCT_MGT" get deployment,pods,jobs,platformenvironments,terraformruns -A --request-timeout=5s -o wide || true
    kubectl --context "$PRODUCT_TARGET" get deployment,pods,pvc --all-namespaces --request-timeout=5s || true
    for kind in environmentclasses platformenvironments infrastacks terraformruns resourcesets; do
      kubectl --context "$PRODUCT_MGT" get "$kind" -A --request-timeout=5s -o json |
        jq -c '[.items[] | {name:.metadata.name,outcome:.status.executionOutcome,
          conditions:[.status.conditions[]? | {type,status,reason,observedGeneration}]}]' || true
    done
  fi
  for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done
  if $target_created; then "$cli" cluster delete kpcp-product-target || status=1; fi
  if $mgt_created; then "$cli" cluster delete kpcp-product-management || status=1; fi
  if $localstack_created; then docker rm -f "$PRODUCT_EMULATOR" || status=1; fi
  if $network_created; then docker network rm kpcp-product-emulator >/dev/null || status=1; fi
  if [[ ! -s "$PRODUCT_EVIDENCE/receipt.json" ]]; then
    jq -n --arg commit "$GITHUB_SHA" --arg runID "$GITHUB_RUN_ID" --arg phase "$stage" \
      '{commit:$commit, runID:$runID, status:"FAIL", failedPhase:$phase}' > "$PRODUCT_EVIDENCE/receipt.json"
  fi
  if (( status == 0 )); then
    jq '.isolatedLabTeardown = true' "$PRODUCT_EVIDENCE/receipt.json" > "$lab/receipt.json"
    mv "$lab/receipt.json" "$PRODUCT_EVIDENCE/receipt.json"
  elif jq -e '.status=="PASS"' "$PRODUCT_EVIDENCE/receipt.json" >/dev/null; then
    jq --arg phase "$stage" '.status="FAIL" | .failedPhase=$phase' "$PRODUCT_EVIDENCE/receipt.json" > "$lab/receipt.json"
    mv "$lab/receipt.json" "$PRODUCT_EVIDENCE/receipt.json"
  fi
  exit "$status"
}
stage='external emulator and bootstrap'
if ! command -v socat >/dev/null; then
  sudo apt-get update -qq
  sudo apt-get install -y --no-install-recommends socat
fi
docker network create --internal kpcp-product-emulator >/dev/null
network_created=true
test "$(docker network inspect -f '{{.Internal}}' kpcp-product-emulator)" = true
docker run -d --name "$PRODUCT_EMULATOR" --network kpcp-product-emulator --security-opt no-new-privileges \
  --add-host localhost.localstack.cloud:127.0.0.1 --add-host 000000000000.localhost.localstack.cloud:127.0.0.1 \
  -e SERVICES=s3,s3control,sts,iam -e DISABLE_EVENTS=1 -e PERSISTENCE=0 "$emulator" >/dev/null
localstack_created=true
private_ip() { [[ "$1" =~ ^(10\.|172\.(1[6-9]|2[0-9]|3[01])\.|192\.168\.)[0-9.]+$ ]]; }
emulator_ip=$(docker inspect -f '{{(index .NetworkSettings.Networks "kpcp-product-emulator").IPAddress}}' "$PRODUCT_EMULATOR")
private_ip "$emulator_ip"
socat TCP-LISTEN:4566,bind=127.0.0.1,reuseaddr,fork "TCP:$emulator_ip:4566" > "$lab/emulator-loopback.log" 2>&1 &
pids+=("$!")
curl -fsS --retry-all-errors --retry 30 --retry-delay 2 http://127.0.0.1:4566/_localstack/health >/dev/null

export PRODUCT_ARTIFACTS="$PRODUCT_NS-artifacts" PRODUCT_STATE="$PRODUCT_NS-state"
cp config/terraform/localstack-bootstrap/{main.tf,.terraform.lock.hcl} "$lab/bootstrap/"
# All objects in these fixture-only buckets are disposed of after evidence capture.
sed -i '/bucket = each.value/a\  force_destroy = true' "$lab/bootstrap/main.tf"
sudo chown -R 1000:1000 "$lab/bootstrap"
bootstrap() {
  docker run --rm --network "container:$PRODUCT_EMULATOR" --read-only --user 1000:1000 \
    --tmpfs /tmp:mode=1777 --volume "$lab/bootstrap:/workspace" --workdir /workspace \
    --env HOME=/workspace --env TF_IN_AUTOMATION=1 --env AWS_EC2_METADATA_DISABLED=true \
    --entrypoint /bin/sh "$runner" -ec '
      grep -F localhost.localstack.cloud /etc/hosts >/dev/null
      terraform init -backend=false -input=false -lockfile=readonly -no-color
      exec terraform "$1" -auto-approve -input=false -no-color \
        -var endpoint=http://127.0.0.1:4566 -var "artifact_bucket=$2" -var "state_bucket=$3"
    ' bootstrap "$1" "$PRODUCT_ARTIFACTS" "$PRODUCT_STATE"
}
bootstrap apply > "$lab/bootstrap.log" 2>&1 || { tail -n 18 "$lab/bootstrap.log"; exit 1; }

create_cluster() {
  "$cli" cluster create "$1" --image "$k3s" --servers 1 --agents "$2" --no-lb \
    --api-port "127.0.0.1:$3" --kubeconfig-update-default=false --kubeconfig-switch-context=false --wait --timeout 150s \
    --k3s-arg '--disable=traefik@server:0' --k3s-arg '--disable=servicelb@server:0'
}
stage='separate clusters and egress boundaries'
mgt_created=true
create_cluster kpcp-product-management 0 6445
target_created=true
create_cluster kpcp-product-target 2 6446
"$cli" kubeconfig get kpcp-product-management > "$lab/management"
"$cli" kubeconfig get kpcp-product-target > "$lab/target"
KUBECONFIG="$lab/management:$lab/target" kubectl config view --raw --flatten > "$KUBECONFIG"
m() { kubectl --context "$PRODUCT_MGT" "$@"; }
t() { kubectl --context "$PRODUCT_TARGET" "$@"; }
m get --raw=/readyz
t get --raw=/readyz
gateway=$(docker network inspect k3d-kpcp-product-management --format '{{(index .IPAM.Config 0).Gateway}}')
mapi=$(m get svc kubernetes -o jsonpath='{.spec.clusterIP}')
mnode=$(m get node -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')
target_api=$(t get svc kubernetes -o jsonpath='{.spec.clusterIP}')
target_server=$(docker inspect -f '{{(index .NetworkSettings.Networks "k3d-kpcp-product-target").IPAddress}}' k3d-kpcp-product-target-server-0)
for context in "$PRODUCT_MGT" "$PRODUCT_TARGET"; do
  kubectl --context "$context" -n kube-system wait --for=create service/kube-dns configmap/coredns deployment/coredns --timeout=90s
done
dns=$(m -n kube-system get svc kube-dns -o jsonpath='{.spec.clusterIP}')
for address in "$gateway" "$mapi" "$mnode" "$dns" "$target_api" "$target_server"; do private_ip "$address"; done

# Image distribution uses the node's in-process client. Only Pod forwarding
# to the disposable node's external interface is admitted to lab endpoints.
for n in k3d-kpcp-product-management-server-0 k3d-kpcp-product-target-server-0 k3d-kpcp-product-target-agent-0 k3d-kpcp-product-target-agent-1; do
  pid=$(docker inspect -f '{{.State.Pid}}' "$n")
  [[ "$pid" =~ ^[1-9][0-9]*$ ]]
  ns=(sudo --non-interactive nsenter --target "$pid" --net)
  if [[ -n $("${ns[@]}" ip -6 route show default) ]]; then
    "${ns[@]}" ip6tables -w -I FORWARD 1 -o eth0 -j REJECT
  fi
  "${ns[@]}" iptables -w -N KPCP_PRODUCT_EGRESS
  if [[ "$n" == k3d-kpcp-product-management-server-0 ]]; then
    "${ns[@]}" iptables -w -A KPCP_PRODUCT_EGRESS -d "$gateway/32" -p tcp -m multiport --dports 14566,18080,16446 -j RETURN
  else
    # Target workers use this private API for operator and storage reconciliation.
    "${ns[@]}" iptables -w -A KPCP_PRODUCT_EGRESS -d "$target_api/32" -p tcp --dport 443 -j RETURN
    "${ns[@]}" iptables -w -A KPCP_PRODUCT_EGRESS -d "$target_server/32" -p tcp --dport 6443 -j RETURN
  fi
  "${ns[@]}" iptables -w -A KPCP_PRODUCT_EGRESS -j REJECT
  "${ns[@]}" iptables -w -I FORWARD 1 -o eth0 -j KPCP_PRODUCT_EGRESS
  "${ns[@]}" iptables -w -C FORWARD -o eth0 -j KPCP_PRODUCT_EGRESS
done
host=localstack.kpcp.test
cat > "$lab/Corefile" <<EOF
.:53 {
  errors
  health
  ready
  template IN ANY {
    rcode NXDOMAIN
  }
}
cluster.local:53 {
  kubernetes cluster.local
}
$host:53 {
  hosts {
    $gateway $host 000000000000.$host
  }
  template IN AAAA {
    rcode NOERROR
  }
}
EOF
for context in "$PRODUCT_MGT" "$PRODUCT_TARGET"; do
  kubectl --context "$context" -n kube-system get configmap coredns -o json |
    jq --rawfile corefile "$lab/Corefile" '.data.Corefile=$corefile' |
    kubectl --context "$context" -n kube-system replace -f -
  kubectl --context "$context" -n kube-system rollout restart deployment/coredns
  kubectl --context "$context" -n kube-system rollout status deployment/coredns --timeout=120s
done

export PRODUCT_FAULTS="$lab/fault-rules.json"
jq -n --arg scope "$PRODUCT_NS" '{runID:$scope,rules:[]}' > "$PRODUCT_FAULTS"
printf '%s' "$PRODUCT_NS" > "$lab/scope"
export PRODUCT_RELAY_EVENTS="$lab/relay.log"
git show 6e4af7139b11c1528e56f49636cf3b0224b3171c:test/tools/localstack-fault/main.go > "$lab/relay.go"
# Use the same isolated-host binding and S3 Control scope as runner-contract.yml.
python3 - "$lab/relay.go" "$gateway" <<'PY'
import sys
from pathlib import Path
src = Path(sys.argv[1])
text = src.read_text()
old = 'address != "127.0.0.1" {'
assert text.count(old) == 1
text = text.replace(old, f'address != "127.0.0.1" && address != "{sys.argv[2]}" {{')
old = '\tbucket, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")'
assert text.count(old) == 1
text = text.replace(old, '''	if bucket, ok := strings.CutPrefix(r.URL.Path, "/v20180820/tags/arn:aws:s3:::"); ok {
		if r.Header.Get("X-Amz-Account-Id") != "000000000000" || strings.Contains(bucket, "/") {
			return false
		}
		switch r.Method {
		case http.MethodGet, http.MethodPut, http.MethodDelete:
			return bucket == owner || strings.HasPrefix(bucket, owner+"-")
		default:
			return false
		}
	}
'''+old)
old = '\tproxy.ModifyResponse = func(response *http.Response) error {\n'
assert text.count(old) == 1
text = text.replace(old, old + '''		method := response.Request.Method
		resource := response.Request.URL.Path
		if (method == http.MethodPut || method == http.MethodDelete) &&
			strings.HasSuffix(resource, ".tflock") {
			log.Printf("state-lock method=%s status=%d conditional=%t path=%s", method, response.StatusCode,
				response.Request.Header.Get("If-None-Match") == "*", resource)
		}
''')
src.write_text(text)
PY
go build -o "$lab/relay" "$lab/relay.go"
"$lab/relay" -listen "$gateway:14566" -upstream http://127.0.0.1:4566 -scope-file "$lab/scope" -fault-file "$PRODUCT_FAULTS" > "$PRODUCT_RELAY_EVENTS" 2>&1 &
pids+=("$!")
socat "TCP-LISTEN:16446,bind=$gateway,reuseaddr,fork" TCP:127.0.0.1:6446 > "$lab/target-relay.log" 2>&1 &
pids+=("$!")
# Preserve the target CA and validate its already issued loopback certificate.
jq -n --arg ip "$gateway" '{server:("https://"+$ip+":16446"),"tls-server-name":"127.0.0.1"}' > "$lab/target-address"
t apply -f - <<'EOF'
apiVersion: v1
kind: ServiceAccount
metadata: {name: kpcp-runtime, namespace: kube-system}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata: {name: kpcp-runtime-fixture}
rules:
  - apiGroups: [""]
    resources: [namespaces]
    verbs: [get, create, patch, update, delete]
  - apiGroups: [cache.halter.io]
    resources: [valkeyclusters]
    verbs: [get, list, create, patch, update, delete]
  - apiGroups: [storage.k8s.io]
    resources: [storageclasses]
    resourceNames: [kpcp-local-retain]
    verbs: [get]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata: {name: kpcp-runtime-fixture}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: kpcp-runtime-fixture}
subjects: [{kind: ServiceAccount, name: kpcp-runtime, namespace: kube-system}]
EOF
target_subject=system:serviceaccount:kube-system:kpcp-runtime
test "$(t auth can-i --as="$target_subject" get storageclass/kpcp-local-retain)" = yes
test "$(t auth can-i --as="$target_subject" get storageclass/local-path || :)" = no
test "$(t auth can-i --as="$target_subject" get secrets -A || :)" = no
t -n kube-system create token kpcp-runtime --duration=1h > "$lab/target-token"
kubectl --kubeconfig "$lab/target" config view --raw -o json |
  jq --slurpfile a "$lab/target-address" --rawfile token "$lab/target-token" '
    .clusters[0].cluster += $a[0]
    | .users = [{name:"runtime",user:{token:($token|rtrimstr("\n"))}}]
    | .contexts[0].context.user="runtime"
  ' > "$lab/target-for-controller"
target_uid=$(t get namespace kube-system -o jsonpath='{.metadata.uid}')
management_uid=$(m get namespace kube-system -o jsonpath='{.metadata.uid}')
test "$target_uid" != "$management_uid"
jq --arg uid "$target_uid" --arg context "$PRODUCT_TARGET" \
  '.[0].identity.incarnationId=$uid | .[0].identity.clusterName=$context | .[0].connection.kubeContext=$context | .[0].connection.endpoint=("kubeconfig:"+$context)' \
  config/examples/targets.example.json > "$lab/targets.json"

git archive "$(jq -er .sourceRevision "$backend")" test/fixtures/terraform/aws-compatible-basic | tar -x -C "$lab/source"
cp "$lab/source/test/fixtures/terraform/aws-compatible-basic/"{main.tf,variables.tf,kpcp-module.json,.terraform.lock.hcl} "$lab/source/"
cat >> "$lab/source/main.tf" <<'HCL'

resource "aws_s3_bucket" "capacity" {
  count         = var.node_count
  bucket        = "${var.bucket_name}-capacity-${count.index + 1}"
  force_destroy = true
}
HCL
cat >> "$lab/source/variables.tf" <<'HCL'

variable "node_count" {
  type = number
}
HCL
jq '.inputs.node_count = true' "$lab/source/kpcp-module.json" > "$lab/module.json"
mv "$lab/module.json" "$lab/source/kpcp-module.json"
git -C "$lab/source" init -q --initial-branch=main
git -C "$lab/source" add -- main.tf variables.tf kpcp-module.json .terraform.lock.hcl
git -C "$lab/source" -c user.name='KPCP product fixture' -c user.email='fixture@example.invalid' commit -qm 'S3 lifecycle with observable capacity'
module_revision=$(git -C "$lab/source" rev-parse HEAD)
git clone -q --bare "$lab/source" "$lab/web/fixture.git"
git -C "$lab/web/fixture.git" update-server-info
for port in 18080 18081; do
  python3 -m http.server "$port" --bind "$gateway" --directory "$lab/web" > "$lab/git-$port.log" 2>&1 &
  pids+=("$!")
done

m apply -f config/manager/namespace.yaml
m create namespace "$PRODUCT_NS"
for ns in platform-system "$PRODUCT_NS"; do
  m -n "$ns" create secret generic kpcp-localstack \
    --from-literal=AWS_ACCESS_KEY_ID=000000000000 --from-literal=AWS_SECRET_ACCESS_KEY=test >/dev/null
done
endpoint="http://$host:14566"
m -n platform-system create configmap kpcp-artifacts --from-literal="PCP_ARTIFACT_BUCKET=$PRODUCT_ARTIFACTS" \
  --from-literal="PCP_ARTIFACT_ENDPOINT=$endpoint" --from-literal=PCP_ARTIFACT_REGION=us-east-1
m -n platform-system create configmap kpcp-console-settings --from-literal="artifactEndpoint=http://$gateway:14566" --from-literal="artifactIP=$gateway"
m -n platform-system create secret generic kpcp-targets --from-file=targets.json="$lab/targets.json" \
  --from-file=kubeconfig="$lab/target-for-controller" >/dev/null
cat > "$lab/backend.hcl" <<EOF
bucket = "$PRODUCT_STATE"
key = "terraform.tfstate"
workspace_key_prefix = "product"
region = "us-east-1"
use_lockfile = true
use_path_style = true
skip_credentials_validation = true
skip_region_validation = true
skip_requesting_account_id = true
skip_metadata_api_check = true
endpoints = { s3 = "$endpoint", sts = "$endpoint" }
EOF
m -n "$PRODUCT_NS" create configmap kpcp-backend --from-file="$lab/backend.hcl"
m apply -f - <<EOF
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata: {name: console-installation-egress, namespace: platform-system}
spec:
  podSelector: {matchLabels: {app.kubernetes.io/name: kpcp-console}}
  policyTypes: [Egress]
  egress:
    - to: [{ipBlock: {cidr: "$mapi/32"}}, {ipBlock: {cidr: "$mnode/32"}}]
      ports: [{port: 443}, {port: 6443}]
    - to: [{ipBlock: {cidr: "$gateway/32"}}]
      ports: [{port: 14566}]
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata: {name: controller-product-routes, namespace: platform-system}
spec:
  podSelector: {matchLabels: {app.kubernetes.io/name: platform-control-plane}}
  policyTypes: [Egress]
  egress:
    - to: [{ipBlock: {cidr: "$gateway/32"}}]
      ports: [{port: 14566}, {port: 16446}]
    - to:
        - ipBlock: {cidr: "$dns/32"}
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: kube-system}}
          podSelector: {matchLabels: {k8s-app: kube-dns}}
      ports: [{protocol: UDP, port: 53}, {protocol: TCP, port: 53}]
    - to: [{ipBlock: {cidr: "$mapi/32"}}, {ipBlock: {cidr: "$mnode/32"}}]
      ports: [{port: 443}, {port: 6443}]
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata: {name: product-fixture-egress, namespace: $PRODUCT_NS}
spec:
  podSelector: {}
  policyTypes: [Egress]
  egress:
    - to: [{ipBlock: {cidr: "$gateway/32"}}]
      ports: [{port: 14566}, {port: 18080}]
    - to:
        - ipBlock: {cidr: "$dns/32"}
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: kube-system}}
          podSelector: {matchLabels: {k8s-app: kube-dns}}
      ports: [{protocol: UDP, port: 53}, {protocol: TCP, port: 53}]
    - to: [{ipBlock: {cidr: "$mapi/32"}}, {ipBlock: {cidr: "$mnode/32"}}]
      ports: [{port: 443}, {port: 6443}]
EOF
m -n "$PRODUCT_NS" run boundary-check --image="$probe" --restart=Never --overrides='{"spec":{"automountServiceAccountToken":false}}' --command -- \
  sh -ec '
    for name in "$2" "000000000000.$2"; do nslookup -type=A "$name" "$3" | grep -F "$1"; done
    wget -T 5 -O /dev/null "http://$1:18080/fixture.git/HEAD"
    if wget -T 4 -O /dev/null "http://$1:18081/fixture.git/HEAD"; then exit 81; fi
    if wget -T 4 -O /dev/null "http://198.51.100.31:80/"; then exit 82; fi
    (nslookup outside-fixture.invalid "$3" 2>&1 || :) | grep -F NXDOMAIN
    result=$(wget -S -T 4 -O /dev/null "http://$2:14566/unowned" 2>&1 || :)
    printf "%s\n" "$result" | grep "403 Forbidden"
  ' check "$gateway" "$host" "$dns"
m -n "$PRODUCT_NS" wait --for=jsonpath='{.status.phase}'=Succeeded pod/boundary-check --timeout=150s ||
  { m -n "$PRODUCT_NS" logs boundary-check; exit 1; }
echo 'Scoped DNS, emulator and node forwarding probes passed.'

stage='declarative product installation'
t apply --server-side -k config/halter
t get storageclass local-path -o json | jq '
  del(.metadata.resourceVersion,.metadata.uid,.metadata.creationTimestamp,.metadata.managedFields,.metadata.annotations)
  | .metadata.name="kpcp-local-retain" | .reclaimPolicy="Retain"' | t apply -f -
t -n valkey-cluster-operator-system rollout status deployment/valkey-cluster-operator-controller-manager --timeout=250s
m apply --server-side -k config/overlays/product
m -n platform-system rollout status deployment/platform-control-plane --timeout=240s
m -n platform-system rollout status deployment/kpcp-console --timeout=180s
console_uid=$(m -n platform-system get deployment/kpcp-console -o jsonpath='{.metadata.uid}')
console_generation=$(m -n platform-system get deployment/kpcp-console -o jsonpath='{.metadata.generation}')
m apply --server-side -k config/overlays/product
m -n platform-system rollout status deployment/kpcp-console --timeout=120s
test "$console_uid" = "$(m -n platform-system get deployment/kpcp-console -o jsonpath='{.metadata.uid}')"
test "$console_generation" = "$(m -n platform-system get deployment/kpcp-console -o jsonpath='{.metadata.generation}')"
sa=system:serviceaccount:platform-system:kpcp-console
m auth can-i --as="$sa" create changeapprovals -n "$PRODUCT_NS" | grep -Fx yes
for permission in 'get secrets' 'create jobs.batch' 'update changeapprovals' 'patch terraformruns --subresource=status' 'create pods --subresource=portforward'; do
  read -r -a action <<< "$permission"
  test "$(m auth can-i --as="$sa" "${action[@]}" -n "$PRODUCT_NS" || :)" = no
done
pod_ip=$(m -n platform-system get pods -l app.kubernetes.io/name=kpcp-console -o jsonpath='{.items[0].status.podIP}')
m -n "$PRODUCT_NS" run no-console-ingress --image="$probe" --restart=Never --command -- \
  sh -ec 'if wget -T 4 -O /dev/null "http://$1:8090/api/health"; then exit 1; fi' denied "$pod_ip"
m -n "$PRODUCT_NS" wait --for=jsonpath='{.status.phase}'=Succeeded pod/no-console-ingress --timeout=120s

stage='product Kubernetes API availability contract'
m -n platform-system get deployment/kpcp-console -o json |
  jq '{
    apiVersion:"v1",kind:"Pod",
    metadata:{namespace:"platform-system",name:"kpcp-console-api-unavailable",labels:{"app.kubernetes.io/name":"kpcp-console-unavailable"}},
    spec:.spec.template.spec
  } | .spec.containers[0] |= (
    del(.readinessProbe,.startupProbe,.livenessProbe)
    | .env += [{name:"KUBERNETES_SERVICE_HOST",value:"127.0.0.1"}, {name:"KUBERNETES_SERVICE_PORT",value:"1"}]
  )' | m create -f -
m -n platform-system wait --for=jsonpath='{.status.phase}'=Running pod/kpcp-console-api-unavailable --timeout=100s
m -n platform-system port-forward --address=127.0.0.1 pod/kpcp-console-api-unavailable 18091:8090 > "$lab/offline-forward.log" 2>&1 &
pids+=("$!")
curl -fsS --retry 15 --retry-connrefused --retry-delay 1 --max-time 10 http://127.0.0.1:18091/livez >/dev/null
check_unavailable() {
  test "$(curl -sS --max-time 12 -o "$lab/offline-response.json" -w '%{http_code}' "http://127.0.0.1:18091$1")" = 503
  jq -e --arg expected "$2" '.code==$expected' "$lab/offline-response.json" >/dev/null
}
check_unavailable /readyz KubernetesUnavailable
check_unavailable /api/environments KubernetesReadFailed
m -n platform-system delete pod/kpcp-console-api-unavailable --wait
export PRODUCT_KUBERNETES_NEGATIVE=503

stage='EnvironmentClass admission'
for purpose in live recovery; do
  kubectl create --dry-run=client -f config/examples/environment-class.yaml -o json |
    jq --arg name "product-$purpose" --arg endpoint "$endpoint" --arg artifacts "$PRODUCT_ARTIFACTS" \
      --arg target "$PRODUCT_TARGET" --arg targetUID "$target_uid" --arg bucket "$PRODUCT_NS-$purpose" \
      --arg source "http://$gateway:18080/fixture.git" --arg revision "$module_revision" --arg purpose "$purpose" '
      .metadata.name=$name | .spec.source={url:$source,revision:$revision,path:"."}
      | .spec.target.clusterName=$target | .spec.target.incarnationID=$targetUID
      | .spec.target.connectionProfileRef=("kubeconfig:"+$target)
      | .spec.executionProfile.s3Endpoint=$endpoint | .spec.executionProfile.stsEndpoint=$endpoint
      | .spec.executionProfile.artifactBucket=$artifacts
      | .spec.inputs={bucket_name:$bucket,node_count:(if $purpose=="live" then "kpcp:environment-node-count" else "1" end),
                       target_cluster_name:$target,target_endpoint:("kubeconfig:"+$target),target_incarnation_id:$targetUID}
      | .spec.capacityBounds={minNodeCount:1,maxNodeCount:3,maxEnvironments:1}
    ' | m apply --server-side -f -
done
# A typed round trip canonicalizes durations. A dry-run demonstrates why a
# finalizer reconciliation must leave these immutable spec fields untouched.
if m get environmentclass/product-live -o json |
  jq '.spec.backend.lockTimeout="1m0s" | .spec.executor.executionTimeout="15m0s"' |
  m replace --dry-run=server -f - > "$lab/class-transition.log" 2>&1; then
  echo 'A change to the immutable class representation was accepted.'
  exit 1
fi
grep -Fq 'EnvironmentClass spec is immutable' "$lab/class-transition.log"
echo 'Immutable EnvironmentClass duration representation verified.'
if ! m wait --for=condition=Ready environmentclass/product-live environmentclass/product-recovery --timeout=50s; then
  m -n platform-system get lease -o custom-columns='NAME:.metadata.name,HOLDER:.spec.holderIdentity'
  m -n platform-system logs -l app.kubernetes.io/name=platform-control-plane -c manager --tail=35 |
    jq -Rc 'fromjson? | select(.level=="error") | {
      message:.msg,
      detail:(.error // "" | gsub("eyJ[A-Za-z0-9_-]+\\.[A-Za-z0-9_-]+\\.[A-Za-z0-9_-]+";"[redacted]"))
    }'
  exit 1
fi
m get environmentclass/product-live -o json |
  jq -e '.spec.backend.lockTimeout=="60s" and .spec.executor.executionTimeout=="15m"' > /dev/null

stage='enrolled target identity negative'
m apply --server-side -f - <<EOF
apiVersion: platform.example.io/v1alpha1
kind: ResourceSet
metadata: {name: target-incarnation-negative, namespace: $PRODUCT_NS}
spec:
  ownershipID: $PRODUCT_NS-target-negative
  runtimeMutationAllowed: true
  target:
    provider: kubernetes
    account: local
    region: local
    clusterName: $PRODUCT_TARGET
    connectionProfileRef: kubeconfig:$PRODUCT_TARGET
    incarnationID: $management_uid
EOF
m -n "$PRODUCT_NS" wait --for='jsonpath={.status.conditions[?(@.type=="Ready")].reason}=RuntimeTargetRejected' \
  resourceset/target-incarnation-negative --timeout=100s
m -n "$PRODUCT_NS" get resourceset/target-incarnation-negative -o json |
  jq -e '((.status.inventory//[]) | length)==0 and ((.status.pendingInventory//[]) | length)==0' >/dev/null
m -n "$PRODUCT_NS" delete resourceset/target-incarnation-negative --wait --timeout=45s
export PRODUCT_TARGET_NEGATIVE=RuntimeTargetRejected

stage='browser product lifecycle'
node e2e/product/browser.mjs
stage='isolated teardown'
m delete environmentclass product-live product-recovery --wait=true
bootstrap destroy > "$lab/bootstrap-destroy.log" 2>&1 || { tail -n 18 "$lab/bootstrap-destroy.log"; exit 1; }
docker exec "$PRODUCT_EMULATOR" awslocal s3api list-buckets --output json |
  jq -e --arg prefix "$PRODUCT_NS-" '([.Buckets[]? | select(.Name|startswith($prefix))] | length) == 0' >/dev/null
jq '.bootstrapBucketsRemovedByTerraform = true' "$PRODUCT_EVIDENCE/receipt.json" > "$lab/receipt.json"
mv "$lab/receipt.json" "$PRODUCT_EVIDENCE/receipt.json"
