FROM golang:1.27.4-alpine@sha256:ea30e25680a5470bac02b08bb0e0a735fb75bd0ab7d431b9b95ee0abef362586 AS build

WORKDIR /src
ENV GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY internal ./internal
COPY cmd/terraform-runner ./cmd/terraform-runner
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/terraform-runner ./cmd/terraform-runner

FROM hashicorp/terraform:1.17.2@sha256:6eee8a25bd90871fb2496c04c98d08d39bc402734e3d30980fa5aec017bda77f AS provider-mirror
WORKDIR /module
COPY test/fixtures/terraform/aws-compatible-basic/main.tf test/fixtures/terraform/aws-compatible-basic/variables.tf test/fixtures/terraform/aws-compatible-basic/.terraform.lock.hcl ./
COPY config/terraform/runner.tfrc /etc/kpcp/terraform.rc
ENV TF_CLI_CONFIG_FILE=/etc/kpcp/terraform.rc

# Check the registry distribution against the committed archive checksum before unpacking.
RUN set -eu; \
    terraform providers mirror -platform=linux_amd64 /packed; \
    archive=/packed/registry.terraform.io/hashicorp/aws/terraform-provider-aws_6.74.0_linux_amd64.zip; \
    digest="$(sha256sum "$archive" | cut -d ' ' -f 1)"; \
    grep -Fq "\"zh:$digest\"" .terraform.lock.hcl; \
    destination=/opt/kpcp/terraform-providers/registry.terraform.io/hashicorp/aws/6.74.0/linux_amd64; \
    mkdir -p "$destination"; \
    unzip -q "$archive" -d "$destination"; \
    chmod -R a-w /opt/kpcp/terraform-providers; \
    terraform init -backend=false -input=false -lockfile=readonly -no-color; \
    test -L .terraform/providers/registry.terraform.io/hashicorp/aws/6.74.0/linux_amd64

FROM alpine:3.24.4@sha256:0f49f331d9212aff11b932863be4eb01cdf962969aa86dab7d1ee21ac6f5f52b
# The signed patch packages may reach the CDN before every APK index.
RUN set -eu; \
    mkdir /tmp/openssl-apks; \
    cd /tmp/openssl-apks; \
    mirror=https://dl-cdn.alpinelinux.org/alpine/v3.24/main/x86_64; \
    wget -q "$mirror/libcrypto3-3.5.9-r2.apk" -O libcrypto3-3.5.9-r2.apk; \
    wget -q "$mirror/libssl3-3.5.9-r2.apk" -O libssl3-3.5.9-r2.apk; \
    printf '%s\n' \
      'aeefa2c86329553f6303cec6eeff7a36fd4045828ad94116d6a0cbf1e3d1fef5  libcrypto3-3.5.9-r2.apk' \
      'd7650314d10804e342c36b73f7258c3420376933689ebe985a65627767666daa  libssl3-3.5.9-r2.apk' \
      | sha256sum -c -; \
    apk verify libcrypto3-3.5.9-r2.apk libssl3-3.5.9-r2.apk; \
    apk add --no-cache ca-certificates git openssh-client-default zlib=1.4-r0 \
      ./libcrypto3-3.5.9-r2.apk ./libssl3-3.5.9-r2.apk; \
    rm libcrypto3-3.5.9-r2.apk libssl3-3.5.9-r2.apk; \
    cd /; \
    rmdir /tmp/openssl-apks
COPY --from=provider-mirror /bin/terraform /bin/terraform
COPY config/terraform/LICENSE-upstream /licenses/Terraform
COPY --from=provider-mirror /opt/kpcp/terraform-providers /opt/kpcp/terraform-providers
COPY config/terraform/runner.tfrc /etc/kpcp/terraform.rc
ENV TF_CLI_CONFIG_FILE=/etc/kpcp/terraform.rc
COPY --from=build /out/terraform-runner /usr/local/bin/terraform-runner
COPY LICENSE /licenses/KPCP
ENTRYPOINT ["/usr/local/bin/terraform-runner"]
