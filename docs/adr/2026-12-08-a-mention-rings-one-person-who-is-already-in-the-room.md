# A mention rings one person who is already in the room

**Status:** Accepted, 2026-12-08. Issue #552. Applies docs/adr/081, 006,
095, 086, 093, 2026-12-02-a-block-is-the-readers-not-the-rooms.md and the
per-patch notification level of issue #557.

## Context

Nothing in Patchwork could call one person's attention. A notice rang the
whole room (`tell_members`) or nobody; a reply and a proposal comment reached
whoever was already in the thread. "Ana, can you bring the keys" had no way
to reach Ana unless she happened to be reading. (`event_mentions` is
unrelated: it is a doorway to a patch on another quilt, docs/adr/032.)

A mention is small to build and touches five rules that already exist: a room
hides its own existence (081), a membership can be hidden (006) and a patch
can decline to publish its list (095), a block silences a person's words
(the block record), a deleted account's handle must never be shown again
(086), and a notification follows an obligation, never the world (093). This
record says how a mention meets each.

## Decisions

1. **Where it works.** Notices, notice replies and proposal comments. Not
   event descriptions: an event is a fact about the world that reaches people
   through calendars, feeds and the map (093), it federates, and it may be
   written by a feed. Not proposal bodies or charters either, which are the
   patch's record and not a conversation.

2. **Who can be mentioned.** Only an active admin or member of the patch the
   text lives in. Never a follower: who follows a patch is published nowhere,
   and a mention that linked would publish it. Never somebody outside the
   patch, on any proposal however public: a mention is a ring, and ringing a
   stranger is how a mention becomes spam.

3. **A name that does not resolve is plain text and rings nobody.** `@word`
   is only ever a candidate. If it is not the username of somebody decision 2
   admits, the characters stay exactly as typed, no row is written and no
   bell rings. There is no error, because a refusal would be an oracle. So a
   mention can never tell someone a room exists (081): the only people it can
   reach are already in it.

4. **The author's side of the same gate.** Somebody inside the room (an
   active admin or member, or an instance admin, who is handed the whole
   roster by the members list and so is offered it by the autocomplete) may
   mention anyone decision 2 admits, hidden members included, since the room
   already sees them (006). Somebody
   commenting from outside it (a follower, where the patch lets followers
   join its proposals) may mention only the people
   `GET /api/v1/nodes/{slug}/members` would list to them: the patch's
   `public_member_list` setting ANDed with each member's own `visible`
   switch. Otherwise typing a handle and watching whether it turned into a
   link would enumerate a hidden membership one guess at a time.

5. **The autocomplete is the members list.** The composer asks
   `GET /api/v1/nodes/{slug}/members?search=` and nothing else. There is no
   second endpoint to keep in step with the first, so the names offered are
   exactly the names that viewer could already list.

6. **No role or "everyone" mention.** `tell_members` on a notice is the one
   deliberate way to ring a room (081), chosen once, by the author, at
   creation. `@admins` and `@everyone` are plain text.

7. **Stored as a reference, named at read time.** The stored text carries a
   token, `@{m:N}`, and a `mentions` row maps slot N of that post to a user
   id. The API never sends a token: every read substitutes the person's
   current username, and sends a `mentions` array beside the body naming who
   is linked. So a renamed account reads under its new name, and a deleted
   one reads as "@Deleted account" with no handle, no id-to-profile link and
   nothing baked into the text (086). The slot, not the user id, is in the
   text so that a seamrip import, which gives every row a new id, has nothing
   inside prose to rewrite. A token whose row did not travel reads as
   "@Someone". None of the three substitute labels ("Deleted account",
   "Hidden member", "Someone") is a possible username, which is lowercase
   with no spaces, so none can ever resolve to an account when it is typed
   back.

8. **A reader outside the room is shown only names they could list.** A
   mention of a member the reader could not list (decision 4's gate, asked
   of the reader) reads as "@Hidden member" with no link, the label
   docs/adr/006 already uses. *Amended by decision 20:* under a proposal on
   a public record the patch's `public_member_list` is no longer part of
   that gate, and only the member's own switch is.

9. **One ring per person per post.** A person named three times in one
   comment hears once. Mentioning yourself links and rings nobody. A post
   links at most 20 distinct people; a name past that stays plain text.

10. **Editing does not ring again.** A `mentions` row is never removed by an
    edit, so somebody mentioned, edited out and edited back in is not rung a
    second time. A person newly named by an edit is rung once. An edit keeps
    an existing mention even if its person has since left the patch, so
    saving an old post never turns a reference back into a handle. And an
    edit that does not touch a mention never drops it, whatever its author
    was shown: an edit form is filled with the body as the author was sent
    it, so a mention they could not be shown comes back as the words
    "@Hidden member". The server matches each such label to the mention it
    stood for by order, using the handles around it as anchors, and can only
    ever hand back a slot the post already had.

11. **A block wins.** `notice.mention` and `proposal.mention` join the types
    a block silences. The blocker already has the post's text withheld; the
    bell follows.

12. **Through "important only", not through "nothing".** The per-patch level
    of issue #557 keeps mentions in its middle state: that is what the middle
    state is for. "Nothing" drops them. A mention is addressed to one person
    but is the room talking, and "nothing" has to be able to mean it.

