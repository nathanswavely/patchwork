#!/usr/bin/env bash
# Checks that a pull request description carries a reviewer guide, and
# prints the guide.
#
# Usage: scripts/reviewer-guide-check.sh < pull-request-body
#
# The sign-off workflow fetches this script from main and feeds it the
# description of a pull request that changes a Tier 1 path
# (.github/tier1-paths). The guide is what makes the maintainer's read a
# read and not a click: it says what the change does to who can do what,
# which recorded decision it touches, and which lines to open
# (docs/adr/2026-12-11-a-person-reads-what-decides-who-may-do-what.md).
#
# What it wants, anywhere in the description:
#
#   ## Reviewer guide
#
#   **Who can do what:** what a caller can now do, read or decide that they
#   could not before, or no longer can. "Nothing changes" is an answer, and
#   it is a claim the reader will check.
#
#   **Decisions touched:** each ADR or CLAUDE.md rule this changes, narrows
#   or reverses, by path, and which of the three. "None" is an answer.
#
#   **Read these lines:** internal/auth/session.go:120-164, and why.
#
# It can only check that the three answers are there and that the last one
# names at least one file and line. Whether they are true is the reader's
# to judge, against the lines they point at. Exits 1 with the reason on
# stderr when the guide is missing or incomplete.
set -euo pipefail

body="$(tr -d '\r')"

# The section runs from its heading to the next heading of level one or two.
# The patterns keep to what mawk reads, which is the runner's awk.
guide="$(printf '%s\n' "$body" | awk '
	inside && /^##?[ \t]/ { exit }
	inside { print }
	tolower($0) ~ /^#+[ \t]*reviewer guide[ \t]*$/ { inside = 1 }
')"

problems=()
if [ -z "$(printf '%s' "$guide" | tr -d '[:space:]')" ]; then
	problems+=("there is no \"## Reviewer guide\" section")
else
	# The text that follows a label, up to the next label.
	answer() {
		printf '%s\n' "$guide" | awk -v want="$1" '
			{
				line = tolower($0)
				if (line ~ /^[ \t*_-]*(who can do what|decisions touched|read these lines)[ \t*_]*:/) {
					on = (index(line, want) > 0)
					if (on) { sub(/^[^:]*:/, ""); print }
					next
				}
			}
			on { print }
		' | tr -d '*_' | tr -s '[:space:]' ' ' | sed 's/^ //; s/ $//'
	}
	who="$(answer "who can do what")"
	decisions="$(answer "decisions touched")"
	lines="$(answer "read these lines")"
	[ -n "$who" ] || problems+=("\"Who can do what:\" is missing or empty")
	[ -n "$decisions" ] || problems+=("\"Decisions touched:\" is missing or empty")
	if [ -z "$lines" ]; then
		problems+=("\"Read these lines:\" is missing or empty")
	elif ! printf '%s' "$lines" | grep -Eq '[A-Za-z0-9_./-]+\.[A-Za-z0-9]+:[0-9]+'; then
		problems+=("\"Read these lines:\" names no file and line, such as internal/auth/session.go:120-164")
	fi
fi

if [ "${#problems[@]}" -gt 0 ]; then
	{
		echo "This pull request changes a Tier 1 path and its description has no complete reviewer guide:"
		for p in "${problems[@]}"; do echo "  - $p"; done
		echo
		echo "Add this to the description, then push or re-run the failed job:"
		echo
		echo "  ## Reviewer guide"
		echo
		echo "  **Who can do what:** what a caller can now do, read or decide that they could not, or no longer can."
		echo "  **Decisions touched:** each ADR or CLAUDE.md rule this changes, narrows or reverses, by path. Or: None."
		echo "  **Read these lines:** path/to/file.go:120-164, and why those."
	} >&2
	exit 1
fi

printf '%s\n' "$guide" | sed '/./,$!d'
