#!/usr/bin/env bash
# Tests scripts/tier1-match.sh against the real list. Run by `make script-test`.
set -euo pipefail
cd "$(dirname "$0")/.."

fail=0
expect() { # expect <yes|no> <path>
	got="$(printf '%s\n' "$2" | bash scripts/tier1-match.sh .github/tier1-paths)"
	if [ "$1" = yes ] && [ "$got" != "$2" ]; then echo "not matched, should be Tier 1: $2" >&2; fail=1; fi
	if [ "$1" = no ] && [ -n "$got" ]; then echo "matched, should not be Tier 1: $2" >&2; fail=1; fi
}

expect yes internal/auth/session.go
expect yes internal/middleware/usage.go
expect yes internal/attest/attest.go
expect yes internal/ap/delivery.go
expect yes internal/safehttp/client.go
expect yes migrations/20261211T000000_example.sql
expect yes internal/database/database.go
expect yes cmd/patchwork/routes_auth_test.go
expect yes cmd/patchwork/instance_admin_reach_test.go
expect yes internal/handler/election_resolve.go
expect yes internal/handler/elections.go
expect yes internal/handler/proposal_decide.go
expect yes internal/handler/invitations.go
expect yes .github/workflows/ci.yaml
expect yes .github/workflows/sign-off.yaml
expect yes .github/tier1-paths
expect yes scripts/tier1-match.sh
expect yes scripts/reviewer-guide-check.sh

expect no internal/handler/events.go
expect no internal/authz_notes.md
expect no web/src/components/QuiltCanvas.svelte
expect no docs/adr/README.md
expect no CLAUDE.md
expect no cmd/patchwork/main.go
expect no migrations.md
# Taken off the list on 2026-12-11, so that the check asks less often.
expect no cmd/patchwork/routes.go
expect no internal/seamrip/seamrip_test.go
expect no internal/handler/mentions.go
expect no internal/handler/account_deletion.go
expect no errcheck.baseline
expect no filesize.ceilings
expect no scripts/errcheck-check.sh
expect no .github/dependabot.yml
expect no Dockerfile
expect no Caddyfile

# Several at once, with a rename's old name among them, come back sorted
# and without duplicates.
got="$(printf '%s\n' web/src/App.svelte internal/auth/a.go internal/auth/a.go .github/tier1-paths | bash scripts/tier1-match.sh .github/tier1-paths | tr '\n' ' ')"
[ "$got" = ".github/tier1-paths internal/auth/a.go " ] || { echo "batch: got '$got'" >&2; fail=1; }

[ "$fail" -eq 0 ] && echo "tier1-match: ok"
exit "$fail"
