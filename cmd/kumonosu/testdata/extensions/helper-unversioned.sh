#!/bin/sh
if [ "$1" = "--describe" ]; then
printf '%s' '{"v":"kumonosu.extension/v1","name":"helper"}'
exit 0
fi
cat >/dev/null
printf '%s' '{"v":"kumonosu.cli/v1","inferred_keywords":["helper"]}'
