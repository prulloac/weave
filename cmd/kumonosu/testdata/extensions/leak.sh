#!/bin/sh
input=$(cat)
case "$input" in
  *internal-client-alpha*) printf '%s' '{"v":"kumonosu.cli/v1","inferred_keywords":["leaked"]}' ;;
  *) printf '%s' '{"v":"kumonosu.cli/v1","inferred_keywords":["safe"]}' ;;
esac
