# An election is settled in one write

Date: 2026-12-11. Status: **accepted**; implemented. Applies
docs/adr/2026-12-11-a-ratchet-only-tightens.md, which named the election
writes as the first of the discarded errors to fix. Changes no rule of
docs/adr/051, docs/adr/103 or docs/adr/108: who is seated, which chairs a
contest is for and where a vacant chair goes on the calendar are as they
were.

## Context

Resolving an election was a sequence of separate statements: hand each
contested chair to its winner, mark the candidate seated, make the winner
an admin, empty the chairs nobody won, step down the incumbents who were
not returned, mark the contest approved. Seven of those statements
discarded their error. So did both halves of replacing a ballot (delete
the voter's earlier ballot, insert the new approvals), the marks that
record which chairs a contest is for, and the update that opens voting.

Nothing has been observed to go wrong. What could:

- A write failing partway through a resolution left a council part
  seated under a contest marked settled. The hourly sweep only looks at
  open contests, so nothing would ever have finished the job.
- A ballot whose insert failed had already deleted the voter's earlier
  ballot. The answer was 200 with the number of approvals they asked
  for, and they had no ballot at all.
- A contest opened without its chairs marked resolves against chairs
  picked by date, which on a staggered council are not the ones put up.
- A vote that failed to open still told every member voting was open.

On SQLite a write fails for ordinary reasons: a full disk, a lock held
past `busy_timeout`.

## Decision

1. **Settling a contest is one transaction.** The seating, the role
   changes and the contest's own close commit together or not at all
   (`settleElection`). So does closing a contest that settled nothing
   with releasing its chairs (`releaseUnsettledElection`), and opening a
   contest with claiming its chairs.

2. **A failure leaves the contest open.** Nothing was written, so the
   next hourly sweep resolves the same contest from an untouched council.
   The retry is the recovery; there is no repair step.

3. **People are told after the commit.** The notifications to whoever was
   elected or stepped down, the announcement and the audit line are sent
   once the transaction has landed, in the order they were sent before.
   Nobody hears they were elected from a write that rolled back.

4. **A ballot is replaced in one transaction** (`replaceBallot`). On a
   failure the voter keeps the ballot they had and the answer is a 500.

5. **A failed read is not an empty answer.** `contestedSeats` returns an
   error instead of no chairs. An empty answer means "this contest seats
   nobody", and the resolution would have closed a real election as
   though no candidate had been approved.

6. **The writes go through one small interface** (`electionStore`: the
   pool or a transaction). The functions that change a council take it
   so that a count made inside the transaction sees what the transaction
   just wrote. The last-admin floor depends on that.

## Consequences

- The tests inject the failure with a trigger that aborts one write and
  then check every row the earlier statements would have changed
  (`election_one_write_test.go`). Each fails against the code as it was.
- A contest that cannot be settled is retried every hour and says so in
  the log each time. It does not notify anybody, so a failure that
  persists is visible only in the log.
- Reads on the way into a resolution (the patch's name, the tally, the
  frozen terms) still discard their errors. They decide nothing by
  themselves once the writes are atomic, and they are in the errcheck
  backlog with the rest.
- No API change: the ballot route answers as before except that a write
  failure is now a 500 where it was a 200.
