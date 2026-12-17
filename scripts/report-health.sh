#!/bin/bash
# Logs tunnel-client readiness and polling state (loopback only, no secrets)
# so they can be checked from the deploy logs. Runs every 5 minutes.
get() {
  exec 3<>/dev/tcp/127.0.0.1/8081 || return 1
  printf 'GET %s HTTP/1.0\r\nHost: 127.0.0.1\r\n\r\n' "$1" >&3
  cat <&3; exec 3>&-
}
sleep 20
while true; do
  r=$(get /readyz 2>/dev/null | head -1 | tr -d '\r')
  c=$(get /health/control-plane 2>/dev/null | tail -1 | grep -o '"status":"[^"]*"\|"state":"[^"]*"\|"consecutive_failures":[0-9]*\|"reason_code":"[^"]*"' | tr '\n' ' ')
  echo "[health-report] readyz='${r}' control-plane: ${c}"
  sleep 300
done
