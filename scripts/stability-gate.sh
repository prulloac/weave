#!/usr/bin/env bash
# Report the 1.0 stability window for prulloac/kumonosu.
# Usage: ./scripts/stability-gate.sh [window-start-date]
set -euo pipefail

repo="${KUMONOSU_REPO:-prulloac/kumonosu}"
start="${1:-${STABILITY_START:-2026-11-25}}"
today="${STABILITY_TODAY:-$(date -u +%F)}"

to_days() {
  awk -v value="$1" '
    function leap(year) {
      return (year % 4 == 0 && year % 100 != 0) || year % 400 == 0
    }
    function days_in_month(year, month) {
      if (month == 2) return leap(year) ? 29 : 28
      if (month == 4 || month == 6 || month == 9 || month == 11) return 30
      return 31
    }
    BEGIN {
      if (value !~ /^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]$/) {
        print "stability-gate: invalid date: " value > "/dev/stderr"
        exit 2
      }
      split(value, parts, "-")
      year = parts[1] + 0
      month = parts[2] + 0
      day = parts[3] + 0
      if (month < 1 || month > 12 || day < 1 || day > days_in_month(year, month)) {
        print "stability-gate: invalid date: " value > "/dev/stderr"
        exit 2
      }
      adjusted_year = year
      adjusted_month = month
      if (adjusted_month <= 2) {
        adjusted_year--
        adjusted_month += 12
      }
      era = int(adjusted_year / 400)
      year_of_era = adjusted_year - era * 400
      day_of_year = int((153 * (adjusted_month - 3) + 2) / 5) + day - 1
      day_of_era = year_of_era * 365 + int(year_of_era / 4) - int(year_of_era / 100) + day_of_year
      print era * 146097 + day_of_era - 719468
    }
  ' /dev/null
}

if ! command -v gh >/dev/null 2>&1; then
  echo "stability-gate: gh CLI is required" >&2
  exit 2
fi

start_epoch="$(to_days "$start")"
today_epoch="$(to_days "$today")"
days=$(( today_epoch - start_epoch ))

open="$(gh issue list -R "$repo" --label confirmed-defect --state open --json number --jq 'length')"
echo "repository:   $repo"
echo "window start: $start"
echo "evaluated:    $today"
echo "days elapsed: $days"
echo "open confirmed defects: $open"

if [ "$open" -gt 0 ]; then
  echo "status: blocked — close or fix open confirmed defects first"
  exit 1
fi
if [ "$days" -lt 30 ]; then
  remaining=$(( 30 - days ))
  echo "status: not eligible — $remaining day(s) remaining"
  exit 1
fi
echo "status: eligible — confirm no private security defect reset the window"
