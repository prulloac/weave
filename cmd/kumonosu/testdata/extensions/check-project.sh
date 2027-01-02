#!/bin/sh
if [ "$1" = "--describe" ]; then
  printf '%s' '{"v":"kumonosu.extension/v1","name":"code","version":"0.11.0","analysis_modes":["project"]}'
  exit 0
fi
cat >/dev/null
printf '%s' '{"v":"kumonosu.cli/v1","documents":[{"id":"src/main.go","title":"main"}],"relations":[]}'
