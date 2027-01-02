#!/bin/sh
if [ "$1" = "--describe" ]; then
printf '%s' '{"v":"kumonosu.extension/v1","name":"helper","version":"0.2.0"}'
exit 0
fi
cat >/dev/null
printf '%s' '{"v":"kumonosu.cli/v1","inferred_keywords":["helper"]}'
