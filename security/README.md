# 漏洞检查与基线

[项目首页](../README.md) · [操作文档](../docs/README.md)

执行 `bash scripts/test.sh` 构建后，运行 `bash scripts/security.sh`。脚本安装固定的 govulncheck v1.9.0，也可通过 `GOVULNCHECK=/path/to/govulncheck` 使用已安装的相同版本。

扫描实际构建的二进制，避免完整云 DNS SDK 源码调用图的高内存开销。扫描器失败或被终止时，脚本立即失败，不会把不完整输出视为通过。扫描结果必须包含二进制符号扫描配置和 SBOM。CI 上传 `dist/security/govulncheck.json` 供检查。

`vuln-baseline.json` 记录现有二进制的已知符号匹配，以公告 ID、模块路径、版本三项精确匹配。新增公告或依赖版本变化后出现的匹配都会使 CI 失败；未再出现的匹配会计数提示。仅依赖模块或包存在、没有符号匹配的记录不进入基线。

二进制符号匹配不提供完整的源码调用链，接口调用、反射、DNS 服务商注册和多平台代码可能造成保守匹配。基线只表示已有待跟踪项，不意味着已证明可利用、风险已接受或漏洞已经修复。对具体部署应结合启用的协议、DNS 服务商和配置进一步判断。完整源码分析可在资源充足的环境中另外执行。

新增匹配出现后，先查看对应 Go 公告及调用条件，优先更新依赖或移除相关组件；不能只为让 CI 变绿自动重建基线。如需记录确实尚未解决的已有项，显式运行：

```bash
python3 scripts/check-vulnerabilities.py dist/security/govulncheck.json security/vuln-baseline.json --update-baseline
```

检查并说明基线差异后再提交。基线更新不会由 CI 自动执行。默认完整 DNS 构建和 `dns_light` 构建应分别验证；精简构建会自然减少部分符号及其匹配，但不代替可达性分析。

当前基线仅有 `GO-2026-5932` / `golang.org/x/crypto v0.58.0` 的 OpenPGP 通配匹配。`go mod why golang.org/x/crypto/openpgp` 显示项目不需要该包，二进制扫描仍给出通配记录，因此保守保留并标注待核对。不能将通配记录直接视为真实调用链，也不为消除此记录而盲目更新到删除包的非稳定提交。
