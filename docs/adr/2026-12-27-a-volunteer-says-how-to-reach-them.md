# A volunteer says how to reach them

Status: accepted, 2026-12-27.

Applies decision 9 of
`docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md`
in the other direction, and sits beside docs/adr/083 without using it.

## Context

A person asking for help could say how to reach them, and a volunteer who
accepted read it. Nothing ran the other way. The person waiting for a
shovelled walk read a volunteer's name and no number, and a coordinator
read only names, including for a volunteer who had set the patch to
"nothing" and so could not be rung.

The maintainer also asked for a phone number to carry whether the person
takes a call or a text, for people who do not use the app much.

## Decision

1. **A volunteer may give one line**, `help_volunteers.contact`, free text
   up to 200 characters like `help_recipients.contact`. It is optional. It
   is sent as `contact` on `PUT .../help/kinds/{id}/volunteer`: absent
   keeps what the ask holds, `""` clears it.
2. **It is per kind of help**, on the row the ask already is. It therefore
   ends wherever that row ends: stepping back, leaving the patch, a ban,
   account deletion. No new table and no new exit path.
3. **Coordinators read it from the start**: on the volunteers list, and on
   a request for everybody on it and everybody who could be put on it.
4. **The person a request is for reads it only for a volunteer who
   accepted, and only while the request is `open` or `given`.** Once it is
   confirmed, declined or withdrawn the name stays and the line is no
   longer sent. This mirrors the address a volunteer holds only while they
   need it.
5. **No volunteer reads another volunteer's line.**
6. **A phone number says call or text.** `contact_call` and `contact_text`
   sit beside the contact on `help_volunteers` and `help_recipients`. Both
   false means the person did not say. Clearing the contact clears both.
   The form shows the two checkboxes only when what was typed looks like a
   phone number.
7. **The form offers the account's email as a fill-in**, showing the
   address in the link. It copies the address into the line. Nothing reads
   `users.email` on anybody's behalf.

## Rejected

- **Contact items (docs/adr/083).** An item shared with a patch is read by
  every member there. A volunteer's line is for coordinators and for one
  neighbor at a time.
- **A "share my email" checkbox beside a second field.** Two controls for
  one line, and a checkbox that reads the account email at view time would
  put `users.email` on a surface other people read.
- **One line per person per patch.** It needs its own table and its own
  end-of-membership rules. A person who volunteers for two kinds types it
  twice.

## Consequences

- The personal export's `help_volunteering` rows carry the three columns.
- Nothing travels in a seamrip that did not before: `help_volunteers` and
  `help_recipients` stay behind.
- The privacy policy's paragraph on requests for help gains a sentence.
