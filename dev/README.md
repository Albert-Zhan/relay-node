# Local development

This setup runs XrayR against a small local NewV2board-compatible mock, so a
real panel is not required.

## Layout

```text
dev/
  config.yml             Local XrayR configuration
  traffic.json           Example traffic-report payload
tools/
  mockpanel/
    main.go               Mock panel HTTP server
```

## Start

Open two PowerShell terminals in the repository root.

Terminal 1 starts the mock panel:

```powershell
go run ./tools/mockpanel
```

Terminal 2 starts XrayR:

```powershell
go run . -c ./dev/config.yml
```

The mock panel listens at `127.0.0.1:9897`. XrayR creates a VLESS TCP REALITY
inbound at `127.0.0.1:10086` with this development user:

```text
Address:     127.0.0.1
Port:        10086
UUID:        11111111-1111-4111-8111-111111111111
Flow:        xtls-rprx-vision
Network:     tcp
Security:    reality
Server name: www.microsoft.com
Public key:  dQMYcCT1g0DIPHIANhy4aUgk8WAMv5iYnPRgXw_mew0
Short ID:    0123456789abcdef
Fingerprint: chrome
```

Flags can override the mock defaults:

```powershell
go run ./tools/mockpanel -listen 127.0.0.1:9897 -node-id 1 -token dev-token
```

## Check the panel API with curl

Use `curl.exe` in PowerShell to avoid its `curl` alias behavior.

```powershell
curl.exe "http://127.0.0.1:9897/healthz"
curl.exe "http://127.0.0.1:9897/api/v1/server/UniProxy/config?node_id=1&node_type=vless&token=dev-token"
curl.exe "http://127.0.0.1:9897/api/v1/server/UniProxy/user?node_id=1&node_type=vless&token=dev-token"
curl.exe -X POST -H "Content-Type: application/json" --data-binary "@dev/traffic.json" "http://127.0.0.1:9897/api/v1/server/UniProxy/push?node_id=1&node_type=vless&token=dev-token"
```

## Debug

For GoLand, debug the repository root package and set program arguments to:

```text
-c ./dev/config.yml
```

With Delve installed:

```powershell
dlv debug . -- -c ./dev/config.yml
```

Useful breakpoint locations include `api/newV2board/v2board.go` for panel
requests and `service/controller/controller.go` for startup, refresh, traffic,
and online-user reporting.

To produce real traffic, connect an Xray-compatible client to the VLESS inbound,
let that client expose a local SOCKS5 port such as `127.0.0.1:10808`, and run:

```powershell
curl.exe --proxy socks5h://127.0.0.1:10808 https://example.com
```

The mock panel logs traffic reported to the `push` endpoint.


## Regression checks

Run from the repository root (Bash / Git Bash):

```bash
bash scripts/test.sh
```

Default tests create isolated local HTTP/TCP servers and an in-memory Redis.
They do not need the manually started mock, panel credentials or ACME services.
Go's race detector requires a supported native target and C compiler; use
`XRAYR_RACE=0 bash scripts/test.sh` when unavailable.

The legacy external-panel and live-certificate demonstrations use the
`integration` build tag and require their own explicit test configuration. Do not
run the entire legacy integration suite as an unattended CI job.

Local configuration checking:

```powershell
go run . -c ./dev/config.yml --check
```

The development REALITY key and user are public fixtures for loopback testing.
Replace them before deploying a node. The mock omits tokens from request logs.
