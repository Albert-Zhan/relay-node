# 漏洞检查

[项目首页](../README.md) · [贡献指南（在线）](https://github.com/Albert-Zhan/relay-node/blob/main/CONTRIBUTING.md)

构建后运行 `bash scripts/security.sh`。脚本使用 govulncheck v1.9.0 扫描二进制符号，也可通过 `GOVULNCHECK=/path/to/govulncheck` 指定已安装版本。结果写入 `dist/security/govulncheck.json`，CI 将其作为产物上传。

扫描器错误或不完整的结果会使检查失败。有效结果与 [vuln-baseline.json](vuln-baseline.json) 对比，以公告 ID、模块路径和版本精确匹配；新增符号匹配会使 CI 失败。

基线记录待核对的符号匹配，不代表漏洞已修复或已证明可利用。二进制扫描缺少完整调用链，需结合启用的协议、DNS 服务商和配置判断。条目以 JSON 文件为准。

依赖变更或新增公告产生匹配后，先核对公告及调用条件。确需记录尚未解决的项时，手动更新并在 PR 说明依据：

```bash
python3 scripts/check-vulnerabilities.py dist/security/govulncheck.json security/vuln-baseline.json --update-baseline
```

CI 不自动修改基线。扫描指定构建时，将对应二进制路径传给 `bash scripts/security.sh`。默认构建与 `with_anytls` 构建应分别验证，脚本每次会覆盖上次的 JSON 报告。
