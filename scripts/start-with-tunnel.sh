#!/bin/sh
# Runs garmin-mcp (loopback only) and OpenAI tunnel-client side by side.
# If either process exits, the container exits so Railway restarts both.
set -eu

TC_BIN=./.tunnel/tunnel-client-runtime
[ -x "$TC_BIN" ] || { echo "tunnel-client missing (build step did not run)" >&2; exit 1; }

# tunnel-client reads CONTROL_PLANE_API_KEY; reuse the existing OPENAI_API_KEY.
export CONTROL_PLANE_API_KEY="$OPENAI_API_KEY"
# CONTROL_PLANE_TUNNEL_ID and MCP_SERVER_URL are read directly from the environment.

./out --http --host 127.0.0.1 --port 8491 &
MCP_PID=$!

"$TC_BIN" run --health.listen-addr 127.0.0.1:8081 &
TC_PID=$!

bash scripts/report-health.sh &
REPORT_PID=$!

trap 'kill $MCP_PID $TC_PID $REPORT_PID 2>/dev/null || true' TERM INT
# POSIX sh has no `wait -n`: poll until either process dies.
while kill -0 "$MCP_PID" 2>/dev/null && kill -0 "$TC_PID" 2>/dev/null; do sleep 2; done
kill "$MCP_PID" "$TC_PID" "$REPORT_PID" 2>/dev/null || true
exit 1
