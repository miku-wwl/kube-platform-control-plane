FROM golang:1.24-alpine@sha256:8bee1901f1e530bfb4a7850aa7a479d17ae3a18beb6e09064ed54cfd245b7191 AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY internal ./internal
COPY cmd/terraform-runner ./cmd/terraform-runner
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/terraform-runner ./cmd/terraform-runner

FROM hashicorp/terraform:1.14.0@sha256:3abcdb56739bf9c61a0290cfd1a2e41ef9c3799c0e6fa7f3c467f883367d3ecb AS provider-mirror
WORKDIR /module
COPY test/fixtures/terraform/aws-compatible-basic/main.tf test/fixtures/terraform/aws-compatible-basic/.terraform.lock.hcl ./
RUN terraform providers mirror -platform=linux_amd64 /providers

FROM hashicorp/terraform:1.14.0@sha256:3abcdb56739bf9c61a0290cfd1a2e41ef9c3799c0e6fa7f3c467f883367d3ecb
COPY --from=provider-mirror /providers /opt/kpcp/terraform-providers
COPY config/terraform/runner.tfrc /etc/kpcp/terraform.rc
ENV TF_CLI_CONFIG_FILE=/etc/kpcp/terraform.rc
COPY --from=build /out/terraform-runner /usr/local/bin/terraform-runner
ENTRYPOINT ["/usr/local/bin/terraform-runner"]
