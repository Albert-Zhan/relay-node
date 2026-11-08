# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.27.3-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY main.go ./
COPY api/ ./api/
COPY app/ ./app/
COPY cmd/ ./cmd/
COPY common/ ./common/
COPY panel/ ./panel/
COPY service/ ./service/
COPY release/config/templates.go release/config/config.yml.example release/config/config.full.yml.example ./release/config/

ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_TIME=unknown
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    if [ "$TARGETARCH" = arm ]; then export GOARM="${TARGETVARIANT#v}"; fi; \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -trimpath -buildvcs=false \
    -ldflags "-s -w -buildid= -X github.com/XrayR-project/XrayR/cmd.version=${VERSION} -X github.com/XrayR-project/XrayR/cmd.commit=${COMMIT} -X github.com/XrayR-project/XrayR/cmd.buildTime=${BUILD_TIME}" \
    -o /out/XrayR .

# Certificates and timezone files are architecture-independent. Prepare them on
# the build host so multi-platform images do not require an emulated RUN step.
FROM --platform=$BUILDPLATFORM alpine:3.23 AS runtime-files
RUN apk --no-cache add tzdata ca-certificates && mkdir -p /etc/XrayR

FROM alpine:3.23
ARG VERSION=dev
ARG COMMIT=unknown
LABEL org.opencontainers.image.title="XrayR" \
      org.opencontainers.image.source="https://github.com/Albert-Zhan/relay-node" \
      org.opencontainers.image.licenses="MPL-2.0" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$COMMIT"
COPY --from=runtime-files /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=runtime-files /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=runtime-files /etc/XrayR /etc/XrayR
COPY --from=builder /out/XrayR /usr/local/bin/XrayR
COPY LICENSE /usr/share/licenses/xrayr/LICENSE
WORKDIR /etc/XrayR
ENTRYPOINT ["XrayR", "--config", "/etc/XrayR/config.yml"]
