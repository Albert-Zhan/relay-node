FROM golang:1.25.3-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=unknown
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false \
    -ldflags "-s -w -buildid= -X github.com/XrayR-project/XrayR/cmd.version=${VERSION} -X github.com/XrayR-project/XrayR/cmd.commit=${COMMIT}" \
    -o /out/XrayR .

FROM alpine:3.22
RUN apk --no-cache add tzdata ca-certificates && mkdir -p /etc/XrayR
COPY --from=builder /out/XrayR /usr/local/bin/XrayR
WORKDIR /etc/XrayR
ENTRYPOINT ["XrayR", "--config", "/etc/XrayR/config.yml"]
