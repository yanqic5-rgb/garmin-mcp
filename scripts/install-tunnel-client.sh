#!/bin/sh
# Build-time: download the official tunnel-client runtime, verify its pinned
# checksum, and place it at .tunnel/tunnel-client-runtime (shipped with the app).
set -eu

TC_VERSION=0.0.23
TC_ZIP="tunnel-client-runtime-v${TC_VERSION}-linux-amd64.zip"
TC_SHA256=0283587a666e73943e6c1ecfc650e8b63eafa57aa1bd5a87aa6623d531bc8cbd

[ "$(uname -m)" = "x86_64" ] || { echo "unsupported arch $(uname -m)" >&2; exit 1; }
mkdir -p .tunnel
curl -fsSL -o ".tunnel/$TC_ZIP" \
  "https://github.com/openai/tunnel-client/releases/download/v${TC_VERSION}/${TC_ZIP}"
echo "$TC_SHA256  .tunnel/$TC_ZIP" | sha256sum -c -
python3 -c "import zipfile; zipfile.ZipFile('.tunnel/$TC_ZIP').extract('tunnel-client-runtime', '.tunnel')"
chmod +x .tunnel/tunnel-client-runtime
rm ".tunnel/$TC_ZIP"
