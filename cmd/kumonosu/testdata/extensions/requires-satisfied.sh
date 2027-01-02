#!/bin/sh
if [ "$1" = "--describe" ]; then
printf '%s' '{"v":"kumonosu.extension/v1","name":"satisfied","version":"0.1.0","requires":[{"name":"kumonosu","min_version":"0.8.0"}]}'
exit 0
fi
cat >/dev/null
printf '%s' '{"v":"kumonosu.cli/v1","inferred_keywords":["gate"]}'
