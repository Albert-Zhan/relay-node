#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

# Scan the actual release-style binary without constructing the full DNS SDK
# source call graph. A failed/killed scanner stops here, before baseline checks.
binary="${1:-dist/XrayR}"
mkdir -p dist/security
if [[ -n "${GOVULNCHECK:-}" ]]; then
  scanner="$GOVULNCHECK"
else
  mkdir -p dist/tools
  GOBIN="$PWD/dist/tools" go install golang.org/x/vuln/cmd/govulncheck@v1.9.0
  scanner="$PWD/dist/tools/govulncheck"
fi
"$scanner" -mode=binary -scan=symbol -json "$binary" > dist/security/govulncheck.json
python3 scripts/check-vulnerabilities.py dist/security/govulncheck.json security/vuln-baseline.json
