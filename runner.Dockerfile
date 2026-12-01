FROM golang:1.27.2-alpine@sha256:3b15ba438c60ab8fabe5fee3b11025c0049e358b31feff384648f11fc8e335f8 AS build

WORKDIR /src
ENV GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY internal ./internal
COPY cmd/terraform-runner ./cmd/terraform-runner
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/terraform-runner ./cmd/terraform-runner

FROM hashicorp/terraform:1.14.0@sha256:ba2c4be6f0c83ddbb15db29587a17fb6750c92e6ec9ea36a03ef21589595e65e AS provider-mirror
WORKDIR /module
COPY test/fixtures/terraform/aws-compatible-basic/main.tf test/fixtures/terraform/aws-compatible-basic/variables.tf test/fixtures/terraform/aws-compatible-basic/.terraform.lock.hcl ./
COPY config/terraform/runner.tfrc /etc/kpcp/terraform.rc
ENV TF_CLI_CONFIG_FILE=/etc/kpcp/terraform.rc

# Check the registry distribution against the committed archive checksum before unpacking.
RUN set -eu; \
    terraform providers mirror -platform=linux_amd64 /packed; \
    archive=/packed/registry.terraform.io/hashicorp/aws/terraform-provider-aws_5.100.0_linux_amd64.zip; \
    digest="$(sha256sum "$archive" | cut -d ' ' -f 1)"; \
    grep -Fq "\"zh:$digest\"" .terraform.lock.hcl; \
    destination=/opt/kpcp/terraform-providers/registry.terraform.io/hashicorp/aws/5.100.0/linux_amd64; \
    mkdir -p "$destination"; \
    unzip -q "$archive" -d "$destination"; \
    chmod -R a-w /opt/kpcp/terraform-providers; \
    terraform init -backend=false -input=false -lockfile=readonly -no-color; \
    test -L .terraform/providers/registry.terraform.io/hashicorp/aws/5.100.0/linux_amd64

FROM hashicorp/terraform:1.14.0@sha256:ba2c4be6f0c83ddbb15db29587a17fb6750c92e6ec9ea36a03ef21589595e65e
COPY --from=provider-mirror /opt/kpcp/terraform-providers /opt/kpcp/terraform-providers
COPY config/terraform/runner.tfrc /etc/kpcp/terraform.rc
ENV TF_CLI_CONFIG_FILE=/etc/kpcp/terraform.rc
COPY --from=build /out/terraform-runner /usr/local/bin/terraform-runner
COPY LICENSE /licenses/KPCP
ENTRYPOINT ["/usr/local/bin/terraform-runner"]
