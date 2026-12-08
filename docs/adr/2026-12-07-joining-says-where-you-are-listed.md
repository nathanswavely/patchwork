# Joining says where you are listed

Date: 2026-12-07. Status: **accepted**; implemented. Builds on
docs/adr/006 (the member owns the one visibility switch), docs/adr/040
(the join sheet is a statement, not a signature), docs/adr/095 (a public
patch is not a public roster) and
docs/adr/2026-09-18-the-default-should-match-the-assumption.md.

## Context

Every account has a public profile at `/users/{username}`, readable signed
out, and every membership is listed on it unless its holder hides it
(docs/adr/006). Nothing a new person passes through says so. Signup says
"Pick a username for your profile" and stops. The join sheet states the
membership policy, the lining and the charters, and says nothing about
where the new member will be named. The explanation exists in three
places, all of which a person finds only after suspecting they have a
profile: Account settings, the per-patch switch at Settings, and the
privacy policy.

The reference instance shows what that silence produces. No membership
there has ever been hidden, one account in fifty-eight has written a bio,
and one has turned on credit for the patches they added. People are not
choosing to be listed. They do not know there is a page.

The September decision closed the patch's side of this gap: admins assumed
their member list was not public, it was, and `public_member_list` now
defaults to `nobody`. That setting deliberately stops at the profile
(docs/adr/095: "may this patch be enumerated" is the patch's question,
"what am I in" is the person's). So a patch can publish no member list
while each of its members' profiles names it, and the member is the only
one who can change that, with a switch they have never been shown.

## Decision

**1. Signup says the profile is public.** Both doors (`SignupComplete`,
`InviteLanding`) mount one component, `PublicProfileNote`, under the
username and display name fields, which are the two things the page shows:

> Your profile is public. It shows your name and the patches you are a
> member of. You can hide any membership. Patches you follow are never
> shown.

One component because the sentence is a statement about privacy and two
copies would drift. Each clause is a property of `GetUserProfile`.

**2. The join sheet says where the membership will be listed, and offers
the switch.** One checkbox, "List me publicly as a member", ticked, with a
line under it that states the patch's own setting:

| `public_member_list` | Line |
|---|---|
| `everyone` | On your profile and on this patch's public member list. |
| `admins` | On your profile. This patch publishes only its admins. |
| `nobody` | On your profile. This patch does not publish its member list. |

followed by "Its admins and members see you either way", because a hidden
membership is still seen inside the room and "hidden" would otherwise
promise more than it does. If the setting cannot be read the line says
only "On your profile."

This is not the checkbox docs/adr/040 refused. That one was a signature:
ticking a box to agree to a charter. This one is a setting the person
already owns, moved to the moment it starts to matter, and the sheet
confirms the same whichever way it is left.

**3. The patch's setting is stated, never used to choose for the person.**
The checkbox starts ticked on every patch. Preselecting it from
`public_member_list` was considered and set aside: see below.

**4. The choice travels in the join request.** `POST
/api/v1/nodes/{slug}/join` accepts an optional `visible`. The handler
writes it before the write that makes the membership, so the order is
hidden, then joined, and a failure between the two leaves a hidden row
that is not a membership. An absent field changes nothing, which keeps an
older client's behaviour and keeps a rejoin from un-hiding a membership
its holder hid.

**5. It is a member's choice only.** A follow ignores the field: a follow
is never listed anywhere, and a hidden row counts toward no placement
(docs/adr/2026-09-18-a-hidden-membership-does-not-place.md), so honouring
it would let somebody drop out of the quilt's layout by accident. A join
that is refused changes no row.

## Considered options

- **Private profiles** (a profile that is a 404 to everyone outside).
  Rejected. For somebody who only follows, the page already holds a name
  and a join month. For a member it is the same as hiding each membership,
  which exists. For an admin, author or commenter it cannot be honest: the
  record names them by their acts (docs/adr/095, docs/adr/086), and a
  hidden page behind a name printed on a proposal protects nothing. The
  gap was never a missing control. It was a control nobody was told about.
- **Born hidden where the patch publishes no list.** The September
  precedent argues for it: a wrong retraction costs a click, a wrong
  exposure cannot be recalled. Set aside because a hidden membership makes
  no thread and places nothing, and nearly every patch publishes no list,
  so the default would quietly remove the connections the quilt exists to
  show. Telling the person and handing them the switch keeps the choice
  theirs and the cost visible. Worth revisiting if the hide rate stays at
  zero once people are being told.
- **Join, then hide with a second request.** Rejected: the membership is
  listed for the time between the two calls, and stays listed if the
  second fails, after the person asked for the opposite.
- **A person-wide "hide everything" setting.** Not built. It is a second
  control for a thing nobody has yet used the first one for.

## Not covered

Three ways of becoming a member never pass the join sheet: accepting an
invitation from its own button, being made admin when a patch is created
or a claim is set up, and being added by an attestation. They get no
statement yet. The first is the one worth closing next.

People who signed up before this were told none of it. Telling them is a
separate act and is not done here.
