# A suggestion can name a word the list lacks

Date: 2026-12-09. Status: **accepted**; implemented. Amends
docs/adr/114-a-patch-may-ask-for-a-word.md where it rejected suggestions from
the patch submission path. Keeps that rejection for the pending tag row
itself.

## Context

ADR 114 let a patch's admins propose a word the tag vocabulary lacks, and
kept `POST /api/v1/submissions` out of it. Its reasons still hold for a
pending row in `tags`. An unclaimed patch has no admins, so a provisional
chip would show to nobody. It would also be a pending thing inside a pending
thing: reject the patch and the word is orphaned, approve the patch but not
the word and there is nobody to tell.

That left the person suggesting a listing with no way to say "the word I
wanted isn't here". The only fix was out of band, when the instance admin
reviewing the listing already sets its tags and already sees the
`TagPicker` field that creates a word outright.

## Decision

**1. A suggestion may carry a note naming a tag the suggester couldn't
find.** `missing_tags` on `POST /api/v1/submissions` is free text, trimmed,
at most 200 characters, and stored on the listing row as
`nodes.missing_tags`. The form asks for it under Tags as "A tag you couldn't
find". It is a note, not a tag. It never passes through `resolveTagIDs` and
never writes to `tags`, so a typo in it coins nothing and the picker's
refusal of unknown names stands. An unknown name inside `tags` is still a
400.

**2. The reviewer reads it and decides.** `GET /api/v1/admin/submissions`
returns `missing_tags`, and the review card shows it beside the tag picker,
in the suggester's words. Adding the word is the admin's ordinary act in
that picker. Nothing is created on the note's behalf, and the suggester
isn't told separately whether the word was added: the approval notification
and the patch's tags already say it.

**3. It is review state and ends with the review.** Approving or rejecting
the listing clears it, the way `suggested_feed_url` is cleared. It stays
behind at the seamrip boundary for the same reason.

**4. Only a reviewed suggestion carries it.** A quilt-wide trusted
contributor's listing publishes at once, so the form doesn't offer them the
field and the server keeps no note on a listing that skips review. An
instance with `submissions.auto_approve` on also keeps none. Its form still
shows the field, because the SPA isn't told that setting. That instance
already tells suggesters an admin reviews them, so this record leaves both
the field and that sentence as they are.

## Alternatives

- **A pending tag row from the submission path**: still rejected, for ADR
  114's reasons.
- **Ring the instance admins with the note when a listing publishes at
  once**: declined. It is a new notification for a rare configuration, and
  a trusted contributor who wants a word can ask the way anyone else does,
  through the Label.
