#!/usr/bin/env bash
#
# Verify the registry signatures on web/'s dependencies.
#
# `npm audit signatures` answers two different questions and the CI step used
# to treat both answers as the same red check:
#
#   1. Does a package's tarball match the signature npm published for it?
#      A mismatch means the bytes are not the bytes npm signed. That is the
#      supply-chain event this gate exists to catch, and it must fail, loudly
#      and on the first attempt, because a mismatch does not heal.
#
#   2. Can we fetch the public key needed to check an attestation at all?
#      `EMISSINGSIGNATUREKEY` is npm answering "this package has attestations
#      but I cannot give you the key". That is a fact about the registry on
#      the day, not about this repository, and retrying it three times in
#      fifty seconds does not make the key appear.
#
# Conflating them cost real time: over the last twenty-five runs on main this
# job failed three times out of ten completed, always on (2), always on
# @playwright/test, and always needing a human to press re-run. Main flapped
# failure / success / failure / success inside forty minutes on one afternoon.
# A check that goes red a third of the time for a reason nobody in this repo
# can act on stops being read, which is the way a gate dies.
#
# So this script separates production dependencies from devDependencies and
# classifies before it decides:
#
#   1. Production dependencies (`--omit=dev`) are checked first and MUST pass:
#      invalid/missing signatures fail immediately, and EMISSINGSIGNATUREKEY
#      retries briefly and then fails hard (never ships unverified prod deps).
#   2. Full dependencies (including devDependencies like @playwright/test):
#      - invalid or missing signatures -> fail immediately, no retries
#      - missing keys only (dev only)  -> a short retry to ride out a blip,
#                                         then pass with a warning naming the
#                                         packages
#      - anything unrecognised         -> fail, because an unknown failure
#                                         mode is not one we have decided is
#                                         safe
#
# The warning is deliberate, and it is the part to argue with if you disagree.
# Passing means a persistent registry outage on a dev dependency no longer
# blocks every PR while production dependencies stay strictly gated.

set -uo pipefail

cd "$(dirname "$0")/.."/web || exit 1

ATTEMPTS=${AUDIT_SIGNATURES_ATTEMPTS:-3}
SLEEP=${AUDIT_SIGNATURES_SLEEP:-20}

# warn emits a GitHub annotation when running in Actions, and a plain line
# anywhere else, so the same script reads correctly from a terminal.
warn() {
  if [ -n "${GITHUB_ACTIONS:-}" ]; then
    echo "::warning title=npm audit signatures::$1"
  else
    echo "warning: $1" >&2
  fi
}

# has_sig_problems exits 0 if npm's JSON output reports any invalid or missing
# package signatures (handling compact and pretty-printed multiline JSON), and
# exits 1 otherwise.
has_sig_problems() {
  printf '%s' "$1" | node -e '
    const fs = require("node:fs");
    const raw = fs.readFileSync(0, "utf8").trim();
    if (!raw) process.exit(1);
    let d;
    try {
      d = JSON.parse(raw);
    } catch {
      process.exit(1);
    }
    const invalid = Array.isArray(d.invalid) ? d.invalid.length : 0;
    const missing = Array.isArray(d.missing) ? d.missing.length : 0;
    process.exit(invalid > 0 || missing > 0 ? 0 : 1);
  '
}

out=""
err=""
status=1

run_audit() {
  local err_file
  err_file=$(mktemp)
  out=$(npm audit signatures "$@" 2>"$err_file")
  status=$?
  err=$(cat "$err_file")
  rm -f "$err_file"
}

# Stage 1: production dependencies (--omit=dev) — hard-failing gate.
prod_verified=false
for attempt in $(seq 1 "$ATTEMPTS"); do
  run_audit --omit=dev --json

  if [ "$status" -eq 0 ] && ! has_sig_problems "$out"; then
    prod_verified=true
    break
  fi

  if has_sig_problems "$out"; then
    echo "npm audit signatures (production): a package does not match the signature npm published for it, or is missing a signature." >&2
    printf '%s\n' "$out" >&2
    exit 1
  fi

  if printf '%s' "$err" | grep -q 'EMISSINGSIGNATUREKEY'; then
    if [ "$attempt" -lt "$ATTEMPTS" ]; then
      echo "npm audit signatures (production): registry did not serve a verification key (attempt $attempt/$ATTEMPTS)" >&2
      sleep "$SLEEP"
      continue
    fi
    echo "npm audit signatures (production): registry did not serve verification keys; refusing to pass unverified production dependencies." >&2
    printf '%s\n' "$err" >&2
    exit 1
  fi

  echo "npm audit signatures (production) failed for a reason this script does not recognise." >&2
  printf '%s\n' "$err" >&2
  printf '%s\n' "$out" >&2
  exit 1
done

if [ "$prod_verified" != true ]; then
  exit 1
fi

# Stage 2: all dependencies (including devDependencies).
for attempt in $(seq 1 "$ATTEMPTS"); do
  run_audit --json

  if [ "$status" -eq 0 ] && ! has_sig_problems "$out"; then
    echo "npm audit signatures: every package verified."
    exit 0
  fi

  # A real mismatch or missing signature, reported in the JSON rather than as
  # an npm error code. Printed whole and failed on the spot: this is the one
  # outcome the gate exists for, and making somebody wait out two sleeps to
  # see it would be the wrong way round.
  if has_sig_problems "$out"; then
    echo "npm audit signatures: a package does not match the signature npm published for it, or is missing a signature." >&2
    printf '%s\n' "$out" >&2
    exit 1
  fi

  # The registry could not hand over a key for a dev dependency (production
  # dependencies already passed above). Retry briefly in case it is a blip
  # and warn instead of flaking main.
  if printf '%s' "$err" | grep -q 'EMISSINGSIGNATUREKEY'; then
    if [ "$attempt" -lt "$ATTEMPTS" ]; then
      echo "npm audit signatures: registry did not serve a verification key (attempt $attempt/$ATTEMPTS)" >&2
      sleep "$SLEEP"
      continue
    fi
    packages=$(printf '%s' "$err" | grep -o '[^ ]*@[^ ]* has attestations' | sed 's/ has attestations//' | sort -u | tr '\n' ' ')
    warn "npm could not serve the public key for: ${packages:-unknown}. Signatures were not verified for these (production dependencies passed). This is a registry condition, not a signature mismatch; no package failed verification."
    echo "npm audit signatures: production dependencies verified; no signature mismatched. Keys unavailable for: ${packages:-unknown}" >&2
    exit 0
  fi

  # Something else. Not swallowed: the two cases above are the ones we have
  # reasoned about, and a third one is a thing to look at.
  echo "npm audit signatures failed for a reason this script does not recognise." >&2
  printf '%s\n' "$err" >&2
  printf '%s\n' "$out" >&2
  exit 1
done

exit 1
