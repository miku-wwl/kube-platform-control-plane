FROM node:24-bookworm-slim@sha256:f3690d9da7fcdea20facb2f14f08cbd0f6e442164d8b4bae44f11e850597b48f AS web
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN corepack enable && test "$(pnpm --version)" = '12.23.0' && pnpm install --frozen-lockfile
COPY web/ ./
COPY config/images.lock.json /src/config/images.lock.json
COPY config/examples/environment-class.yaml /src/config/examples/environment-class.yaml
COPY config/halter/release.json /src/config/halter/release.json
RUN pnpm build && test -s dist/index.html

FROM golang:1.27.4-alpine@sha256:ea30e25680a5470bac02b08bb0e0a735fb75bd0ab7d431b9b95ee0abef362586 AS api
WORKDIR /src
ENV GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY api api/
COPY internal internal/
COPY cmd/platform-api cmd/platform-api/
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags="-s -w" -o /out/kpcp-console ./cmd/platform-api

FROM gcr.io/distroless/static:nonroot@sha256:89e00a7e78df216bcbf495e7f43135f03ddbd3e98024a4104731872d6c8cf3c6
COPY --from=api /out/kpcp-console /kpcp-console
COPY --from=web /src/web/dist/ /srv/console/
COPY LICENSE /licenses/KPCP
ENV PCP_WEB_ROOT=/srv/console
USER 65532:65532
ENTRYPOINT ["/kpcp-console"]
