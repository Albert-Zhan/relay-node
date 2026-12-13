# RelayNode · Licensed edition

[中文](README.md) · [Quick start](#quick-start) · [Supported protocols](#supported-protocols) · [Operations](#operations) · [Documentation in Chinese](docs/README.md) · [Standard edition](https://github.com/Albert-Zhan/relay-node/blob/main/README-en.md)

RelayNode runs on the server that handles client connections. It gets protocols, ports, user permissions and routing rules from [RelayPanel](https://github.com/Albert-Zhan/relay-panel) through the v1 node API. It uses Xray-core to forward traffic, enforces rate limits, audits destinations and reports usage, active IPs and runtime status.

**The licensed edition (`licensed`)** requires a `LicenseCode` from the [license server](https://github.com/Albert-Zhan/license-server) and a separate `ApiKey` from RelayPanel for each node. All nodes in one process share the license code. Both editions offer an optional [AnyTLS build](docs/anytls.md).

## Quick start

[Create a node in RelayPanel](https://github.com/Albert-Zhan/relay-panel/blob/main/README.md#节点接入). [Bind a certificate](docs/certificates.md) in the panel for Trojan, Hysteria2, AnyTLS and VMess or VLESS with conventional TLS. REALITY and SS2022 work without a certificate binding.

**Check the panel address first.** Use a direct `ApiHost` with no CDN proxy or redirects. [Register every IPv4 and IPv6 address](docs/configuration.md#面板地址与授权) that the hostname resolves to. When changing addresses, update the license binding before restarting the node.

### 1. Get the Linux binary

**If you have an archive**, choose the licensed edition for your architecture. The base filenames are `relay-node-linux-64.zip` for amd64 and `relay-node-linux-arm64-v8a.zip` for arm64. AnyTLS archives end in `-anytls.zip`. Verify the checksum, extract the archive and enter the directory containing `relay-node` and `config.yml`. Continue with step 2.

**Building from source.** Install Git, Bash and [Go 1.27](https://github.com/Albert-Zhan/relay-node/blob/licensed/go.mod). Replace the license URL below with your service’s HTTPS origin. Set `PUBLIC_KEY` to the Ed25519 public key from that service. Keep the signing key on the license server. To include AnyTLS, replace the build command with `BUILD_TAGS=with_anytls bash scripts/build.sh`.

```bash
git clone --branch licensed https://github.com/Albert-Zhan/relay-node.git
cd relay-node
export RELAY_NODE_LICENSE_URL=https://license.example.com
export RELAY_NODE_LICENSE_PUBLIC_KEY="$PUBLIC_KEY"
bash scripts/build.sh
cd dist
./relay-node init
```

`init` creates a minimal configuration in the current directory and refuses to overwrite existing files. Run the remaining commands from the directory containing the binary.

### 2. Configure panel access

Run `./relay-node version` to check the build. For AnyTLS, look for `anytls=true`. Edit `config.yml` and replace the example values.

```yaml
LicenseCode: ""
ApiHost: https://node.example.com
ApiKey: CHANGE_ME
NodeID: 1
```

- `LicenseCode` is required. Replace the empty string with your license code. Restart the process after changing it.
- Set `ApiHost` to the HTTPS origin of the panel’s node API. Omit the `/api/node/v1` path. HTTP is allowed only on loopback addresses.
- Copy `ApiKey` and `NodeID` from the same node in RelayPanel. Make sure the service account owns the file and run `chmod 600 config.yml`. For multiple nodes, use the [`Nodes` list](docs/configuration.md#多节点).

### 3. Validate, run preflight and start

Run each command only after the preceding one succeeds. **Stop any instance using the same `StateDir` before running preflight.** Use the actual service account and persistent directories.

```bash
./relay-node -c config.yml --check &&
  ./relay-node -c config.yml --preflight &&
  ./relay-node -c config.yml
```

| Stage | What to check |
| --- | --- |
| `--check` | Validates local configuration and license code format offline. |
| `--preflight` | Checks the license online, panel access, remote configuration, certificates, rules, Geo resources and the SQLite queue. Writes to local storage without opening client ports. |
| Foreground run | Confirm that the node is listening and has applied user permissions in RelayPanel. Connect an authorized client, generate traffic and check usage and pending batches. |

## Supported protocols

| Protocol | Transport | Security and features |
| --- | --- | --- |
| VLESS | TCP/RAW, WebSocket, gRPC, HTTPUpgrade, XHTTP | TLS, REALITY, Vision and VLESS Encryption. See [supported combinations](docs/relaypanel.md#relaypanel-的-vless-扩展). |
| VMess | TCP/RAW, WebSocket, gRPC, HTTPUpgrade, XHTTP | Optional TLS |
| Trojan | TCP/RAW, WebSocket, gRPC, HTTPUpgrade, XHTTP | TLS required |
| Hysteria2 | QUIC over UDP | TLS, multi-user authentication, optional Salamander |
| AnyTLS | TCP/RAW | TLS, session reuse and UDP-over-TCP. Requires `with_anytls`. |
| SS2022 | TCP and UDP | AES-128 or AES-256, multiple users |

REALITY supports TCP/RAW, gRPC and XHTTP only. Legacy multi-port Shadowsocks, TUIC, `h2/http` transports and `security: xtls` are unsupported. Before deploying Hysteria2, review the [known upstream race during UDP shutdown](docs/deployment.md#hy2-已知限制).

## Operations

- **Service setup.** Use [systemd](docs/deployment.md#systemd) or [Docker Compose](docs/deployment.md#docker-compose). Persist [the queue, certificates and Geo cache](docs/deployment.md#持久化与备份). The queue defaults to `data/` beside the configuration file.
- **Upgrades.** Drain pending traffic and audit batches, then back up the configuration and SQLite state. Follow the [node API v1 migration guide](docs/deployment.md#升级到节点-api-v1) to upgrade the panel and node together. Support for `/mod_mu` and local `Backend.CertConfig` has been removed.
- **Connection issues.** Check [runtime status and applied configuration](docs/reliability.md#状态与应用确认), then [troubleshoot](docs/troubleshooting.md) licensing, panel access, certificates and listeners. For an optional relay entry point, see the [RelayForward guide](https://github.com/Albert-Zhan/relay-infrastructure/blob/main/docs/forward.md).

## Development and license

Run `bash scripts/test.sh` and `bash scripts/security.sh` from the source root. See [Contributing](https://github.com/Albert-Zhan/relay-node/blob/licensed/CONTRIBUTING.md) and the [mock panel](https://github.com/Albert-Zhan/relay-node/blob/licensed/dev/README.md).

RelayNode uses [MPL-2.0](LICENSE). Thanks to the maintainers of XrayR, Xray-core and SSPanel-UIM. AnyTLS builds link sing-anytls and sing under GPL-3.0-or-later. Review the [dependency notices](licenses/README.md) and [distribution guidance](docs/anytls.md#依赖与分发) before distribution.
