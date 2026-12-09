#!/bin/sh
# Fails when the statement coverage of the module's internal/ packages, read
# from a Go coverage profile, is below a minimum percentage.
# Usage: cover-check.sh <profile> <module path> <minimum percent>
set -eu

profile=$1
prefix="$2/internal/"
min=$3

[ -f "$profile" ] || { echo "cover-check: $profile not found, run 'make test' first" >&2; exit 1; }

# A block is listed once per test binary that compiles it; it counts as
# covered when any of them hit it.
awk -v prefix="$prefix" -v min="$min" '
	index($1, prefix) == 1 { stmts[$1] = $2; if ($3 > 0) hit[$1] = 1 }
	END {
		for (b in stmts) { total += stmts[b]; if (b in hit) covered += stmts[b] }
		if (total == 0) { print "cover-check: no statements in internal/ yet, passing"; exit 0 }
		pct = 100 * covered / total
		printf "cover-check: internal/ coverage %.1f%% (minimum %d%%)\n", pct, min
		if (pct < min) { print "cover-check: FAIL, coverage below the minimum"; exit 1 }
	}
' "$profile"
