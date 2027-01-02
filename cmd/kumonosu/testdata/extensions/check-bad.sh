#!/bin/sh
if [ "$1" = "--describe" ]; then
  printf '%s' '{"v":"kumonosu.extension/v1","name":"bad","version":"0.11.0"}'
  exit 0
fi
cat >/dev/null
printf '%s' '{"v":"kumonosu.cli/v1","inferred_keywords":"not-an-array"}'
