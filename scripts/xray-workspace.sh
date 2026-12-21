#!/bin/sh
# Temporary HY2 race backport. Upstream b813aa5f also removes the feature
# interfaces used by our policy dispatcher. Remove this when porting that API.
# Only touch a private build workspace, never the source tree or module cache.
set -eu
root=$PWD
work=${1:?empty build directory required}
(cd "$work" && GOWORK=off go work init "$root")
export GOWORK="$work/go.work"
if [ -f vendor/modules.txt ]; then
    # Offline source archive.
    cp -R vendor "$work/"
    { echo '## workspace'; cat vendor/modules.txt; } > "$work/vendor/modules.txt"
else
    go work vendor
fi
file="$work/vendor/github.com/xtls/xray-core/transport/internet/hysteria/conn.go"
expected=d14c8699bc3c749ee0d186faebc0c8ae1fe56813854bfefc2c4d777fb6258c72
if command -v sha256sum >/dev/null 2>&1; then
    digest=$(sha256sum "$file")
else
    digest=$(shasum -a 256 "$file")
fi
if [ "${digest%% *}" != "$expected" ]; then
    echo 'Xray HY2 source changed. Review and retire the UDP race backport before building.' >&2
    exit 1
fi
# Both reads outside the session manager lock must synchronize with close.
# Keep map/channel ownership and the pinned core's user context unchanged.
sed -e '/^[[:space:]]*"sync"$/a\
    "sync/atomic"
' -e 's/closed bool/closed atomic.Bool/' \
  -e 's/if c.closed {/if c.closed.Load() {/' \
  -e 's/if !udpConn.closed {/if !udpConn.closed.Swap(true) {/' \
  -e '/udpConn.closed = true/d' \
  -e 's/if m.closed {/if m.closed.Load() {/' \
  -e 's/m.closed = true/m.closed.Store(true)/' "$file" > "$file.tmp"
gofmt -w "$file.tmp"
mv "$file.tmp" "$file"
