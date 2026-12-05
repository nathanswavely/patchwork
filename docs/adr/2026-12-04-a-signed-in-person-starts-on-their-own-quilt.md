# A signed-in person starts on their own quilt

**Status:** accepted, 2026-12-04. Amends docs/adr/035 (its "discovery-first"
default only; the mechanism stands). Applies docs/adr/024 and docs/adr/075.

## Context

ADR 035 put scope in the URL and made `/` the whole quilt for everyone. It
dropped the old "signed in means My Quilt" behaviour in favour of
discovery-first, and brought personalization back as an opt-in account
setting, `users.start_on_my_quilt`: when it is on, a cold load of a bare `/`
is replaced once with `/my`.

Discovery-first suits a quilt of forty patches. It stops suiting it as the
quilt grows. The whole quilt is the same wall for everyone who opens it, and
the person who has followed six patches has to find those six in it every
visit, or know that a setting exists to skip it. The setting has existed
since July and has to be found in Account settings, so in practice almost
every account was still opening on the wall.

The thing a person comes back for is their own corner: the patches they
follow and belong to, and those patches' events. That is My Quilt.

## Decision

**A signed-in person starts on My Quilt.** The setting's default flips from
off to on, for new accounts and for every account that already exists.

1. **Only the default changes.** The redirect is still ADR 035's: once, at
   cold load, only on a bare `/`, via `replaceRoute`. `/` is still the whole
   quilt, for everyone, every time someone navigates there on purpose. No
   bookmark, federated link or emailed link changes meaning, and the back
   button still walks real URLs. A signed-out visitor still opens on the
   whole quilt, since they have no quilt of their own.

2. **Existing accounts flip too.** Off was the default, so an account at
   off is almost always a person who never opened the setting, not one who
   chose the whole quilt; the two cannot be told apart, and the larger group
   wins. The setting stays in Account settings, and turning it off is how a
   person who prefers the whole quilt says so.

3. **The default lives in code, not in the column.** SQLite cannot change a
   column's default without rebuilding the table, and `users` is the table
   every RESTRICT foreign key points at. So the migration sets every existing
   row, and each place an account is made says `1` itself: magic-link signup,
   invite redemption, and seamrip import (where the column stays behind and
   would otherwise take the old SQL default).
   `TestNewAccountsStartOnMyQuilt` is where a new door that forgets shows up.

4. **The scope switcher stays a menu in the bar.** An always-visible
   two-way toggle ("My Quilt | Lancaster") was considered and rejected: the
   mobile bar has no room left for it, and a person will come to have more
   than two quilts (their own, this one, connected quilts as doorways), which
   a menu absorbs and a toggle does not. The job of telling a newcomer that
   there is more than their own corner moves into My Quilt itself, where
   they are already looking.

5. **A thin My Quilt lays an open square.** While My Quilt holds fewer than
   five patches (`OPEN_SQUARE_BELOW` in `web/src/lib/openSquare.js`), the
   quilt lays one more square beside them: no fabric and no seams, a basting
   line where its edge will be, and "Find more patches" inside it. A tap
   opens discovery mode (docs/adr/075), which asks a question and ends by
   returning the person to My Quilt with follows. The card list carries the
   same square as its last card.
   - It is a statement about the quilt, not a prompt: it shows below the
     threshold and stops on its own above it. There is no dismissal and
     nothing is stored.
   - The layout places it after every patch, so it never moves one, and
     where it grows the quilt's footprint least. It is a filler to the rest
     of the canvas (`isFiller`), so ordering, labels, corner marks and patch
     clicks pass over it; `isOpen` marks the few places that draw or answer
     it. It takes no seam, since it is not sewn in, and sits in the zoom fit,
     since it is the one filler meant to be seen.
   - Only the whole quilt shows it. A filter or search is a question about
     the patches already here, so the square leaves while one narrows the
     quilt and comes back when it clears.
   - With quilts followed elsewhere, it belongs to this quilt's own region.
     A remote region is a doorway (docs/adr/024), never a place to add to.
   - An empty My Quilt shows the square alone with two named ways out, Find
     patches and Browse the whole quilt, in place of the whole-quilt text it
     used to borrow ("Create the first patch to get started"), which spoke to
     an organizer on an empty instance rather than a person with no follows.

Seeded development accounts (`cmd/seed`) keep the old value. They stand for
people who chose the whole quilt, and the end-to-end suite opens `/` while
signed in some thirty times on the assumption that it is the whole quilt.

## Considered options

- **An auth-conditional default at `/`** (signed in means `/` renders My
  Quilt). Rejected for the reason ADR 035 gives: it puts scope back in logic
  that reasserts itself behind the URL's back, which is the bug ADR 035 was
  written to make impossible.
- **Flip new accounts only.** Rejected: it would leave nearly every existing
  person on the default this ADR says is wrong, for the sake of a choice
  almost none of them made.
- **Land on My Quilt only once it has something in it.** Rejected for now:
  a landing that depends on how many patches you have is harder to predict,
  and an empty My Quilt is better answered by making the empty state point
  outward than by sending the person somewhere else.
- **Rebuild `users` to change the column default.** Rejected: a table
  rebuild under every foreign key in the schema, on a live instance, to save
  three explicit values.

## Consequences

- `GET /api/v1/auth/me` returns `start_on_my_quilt: true` for nearly every
  account after the upgrade. The field's meaning is unchanged.
- An empty or thin My Quilt is now the first thing many people see, which
  is what the open square is for.
- The events surface (`/events/my`) has no open square. A thin event list is
  a quiet week as often as a thin quilt, and the quilt is where the square
  reads as what it is.
- If people come to hold many quilts, a list of them in the desktop rail
  would grow better than the menu. Nothing here needs it yet.