13. **It respects the other two layers.** Each mention type has its own row
    in notification preferences and can be switched off per channel. It
    belongs to its surface's category (Noticeboard, Proposals), so a patch
    that switched a category off sends no mentions from it. Normal priority:
    the bell by default, email only if the person asks.

14. **A mention does not ring twice with the thread.** Somebody mentioned in
    a reply to a notice they are already in hears the mention and not the
    ordinary `notice.reply` for the same post; likewise `proposal.comment`
    and `notice.posted`. If the mention itself is dropped for them, the
    ordinary notification is what they get, as before.

15. **Mentions never federate.** Notices never federate at all. Nothing in
    `internal/ap` emits a comment today, and when something does it must
    send the text with names as plain words and no `Mention` tag: a tag
    addresses an actor, and members' actors are not enumerable (024).

16. **The table's three decisions.** `mentions` is kept on account deletion
    (it is part of what somebody else wrote, and it now points at a
    tombstone); a person's export lists where they were mentioned
    (`mentions_of_you`); it travels in an admin seamrip, and in a member one
    only for comments in patches the exporter is inside, which is the gate
    of decision 8 drawn conservatively.

17. **Nothing inside code or a link is a mention.** A handle in a code span,
    a code block or a Markdown link is stored as typed, links nobody and
    rings nobody, because the page draws no chip there and a person should
    not be told of a mention the page does not show. A token somebody typed
    inside code is left exactly as typed and is not substituted on the way
    out. The reading of Markdown is approximate and errs toward calling
    something code.

18. **A notification says no more than the thread does.** The line a
    notification or email carries is cut from the stored body rendered for a
    reader, never from the text as typed. A proposal's participants include
    followers and people who have left, so `proposal.comment` carries the
    rendering somebody outside the room gets on the page (decision 20
    included): a bell that said "@maya" beside a thread that says
    "@Hidden member" would prove a membership its holder hid. A mention's own notification goes to somebody in the room and
    carries the room's rendering, as do the noticeboard's.

19. **A mention that names nobody is still drawn as a mention.** "@Hidden
    member", "@Deleted account" and "@Someone" are drawn as the same chip a
    named mention gets, muted, with no link and nothing to open, so a reader
    sees that somebody was mentioned without learning who. The page cannot
    find them by their words, because anybody may type "@Hidden member" by
    hand, so the server says where its own substitutes are: an
    `unnamed_mentions` array beside the body, each entry a `start` and an
    `end` (exclusive) counted in Unicode code points of the body sent, around
    the label and its "@". Code points, because bytes and UTF-16 units each
    suit one client and mislead the other. An entry carries a place and
    nothing else: no id, no username, no kind, and nothing that says two of
    them are the same person, so it tells a reader nothing the words in the
    body had not already. A label somebody typed has no entry and stays
    plain text.

20. **A public thread names who it mentions.** Decided by Nathan on
    2026-12-08, after the first build. A patch whose governance record is
    public has published its proposals' threads: every comment there already
    carries its author's name to anyone, signed out included. Under such a
    proposal a mention of a member is named and linked for every reader,
    whatever `public_member_list` says. That setting governs the patch's own
    list (docs/adr/095); it stops deciding what a thread the patch chose to
    publish may say, because on the default (`nobody`) it turned every
    mention on a public thread into "@Hidden member" and the feature read as
    broken. `proposal.comment` follows the page. Four things do not move:

    - **The member's own switch still hides them.** Somebody whose
      `memberships.visible` is off (docs/adr/006) reads "@Hidden member" to
      anyone outside the room, public thread or not. The switch is the
      person's, and a mention somebody else wrote must not undo it, which is
      the rule the voter roster already keeps on a public record
      (docs/adr/2026-09-18-a-vote-is-a-membership-said-out-loud.md).
    - **Somebody who holds no active role any more is not named outside the
      room.** There is no switch of theirs left to read, so the narrower
      answer stands.
    - **Writing is unchanged.** A follower or other outsider who may comment
      can still mention only people the members list would hand them
      (decision 4), and the autocomplete is still that list (decision 5).
      Otherwise typing a handle and seeing whether it became a chip would
      answer "is this person a member" for a roster the patch withholds.
    - **A removal is the room's** even on a public record, so nothing about
      it is published (`commentReader` asks `proposalFederates`). The
      noticeboard is members only and is untouched.

    The composer says so before anything is posted: on a published thread
    the comment and reply fields carry one line saying the proposal is
    public and that the author's name and anyone they mention can be seen by
    anyone. It is shown only where it is true, which is the same line the
    server draws.

## Consequences

- On a public record, mentioning a member tells every reader that person is
  a member, even where the patch's list is withheld. The author is told
  before posting, the person can hide themselves with their own switch, and
  the patch can close its record.

- A notification row holds the name a mention read as when it was sent. If
  that account is later deleted, a recipient's own old notification can still
  show the handle, the way it already holds any name somebody typed. That row
  is the recipient's and is erased with their account, not the mentioned
  person's.
- Somebody inside the room reads "@Hidden member" in the bell for a comment
  whose thread shows them the name. The line is written once for everyone it
  reaches, so it is written for the reader who may see least.
- The personal export and the seamrip carry stored text, tokens included.
  The export is a record, not a reading surface; the seamrip needs them.
- A follower cannot be mentioned back by the people they are talking to under
  a proposal. That is the cost of decision 2 and is deliberate.

## Not built

Mentioning a patch, a mention in an event, a "mentions" inbox separate from
the bell, and a setting for who may mention you.
