#!/usr/bin/env bash
# Prints the paths on stdin that a Tier 1 pattern matches, one a line.
#
# Usage: scripts/tier1-match.sh <patterns-file> < changed-files
#
# The sign-off workflow fetches this script and the pattern list from main
# and feeds it the files a pull request changes. It is deliberately small:
# a line ending in / is a directory prefix, any other line is a shell glob
# against the whole path, and # starts a comment. Exits 0 whether or not
# anything matched; the output is the answer.
set -euo pipefail

patterns=()
while IFS= read -r line || [ -n "$line" ]; do
	line="${line%%#*}"
	line="${line#"${line%%[![:space:]]*}"}"
	line="${line%"${line##*[![:space:]]}"}"
	[ -z "$line" ] && continue
	patterns+=("$line")
done < "$1"

while IFS= read -r path || [ -n "$path" ]; do
	[ -z "$path" ] && continue
	for pat in "${patterns[@]}"; do
		if [[ "$pat" == */ ]]; then
			if [[ "$path" == "$pat"* ]]; then printf '%s\n' "$path"; break; fi
		else
			# shellcheck disable=SC2053 # the right side is meant to be a glob
			if [[ "$path" == $pat ]]; then printf '%s\n' "$path"; break; fi
		fi
	done
done | sort -u
