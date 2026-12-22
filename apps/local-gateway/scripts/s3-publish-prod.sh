#!/bin/bash
docker run --rm --env-file /Users/jecky/Documents/git/gateclaw/gateai_aicp/apps/local-gateway/.env.prod \
  -v /Users/jecky/Documents/git/gateclaw/gateai_aicp/apps/local-gateway/dist/bin:/app/bin \
  --name codriver-gateway \
  codriver-gateway:latest \
  /app/bin/codriver-gateway publish