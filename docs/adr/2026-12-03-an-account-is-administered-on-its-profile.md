# An account is administered on its profile

**Status:** accepted, 2026-12-03. Applies docs/adr/006, docs/adr/017,
docs/adr/072 and docs/adr/086; leaves the trust-scope ADR
(docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md)
standing.

## Context

Admin → Users was a table with eight columns and a full set of controls in
every row: an email editor, a role select with its confirmation, the
quilt-wide trust grant, the list of per-patch grants with a picker, and
suspend. Three things followed from that shape.

The table scrolled sideways. Liquid Textile sizes a table by its columns and
scrolls the wrapper, which is the right default, and eight columns of
controls is more than any screen has.

One person's grants stretched their row down the page. Lancaster's own admin
held twenty-two per-patch grants, each drawn as a chip in one cell, and the
cell was as wide as its longest chip. The row came out several hundred
pixels tall, with every other cell floating halfway down it.

`_system`, the sentinel that owns unclaimed patches, was listed as a person,
with a Set email button, a role select, Grant and Suspend.

Four containers for the controls were built or drawn before this one. A side
drawer worked, and is a pattern the app does not otherwise use for editing.
Opening the row in place put a form meant for one narrow column into a row
a thousand pixels wide, where it either scattered or sat in a corner. A
dialog would have needed its own scrollbar for a long grant list and would
have put the step-up prompt, itself a dialog, on top of it.

What the controls add up to is a page about one person. Patchwork already
has that page.

## Decision

**Admin → Users is a directory. Everything an instance admin can change
about a person is one card on that person's profile.**

1. **The list holds no controls.** Name, email, what their trust reaches in
   a word, and when they joined. Role and status appear as a pill beside the
   name only when they are not the default, since a column that says
   "Member" and "Active" on every row says nothing. A row is a link to
   `/users/{username}`, on a phone and on a wide screen alike.

2. **The profile carries an Administration card for an instance admin.** It
   sits under the header, says "Only instance admins see this", and is a
   list of four settings: email, instance role, trusted contributor,
   account.

3. **Trust is one setting with three answers:** no, on chosen patches, on
   every unclaimed patch. It is stored as two things, a flag on the person
   and a row per patch, and the first card showed them as two grants, so a
   person trusted quilt-wide who also held seven patches read as trusted
   twice. The flag wins on the server (`userTrustedOn` reads it first), so
   it wins on the card: the scope is derived, and the list of patches shows
   only when chosen patches is the answer. A long list shows its first six
   and opens the rest on request.

   Widening to every unclaimed patch keeps the individual grants. They do
   nothing while the flag is set and are the list the person returns to if
   an admin later narrows them; clearing it would drop them to no trust at
   all until somebody rebuilt it by hand. Narrowing shows that list at
   once, so nothing is restored out of sight. "No" revokes the flag and
   every individual grant, and says how many before it does. Each change
   that takes effect is confirmed; choosing patches for someone who holds
   none opens the picker instead, since nothing is granted until a patch
   is.

4. **The card reads from an admin endpoint, never from the public profile.**
   `GET /api/v1/admin/users/by-username/{username}` returns the same row the
   list returns. `GET /api/v1/users/{username}` gains nothing: no email, no
   role, no trust. The admin view is a second request a visitor cannot make,
   so there is no field on the public payload to leak.

5. **A suspended profile still opens for an instance admin.** The public
   read is a 404 for a suspended account, for every viewer, and stays one.
   If the page stopped there, the page that suspended somebody could never
   lift the suspension. So when the public read fails and the admin read
   answers, the page draws its header from the admin row, says "Suspended.
   Only instance admins can open this profile", and shows the card. The
   public sections stay empty, exactly as they are for everyone else.

6. **`_system` is not an account to administer.** It is absent from the
   list and a 404 from the single read, as a tombstone is (docs/adr/086).

7. **Making an invite link waits behind a button.** It is the rarer errand
   and was the first third of the page. "Invite someone" opens the same form
   in a dialog, and closing the dialog drops the link, which is shown once.

8. **Nobody is offered Suspend on the account they are signed in with.** It
   would end the session that could undo it. This is the card declining to
   draw a button, not a new server rule.

## What this does not change

Every write is the route it was: `PATCH /api/v1/admin/users/{id}`,
`PUT .../email`, `POST|DELETE .../trusted-patches`. The step-up gate
(docs/adr/017) is where it was, on promotion and on setting an email
(docs/adr/072). Trust requests are still answered in their queue at the top
of Admin → Users, which is a list of things to do rather than a property of
one person.

An instance admin sees nothing new about the person. Hidden memberships
stay hidden (docs/adr/006): the card is the admin's own controls, and the
public sections of the page are drawn from the public read like anyone's.

## Consequences

A notification, a report about a person, and the admin finder can link to
the place the admin acts. The finder already linked its user results to
`/users/{username}`, which until now was a dead end for exactly the
accounts an admin most often goes looking for, the suspended ones.

Trust and suspension are decided with the person's patches and bio on the
same page.

Changing several people in a row is slower: list, profile, back, for each.
The search term is kept across that trip, in memory rather than in the URL,
because the term is often somebody's email address.

The profile page has two shapes of data behind it for one kind of viewer.
The rule that keeps it honest is decision 4: the admin row and the public
profile are separate reads, and the card takes only the first.

## Alongside it, in Liquid Textile

`.lt-table` cells now align on the baseline. They were left at the
browser's middle, which is what floated a short cell halfway down a tall
row. The audit log had set `vertical-align: top` on its own table to work
around it, and that override is gone.
