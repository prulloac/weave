#!/bin/sh
if [ "$1" = "--describe" ]; then
printf '%s' '{"v":"kumonosu.extension/v1","name":"needshelper","version":"0.1.0","requires":[{"name":"helper","min_version":"0.1.0"}]}'
exit 0
fi
cat >/dev/null
printf '%s' '{"v":"kumonosu.cli/v1","inferred_keywords":["gate"]}'
