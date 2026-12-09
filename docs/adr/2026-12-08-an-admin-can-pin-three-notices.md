# An admin can pin three notices

Date: 2026-12-08. Status: accepted; implemented. Adds to docs/adr/081.

## Context

The noticeboard is newest first, so house rules scroll away with everything
else (issue 553, from the survey in issue 548).

## Decision

- **A patch's admins pin, on every patch.** `notice_posting` says who puts a
  notice up; deciding what stays at the top of the room is stewardship.
- **At most three.** A board where everything is pinned has no pins. A fourth
  is refused with a 409 and nothing is unpinned for the person.
- **Pinning notifies nobody.** `tell_members` stays the only way a notice
  reaches the bell.
- **Audited** as `notice.pin` and `notice.unpin`.
- **The list:** the pins lead `items` on the first page, most recently pinned
  first, on top of `limit`. `next_cursor` walks the unpinned notices only. A
  client that knows nothing of pins still receives every notice once.

`pinned_at` travels in a seamrip with its notice.
