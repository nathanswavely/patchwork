#!/usr/bin/env bash
# Tests scripts/reviewer-guide-check.sh. Run by `make script-test`.
set -euo pipefail
cd "$(dirname "$0")/.."

fail=0
expect() { # expect <pass|fail> <name> <body>
	if printf '%s' "$3" | bash scripts/reviewer-guide-check.sh > /dev/null 2>&1; then got=pass; else got=fail; fi
	if [ "$got" != "$1" ]; then echo "$2: expected $1, got $got" >&2; fail=1; fi
}

good='## Summary

Fixes the thing.

## Reviewer guide

**Who can do what:** A member can no longer remove their own passkey without step-up.

**Decisions touched:** Reverses docs/adr/017 on passkey step-up.

**Read these lines:** internal/auth/webauthn.go:210-248, the new check.

## Test plan

- go test'

expect pass "a complete guide" "$good"
expect pass "windows line endings" "$(printf '%s' "$good" | sed 's/$/\r/')"
expect pass "plain labels, list items, a deeper heading" '### Reviewer guide
- Who can do what: nothing changes.
- Decisions touched: none.
- Read these lines:
  - migrations/20261211T000000_example.sql:1-12
'
expect fail "no section" '## Summary

Fixes the thing.'
expect fail "an empty section" '## Reviewer guide

## Test plan'
expect fail "a label with no answer" '## Reviewer guide
**Who can do what:**
**Decisions touched:** none
**Read these lines:** internal/auth/session.go:12'
expect fail "a missing label" '## Reviewer guide
**Who can do what:** nothing
**Read these lines:** internal/auth/session.go:12'
expect fail "no file and line to read" '## Reviewer guide
**Who can do what:** nothing
**Decisions touched:** none
**Read these lines:** the auth package'
expect fail "the answers sit under a later heading" '## Reviewer guide

## Notes
**Who can do what:** nothing
**Decisions touched:** none
**Read these lines:** internal/auth/session.go:12'

# What it prints is the guide and nothing after it.
out="$(printf '%s' "$good" | bash scripts/reviewer-guide-check.sh)"
case "$out" in
	*"Test plan"*|*"Fixes the thing"*) echo "printed more than the guide" >&2; fail=1 ;;
esac
case "$out" in
	*"Reverses docs/adr/017"*) ;;
	*) echo "did not print the guide" >&2; fail=1 ;;
esac

[ "$fail" -eq 0 ] && echo "reviewer-guide-check: ok"
exit "$fail"
