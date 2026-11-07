# XrayR maintained fork

[中文文档](README.md) · [Development setup](dev/README.md)

This repository maintains a fork of [XrayR-project/XrayR](https://github.com/XrayR-project/XrayR). `main` is the stable branch; `dev` contains maintenance changes. Use this repository's builds and GHCR image rather than the upstream install script.

## Build and run

Use the toolchain declared in `go.mod`:

```bash
go build -o XrayR .
./XrayR -c ./config.yml --check
./XrayR -c ./config.yml
```

Start from `release/config/config.yml.example`. The check command validates local files without contacting panels, requesting certificates or opening listeners. Panel-returned state is validated during startup. Prefer absolute paths for optional configuration files.

## Behavior

The official Xray Dispatcher handles routing and statistics. An outbound manager decorator applies XrayR policies, including custom routes, without replacing the concrete Dispatcher required by VLESS and Mux. Policy-managed connections disable splice.

Node bandwidth is shared across its users; user bandwidth is shared across that user's upload and download connections. Rates in configuration are Mbps, with zero meaning unlimited. Active token buckets receive user limit updates.

Automatic speed limits use the actual elapsed time between counter samples, including early collections during updates and delayed polls. A per-sample user index avoids repeated full-list scans and excludes obsolete account records.

Valid empty user arrays revoke all users. Invalid JSON, missing or null arrays remain errors. Failed responses do not commit ETags. Invalid rules return errors instead of terminating the process.

If user synchronization and its rollback both fail, the next poll rebuilds the validated cached node before fetching panel state. Core account diagnostics expose UID and operation, while keeping credential-bearing causes out of formatted errors.

Reload prepares the new configuration before closing the old instance. Activation failures restore cached node state without fetching panel data. A successful reload rebuilds the instance and interrupts existing connections.

Panel-driven node updates also recover cached state after teardown or installation failures. Incomplete cleanup is retried before further panel requests, allowing recovery during a panel outage. Persistent port conflicts or handler-removal failures must clear before recovery can complete.

Traffic is atomically collected into an in-memory pending queue. Failed reports retain their bytes; bytes arriving during a report belong to the next batch. Unconfirmed queues transfer across reloads for the same panel address, node type and node ID. Removed nodes' queues remain in the current process until that identity is added again. Crash durability is not provided. Ambiguous HTTP delivery can cause duplicate billing unless the panel supports idempotency.

Local device limits count active distinct source IPs. Reporting does not reset reservations. Redis admission uses an atomic Lua operation with expiring leases and active-session renewal. `GlobalDeviceLimitConfig.Namespace` defaults to the panel API host. Use a separate namespace per panel and consistent namespace/lease settings across its nodes; `Timeout > 0` and `Expiry >= 3` are required. `FailClosed` defaults to false: Redis failures allow admission with a warning; true rejects new connections whose limits cannot be checked.

Redis socket operations honor the earlier caller/configured deadline. A verified renewal denial emits a warning. `LeaseLossPolicy: allow` (default) retains existing connections; `disconnect` interrupts that IP's policy links on a renewal check after `LeaseLossGrace` seconds (default zero). Successful renewal resets the grace period. Transport errors do not revoke existing connections; `FailClosed` only governs new admissions. Temporary over-admission can still occur while leases expire and recover.

Pending admissions reserve local capacity without appearing online. Rejections and cancellations undo the reservation without extending a previously admitted IP's recent-activity timestamp.

Remote status, online-user and illegal-behavior reporting depend on each adapter. NewV2board currently implements configuration, user retrieval, traffic upload and rule retrieval; its other report methods are no-ops. Local enforcement remains available.

Panel errors expose node ID, operation, controlled error categories and HTTP status when available. API debug output records HTTP metadata only, without headers, query parameters or bodies. Original causes remain available through `errors.Is` / `errors.As`; do not log unwrapped causes directly.

### SSPanel custom configuration

`offset_port_node` accepts an integer or decimal integer string in 1–65535. Legacy string flags remain supported; flags such as `enable_vless` and `allow_insecure` also accept booleans or numeric `0/1`. `allow_insecure` is a client subscription setting and does not disable this node's TLS validation.

Use either `ws-opts` / `ws_opts` or `grpc-opts` / `grpc_opts`; specifying both aliases in one group is rejected. Nested `path` and `grpc-service-name` override legacy flat `path` and `servicename` when present. WebSocket headers, including Host, reach the transport without replacing the top-level host. TLS certificates remain configured through local `ControllerConfig.CertConfig`. SSPanel retains responsibility for plans, expiry and billing multipliers; the backend reports raw byte counts.

## Validation and release

```bash
bash scripts/test.sh
# On systems without race support:
XRAYR_RACE=0 bash scripts/test.sh
```

Race tests now use normal pointer checks throughout; the upgraded core no longer needs the old VLESS/Vision checkptr exemption.

Default tests use local HTTP/TCP fixtures and in-memory Redis. Legacy external-panel and live-ACME demonstrations require the explicit `integration` build tag and an independently configured test environment; the legacy controller demonstration waits for a process signal.

CI verifies pushes and PRs targeting `main` / `dev`, including race and Linux amd64/arm64 builds. Published releases produce archives, SHA256SUMS and `ghcr.io/albert-zhan/xrayr` images after verification. GeoIP/GeoSite assets come from the release's source commit. Private images require GHCR authentication.

CodeQL has `contents: read`, `actions: read` and `security-events: write` permissions. Public repositories scan automatically. Private repositories must [enable GitHub Code Security](https://docs.github.com/en/code-security/reference/code-scanning/troubleshoot-analysis-errors/private-repository-enablement), then set the Actions repository variable `ENABLE_CODEQL=true`, or select `run_codeql` for a one-time manual run. Otherwise the workflow explicitly reports that scanning was not performed. Enabled scan failures remain failures; the separate CI workflow always verifies the code.

See [README.md](README.md) for configuration and deployment details. Original attribution is retained. Licensed under [MPL 2.0](LICENSE).

## Upgrade notes

The pinned toolchain is Go 1.27.3. Xray-core v26.10.31 is pinned via release commit `a4a3dff5b20c` and its Go pseudo-version; `@latest` currently selects an older v1 tag. Docker and CI follow the same toolchain. MPTCP is disabled by default by the core and by the module default `godebug multipathtcp=0` for standard-library listeners such as temporary ACME servers; operating-system kernel updates remain a deployment responsibility.

Removed Shadowsocks `none`/`plain` ciphers, `DisableIVCheck: true`, unsupported Shadowsocks 2022 multi-user ChaCha20, and removed SRTP/TLS/UTP/WeChat/WireGuard transport headers return errors. Multi-user Shadowsocks 2022 supports AES-128/256. Migrate these old configurations before starting the upgraded build.

Freedom blocks private/loopback destinations by default. Set `ControllerConfig.AllowPrivateIP: true` explicitly when private-network proxying is required. Custom outbounds follow their own `finalRules`; the internal Shadowsocks-Plugin redirect permits only its required loopback destination.

Lego stays on the v4 API at v4.35.2 with this fork's certificate storage. The v5 account, key-format and API migration remains separate.

Managed TLS listeners use validated immutable certificate snapshots to avoid a race in the pinned core's background certificate/OCSP updater. The controller checks/renews certificates every `UpdatePeriodic` minutes, rebuilding a node when its certificate changes and interrupting existing connections. Core background OCSP updates are disabled. Custom TLS inbounds should explicitly use `oneTimeLoading: true` and reload configuration after certificate rotation.

The default build includes all DNS providers. An optional `GOFLAGS=-tags=dns_light bash scripts/build.sh dist/XrayR-light` build includes only `alidns`, `cloudflare` and `dnspod`; HTTP/TLS challenges remain available. Other providers require a full build. Test the light variant with `go test -tags=dns_light ./...`.

CI scans the built binary with pinned govulncheck and rejects new ID/module/version matches relative to an explicit baseline. A baseline is not proof of runtime exploitability or remediation. Reports are uploaded as workflow artifacts. See [security checks](security/README.md).
