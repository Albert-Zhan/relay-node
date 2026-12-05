# RelayNode dependency patches

Source: https://github.com/anytls/sing-anytls, version v0.0.13.

Original module checksum: `h1:FL+krjOmwpYYLpl5rrV/BrzDMfxbi05YgIQh+NAA37c=`.

The original GPL-3.0-or-later license is retained. The root module uses a local `replace` so these fixes are reproducible in normal builds, cross builds and Docker.

Changes from v0.0.13:

- Synchronize stream close errors with concurrent reads and writes.
- Synchronize installation and consumption of the stream pool callback, including closure before callback installation.
- Use an atomic negotiated protocol version and hold the connection lock when ending client write buffering.

`session/close_race_test.go` covers concurrent I/O, close notifications and late callback installation. Run `go test -race github.com/anytls/sing-anytls/session` from the RelayNode root. Root CI runs this alongside the adapter's TLS interoperability and lifecycle tests when `with_anytls` is enabled.
