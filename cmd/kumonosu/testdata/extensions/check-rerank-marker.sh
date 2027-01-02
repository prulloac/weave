#!/bin/sh
if [ "$1" = "--describe" ]; then
  printf '%s' '{"v":"kumonosu.extension/v1","name":"rerank","version":"0.11.0","protocols":["kumonosu.cli/v1"],"roles":["rerank"]}'
  exit 0
fi
cat >/dev/null
if [ -n "$TEST_MARKER" ]; then
  printf 'invoked\n' >> "$TEST_MARKER"
fi
printf '%s' '{"v":"kumonosu.cli/v1","ranked_candidates":[{"id":"docs/adr-004.md","rerank_score":0.9},{"id":"docs/adr-001.md","rerank_score":0.1}]}'
