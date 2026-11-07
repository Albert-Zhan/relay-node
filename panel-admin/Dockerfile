FROM node:24-alpine AS web
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27.3-alpine AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /panel ./cmd/panel

FROM alpine:3.23
RUN apk add --no-cache ca-certificates tzdata && addgroup -S panel && adduser -S -G panel panel
WORKDIR /app
COPY --from=backend /panel /app/panel
COPY --from=web /src/web/dist /app/web/dist
USER panel
EXPOSE 8080
ENTRYPOINT ["/app/panel"]
CMD ["serve"]
