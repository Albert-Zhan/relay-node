# XrayR for SSPanel

[中文](README.md) · [Documentation](docs/README.md)

[Panel Admin](https://github.com/Albert-Zhan/xrayR/tree/dev/panel-admin) is an independent Go / React administration app for nodes, users and limits, with a compatible node API. Deployment instructions are in its README.

An SSPanel-only node backend built on Xray-core. The panel supplies the protocol, listening port, transport and users; XrayR enforces limits and reports traffic and online IPs.

This branch follows the official SSPanel `master` WebAPI. Its new configuration format replaces the old multi-panel schema. Read the [migration guide](docs/migration.md) before upgrading.

Supported node sorts are SS2022 (`1`, AES-128/AES-256), VMess (`11`) and Trojan (`14`). Traditional multi-port Shadowsocks (`0`) and TUIC (`2`) are deferred and produce explicit startup errors. Removed `h2/http` transports produce migration guidance. Panel Admin provides custom VLESS support over TCP/RAW, WebSocket, gRPC, HTTPUpgrade and XHTTP, with TLS / REALITY, Vision and optional VLESS Encryption. These extensions require matching client exports; see [the panel guide](https://github.com/Albert-Zhan/xrayR/blob/dev/panel-admin/README.md).

## Quick start

Build with the toolchain declared in [go.mod](https://github.com/Albert-Zhan/xrayR/blob/dev/go.mod):

```bash
git clone --branch dev https://github.com/Albert-Zhan/xrayR.git
cd xrayR
bash scripts/build.sh
./dist/XrayR init
```

Edit the generated `config.yml`:

```yaml
ApiHost: https://panel.example.com
ApiKey: CHANGE_ME
NodeID: 1
```

Configure the protocol, backend listening port and transport in SSPanel. TLS listeners load `certs/<NodeID>/fullchain.pem` and `privkey.pem` beside the configuration file by default. SS2022 and plain VMess need no certificate.

```bash
./dist/XrayR -c config.yml --check
./dist/XrayR -c config.yml
```

`--check` validates local configuration and base core settings without contacting the panel. Normal startup validates the panel node, users and required certificates.

Use `XrayR init --full --output backend.yml` for an optional backend reference. Existing files are never overwritten. Multiple nodes use a `Nodes` list of the same three connection fields.

See [deployment](docs/deployment.md), [configuration](docs/configuration.md), [SSPanel integration](docs/sspanel.md), [usage](docs/usage.md), [troubleshooting](docs/troubleshooting.md) and the [security baseline](security/README.md). Most detailed documentation is currently in Chinese.

The traffic retry queue is in memory. Reloading or rebuilding listeners interrupts existing connections. Verify real forwarding and panel accounting before deployment.

Licensed under [MPL-2.0](LICENSE). Thanks to XrayR, Xray-core, SSPanel-UIM and their dependency maintainers.
