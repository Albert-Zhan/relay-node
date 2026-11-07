# XrayR

[中文](README.md) · [Documentation index](docs/README.md)

An independently maintained fork of [XrayR-project/XrayR](https://github.com/XrayR-project/XrayR). It connects panels to Xray-core and manages multiple nodes in one process, including user synchronization, accounting, bandwidth limits, source-IP limits, rules and certificates.

Maintenance changes are validated on `dev`. Use documentation from the same branch or release as your executable. Upstream installation scripts install the upstream project.

## Quick start

Install the toolchain declared in [go.mod](https://github.com/Albert-Zhan/xrayR/blob/dev/go.mod), then run:

```bash
git clone --branch dev https://github.com/Albert-Zhan/xrayR.git
cd xrayR
bash scripts/build.sh
./dist/XrayR init
```

Edit the panel URL, API key, node ID and protocol. Configure certificates for TLS nodes. SSPanel node ports and transport settings belong in the panel's `custom_config`.

`init` generates the minimal `sspanel-tls` profile by default. Use `--profile sspanel-ss2022` or `--profile sspanel-reality` for those setups, and `--output node.yml` to choose a different file. Existing files are never overwritten. REALITY initialization generates a fresh private key and Short ID, and prints the corresponding public key for the panel subscription. Advanced settings remain in [the full example](release/config/config.full.yml.example).

```bash
./dist/XrayR -c ./config.yml --check
./dist/XrayR -c ./config.yml
./dist/XrayR version
```

`--check` validates local configuration and referenced core configuration files. It does not fetch panel state, request managed certificates or open node listeners. Startup still validates panel data, managed certificate pairs and listener availability.

## Guides

The detailed operator guides are currently in Chinese; commands and configuration keys use their original spelling.

| Topic | Guide |
| --- | --- |
| Commands, reload, shutdown and accounting behavior | [Usage](docs/usage.md) |
| Build, release archives, systemd, Docker and upgrades | [Deployment](docs/deployment.md) |
| Panel, node, certificate and limiter fields | [Configuration reference](docs/configuration.md) |
| SSPanel settings and protocol examples | [SSPanel integration](docs/sspanel.md) |
| Connectivity, certificates and reporting failures | [Troubleshooting](docs/troubleshooting.md) |
| Development, tests and releases | [Contributing (source repository)](https://github.com/Albert-Zhan/xrayR/blob/dev/CONTRIBUTING.md) |
| Binary vulnerability scans and baseline policy | [Security checks](security/README.md) |

## Deployment

For Linux, build a local image and mount your configuration directory:

```bash
docker build --build-arg VERSION=dev -t xrayr:local .
docker run --rm --network host -v /etc/XrayR:/etc/XrayR xrayr:local --check
docker run -d --name xrayr --restart unless-stopped --stop-timeout 90 --network host -v /etc/XrayR:/etc/XrayR xrayr:local
```

Create `/etc/XrayR/config.yml` first; host paths referenced in it must also exist inside the container. Published releases can provide ZIP archives and GHCR images after their workflows succeed. See the actual release assets and image tags rather than assuming a tag exists.

## Behavior and scope

Adapters include SSPanel, NewV2board/V2board, PMpanel, Proxypanel, V2RaySocks, GoV2Panel and BunPanel. Remote reporting capabilities vary by adapter. Protocols include VMess, VLESS, Trojan and Shadowsocks, with AES-128/256 Shadowsocks 2022 multi-user support. Linux amd64/arm64 are the continuous build targets.

Local speed/device settings of zero do not override the panel. An effective limit of zero means unlimited. Node bandwidth is shared across users; each user's upload and download connections share its user bucket. Freedom blocks private/loopback destinations unless explicitly allowed.

Reloads and node reconstruction interrupt connections. Unconfirmed traffic stays in memory and may be lost on a crash; ambiguous HTTP delivery may cause duplicate billing. User removal prevents new admissions but does not immediately terminate every existing connection. Redis `LeaseLossPolicy: disconnect` specifically revokes links after a verified renewal denial and configured grace period; its default is `allow`.

Managed TLS certificates are immutable listener snapshots. The controller checks them every `UpdatePeriodic` minutes and rebuilds a changed node. Its background OCSP updater is disabled. Custom TLS inbounds should set `oneTimeLoading: true` and reload after rotation.

Licensed under [MPL 2.0](LICENSE). Original attribution is retained.
