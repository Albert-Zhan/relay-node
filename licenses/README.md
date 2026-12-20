# Optional AnyTLS dependencies

| Dependency | Version | License notice |
| --- | --- | --- |
| github.com/sagernet/sing-box | v1.14.10 | [GPL-3.0-or-later](sing-box.LICENSE) |
| github.com/anytls/sing-anytls | v0.0.13 with [stream close fix](https://github.com/missuo/sing-anytls/commit/f03c53aa244be68a825ae443d10232d1f1da39ab) | [GPL-3.0-or-later](sing-anytls.LICENSE) |
| github.com/sagernet/sing | v0.9.7-0.20261215065025-7151e5119da6 | [GPL-3.0-or-later](sing.LICENSE) |

The [GPL version 3 text](GPL-3.0.txt) accompanies these notices. These dependencies are linked only by the optional `with_anytls` build. See [AnyTLS distribution guidance](../docs/anytls.md#依赖与分发), the pinned versions in `go.mod`, and dependency checksums in `go.sum`.
