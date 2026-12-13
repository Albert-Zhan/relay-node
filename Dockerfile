# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party/sing-anytls/go.mod third_party/sing-anytls/go.sum ./third_party/sing-anytls/
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY main.go ./
COPY api/ ./api/
COPY app/ ./app/
COPY cmd/ ./cmd/
COPY common/ ./common/
COPY internal/ ./internal/
COPY panel/ ./panel/
COPY proxy/ ./proxy/
COPY service/ ./service/
COPY third_party/ ./third_party/
COPY release/config/templates.go release/config/config.yml.example release/config/config.full.yml.example ./release/config/

ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_TIME=unknown
ARG BUILD_TAGS=
ARG LICENSE_URL
ARG LICENSE_PUBLIC_KEY
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    : "${LICENSE_URL:?set the license service HTTPS origin}" && \
    : "${LICENSE_PUBLIC_KEY:?set the license service Ed25519 public key}" && \
    if [ "$TARGETARCH" = arm ]; then export GOARM="${TARGETVARIANT#v}"; fi; \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -trimpath -buildvcs=false \
    -tags "$BUILD_TAGS" \
    -ldflags "-s -w -buildid= -X github.com/Albert-Zhan/relay-node/cmd.version=${VERSION} -X github.com/Albert-Zhan/relay-node/cmd.commit=${COMMIT} -X github.com/Albert-Zhan/relay-node/cmd.buildTime=${BUILD_TIME} -X github.com/Albert-Zhan/relay-node/internal/license.BuildURL=${LICENSE_URL} -X github.com/Albert-Zhan/relay-node/internal/license.BuildPublicKey=${LICENSE_PUBLIC_KEY}" \
    -o /out/relay-node .

# Certificates and timezone files are architecture-independent. Prepare them on
# the build host so multi-platform images do not require an emulated RUN step.
FROM --platform=$BUILDPLATFORM alpine:3.23 AS runtime-files
RUN apk --no-cache add tzdata ca-certificates && mkdir -p /etc/relay-node

FROM alpine:3.23
ARG VERSION=dev
ARG COMMIT=unknown
ARG IMAGE_LICENSES=MPL-2.0
LABEL org.opencontainers.image.title="RelayNode" \
      org.opencontainers.image.source="https://github.com/Albert-Zhan/relay-node" \
      org.opencontainers.image.licenses="$IMAGE_LICENSES" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$COMMIT"
COPY --from=runtime-files /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=runtime-files /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=runtime-files /etc/relay-node /etc/relay-node
COPY --from=builder /out/relay-node /usr/local/bin/relay-node
COPY LICENSE /usr/share/licenses/relay-node/LICENSE
COPY licenses/ /usr/share/licenses/relay-node/dependencies/
WORKDIR /etc/relay-node
ENTRYPOINT ["relay-node", "--config", "/etc/relay-node/config.yml"]
