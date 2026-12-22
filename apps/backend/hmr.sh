NACOS_ENABLED=false air \
  --build.cmd "go build -o ./tmp/gateai_aicp gateai_aicp.go" \
  --build.entrypoint "./tmp/gateai_aicp" \
  -- -f etc/aicp-local.yaml