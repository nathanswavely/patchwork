#!/usr/bin/env bash
# A ratchet only turns one way, and this is the check that holds it there.
#
# errcheck.baseline and filesize.ceilings each grandfather a backlog so that
# CI can gate new debt without waiting on the old. Both checks compare the
# tree with the file, so both are satisfied by editing the file: the errcheck
# baseline grew from 1,789 entries to 1,873 in twelve weeks that way, one
# honest-looking regeneration at a time. This script compares each file with
# the copy on the base branch instead, which a change cannot edit.
#
#   errcheck.baseline           may lose lines, never gain one
#   scripts/errcheck-exclude.txt may lose lines, never gain one
#   filesize.ceilings           may lose entries and lower numbers, never add or raise
#
# Usage: scripts/ratchet-check.sh [base-ref]     (default: origin/main)
#
# In CI a pull request is checked out as its merge with the base branch, so
# comparing with the base's tip is exact even for a branch that is behind.
# Locally, fetch first or pass the ref you mean.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

base="${1:-origin/main}"

if ! git rev-parse -q --verify "${base}^{commit}" >/dev/null; then
	echo "ratchet: cannot find ${base}. Run 'git fetch origin main' or pass a ref." >&2
	exit 2
fi

fail=0

# base_copy <path>: the base branch's copy on stdout; fails if it has none.
# A file the base does not have yet is the change that introduces it, and
# there is nothing to compare it with.
base_copy() {
	git show "${base}:$1" 2>/dev/null
}

# --- errcheck.baseline: a multiset, so a second copy of a line is a gain ---
if old="$(base_copy errcheck.baseline)"; then
	gained="$(diff <(sort errcheck.baseline) <(printf '%s\n' "$old" | sort) | grep '^< ' | sed 's/^< //' || true)"
	if [ -n "$gained" ]; then
		echo "ratchet: errcheck.baseline gained lines it does not have on ${base}:" >&2
		echo "$gained" >&2
		echo >&2
		echo "A discarded error is not made safe by listing it. Check the error." >&2
		echo "An entry matches on the text of its line, so editing a line that" >&2
		echo "discards an error means handling that error in the same change." >&2
		fail=1
	fi
fi

# --- scripts/errcheck-exclude.txt: same multiset rule as errcheck.baseline ---
if old="$(base_copy scripts/errcheck-exclude.txt)"; then
	gained="$(diff <(sort scripts/errcheck-exclude.txt) <(printf '%s\n' "$old" | sort) | grep '^< ' | sed 's/^< //' || true)"
	if [ -n "$gained" ]; then
		echo "ratchet: scripts/errcheck-exclude.txt gained lines it does not have on ${base}:" >&2
		echo "$gained" >&2
		echo >&2
		echo "Do not silence new error discards by adding functions to the exclude list." >&2
		fail=1
	fi
fi

# --- filesize.ceilings: "<lines>\t<path>", '#' lines are commentary ---
if old="$(base_copy filesize.ceilings)"; then
	raised="$(awk -F'\t' '
		/^#/ || NF < 2 { next }
		NR == FNR { was[$2] = $1; next }
		!($2 in was) { print "  new entry: " $2 " (" $1 " lines)"; next }
		$1 + 0 > was[$2] + 0 { print "  raised: " $2 " from " was[$2] " to " $1 }
	' <(printf '%s\n' "$old") filesize.ceilings)"
	if [ -n "$raised" ]; then
		echo "ratchet: filesize.ceilings is looser than it is on ${base}:" >&2
		echo "$raised" >&2
		echo >&2
		echo "A large file does not grow and a new one is not added to the list." >&2
		echo "Move code out into a file of its own instead." >&2
		fail=1
	fi
fi

if [ "$fail" -ne 0 ]; then
	echo >&2
	echo "If neither fix is possible, stop and ask the maintainer. Do not edit" >&2
	echo "the baseline to get past this check." >&2
	exit 1
fi

echo "ratchet: errcheck.baseline, scripts/errcheck-exclude.txt, and filesize.ceilings are no looser than ${base}."
