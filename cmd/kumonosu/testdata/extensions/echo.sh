#!/bin/sh
cat >/dev/null
if [ -n "$KUMONOSU_EXT_MARKER" ]; then
  echo invoked >> "$KUMONOSU_EXT_MARKER"
fi
printf '%s' '{"v":"kumonosu.cli/v1","inferred_keywords":["enriched","sqlite","ALPHA"],"custom_metadata":{"summary":"enriched"}}'
