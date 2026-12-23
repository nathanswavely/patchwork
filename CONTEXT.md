# Patchwork

Glossary for the Patchwork community organizing platform. Backend code uses
generic terms; the UI speaks textile. This file pins down the canonical
language so the two never drift.

## Language

**Patch**:
A single community entity (band, venue, collective). Flat and equal — no
hierarchy between patches. Backend term: node.
_Avoid_: group, community (as an entity name), stitch

**Unclaimed patch**:
A directory listing for a real place or organization whose owner hasn't
arrived yet. Follow-only: it can be followed and claimed, never joined —
membership in an organization that hasn't admitted anyone is a fabricated
relationship, and for the same reason it carries no governance and no
lining: agreement by an organization that hasn't arrived is fabricated
consent. Claiming turns it into that owner's patch.
_Avoid_: ghost patch, placeholder, stub

**Intro**:
The one email a quilt sends to an unclaimed patch's owner to say the page
exists (docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md).
Sent by an instance admin, after reading the whole message, to a contact a
person entered: an email address, or a link to message them on (usually
Instagram), never one the software found, and never on creation. Its
calendar paragraph is picked by reading the site once and can be
overruled. An email to the verification domain carries a claim link that
stands in for the email proof; a message on a link is copied out and sent
by hand and carries the ordinary claim page, since a social account proves
nothing about the domain. One per destination; a second is a resend,
chosen on purpose.
_Avoid_: outreach email (the admin page is "Outreach"; the thing sent is
an intro), campaign, drip, notification (it goes to someone with no account)

**Claim**:
An assertion of ownership over an unclaimed patch, pending proof — never a
reservation. One person's unproven claim doesn't stop anyone else from
proving theirs: claims on the same patch run concurrently, and the first
to verify (or be approved) wins; the rest are auto-rejected. A user holds
at most one open claim per patch. A verified or approved claim is a
single-use, expiring right to enter patch setup — until setup is
submitted, the patch is still unclaimed to every visitor, and an expired
claim simply makes the patch claimable again.
_Avoid_: lock, hold, reservation; "claimed" for a patch whose setup
hasn't been submitted

**Patch setup**:
The completion of a claim: the patch creation flow, prepopulated with the
unclaimed listing's data. A claim is creation with prepopulated fields,
not a handoff — the claimant can change anything creation allows except
the slug (the patch's existing public address) and the verification
domain (the trust anchor the claim just proved). Submitting setup is the
moment the patch becomes active, the claimant becomes its admin, and the
lining is adopted — shown out loud, exactly as at creation.
_Avoid_: handoff, transfer, onboarding

**Verification domain**:
The trust anchor for self-service claims on an unclaimed patch — the one
domain the platform has vetted as actually belonging to the organization.
Set only by instance admins and trusted contributors (auto-derived from
the website they supply, unless that domain is a shared platform like
Facebook or Gmail). Every self-verification method proves control of this
domain; without one, the only path to claiming is admin review. Distinct
from the website field, which is cosmetic and carries no trust.
_Avoid_: website (as a trust anchor), domain (unqualified)

**Archive**:
The end of a patch's public life, done from its danger zone by a patch
admin (or an instance admin, who is also the only one who can archive an
unclaimed patch). An archived patch vanishes from the quilt and every
route refuses it, but nothing is erased — memberships, events, and
history stay frozen in place. Not deletion: wipe erases, archive
preserves. The seamrip export zip is never called an archive in the UI.
_Avoid_: delete (as the UI word for this), remove, hide

**Restore**:
The instance-admin-only action that returns an archived patch to the
status it held before archiving, everything intact. Deliberately not
self-service — archive keeps its gravity because undoing it takes a
human with site-wide responsibility (docs/adr/034). Restore is silent:
the patch reappearing is the announcement.
_Avoid_: unarchive, undelete, reactivate

**Event**:
Something a patch hosts at a time and, optionally, a place — a show, a
meeting, a workday. Deliberately the same word in the UI and the backend;
the textile coinage "pin" is retired (docs/adr/027). It collided on every
side: the map's markers are literal teardrop pins and every one of them is
a *patch*, software readers hear "pinned post", and the UI had already
grown Events pages, routes, and notification labels while "pin" survived
mainly in docs. A term nobody reaches for when building the thing isn't
the thing's name.
_Avoid_: pin (retired), happening, gathering

**Event visibility** — **Public**, **Followers**, **Members only**:
Who an event is for, named for the role it reaches
(`events.visibility`, values `public` / `followers` / `members`,
docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-the-patch-allows.md).
Public is anyone; Followers is the patch's followers, members and admins;
Members only stops at members and admins. Set on the event form and as a
default on an event source, shown as a chip wherever a non-public event is
drawn, and enforced in Go on every read path rather than drawn in Svelte.
The patch's **follower permissions** sit above it as a ceiling: where
`events` is switched off, a Followers event is read down to Members only
and the row is never rewritten.

The event column and the node column no longer share a vocabulary.
`nodes.visibility` keeps `public` / `private` / `unlisted` and its own
meaning — a private patch is unlisted, not locked — and nothing above
applies to it. When both are in play, say "the event's tier" and "the
patch's visibility"; "private event" and "unlisted event" name nothing
now, and a comment using either is about the node column or is stale.
_Avoid_: private event, unlisted event, hidden event, secret event

**Going**:
A person's private mark that they mean to be at an event (`event_going`,
docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md). It puts the
event on that person's own My Quilt events and personal feed, and the
event's hosts read how many people are going, exactly. No surface lists
who is going, to anyone. Not an RSVP: an RSVP answers an invitation, and
there are none (docs/adr/093).
_Avoid_: RSVP, attendee, attendance, interested, guest list

**Event page** (the field):
The event's own page out on the web, where its publisher put it — the
ticket page, the venue's listing, the RSVP form (`events.event_url`,
docs/adr/079). Filled from the feed on every ingest path and offered as a
field on the event form. Distinct from the *event's page*, meaning its
Patchwork permalink, which is derived from its id and never stored; when
both are in play, say "the event's own page" for this one. Not an **event
link** below, which is a patch's presence on someone else's event. On the
detail page it reads "Tickets & details on {host}"; in outbound ICS and
RSS it rides in the description, because `URL` there is the permalink.
_Avoid_: external link, source URL, ticket link (it is often not tickets)

**Event link**, in the UI a **co-host**:
An explicit, mutual association between an event and a patch beyond its
owner — admins on one side propose, admins on the other confirm, and
either side removes it at will. A confirmed link makes the patch a
co-host: the event page reads "Hosted by" the owner and every co-host on
one line, and the event counts as that patch's activity. The owner keeps
the row (review, deletion, feed provenance) and may grant a co-host
**edit rights** (`event_links.can_edit`), which reach everything on the
event form except who the event is for
(docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-share-the-pen.md).
Flat — a link carries no role label; edit rights are a permission, not a
billing. Not a thread (threads are inferred; a link is declared), and
distinct from detach's territory: severing a link is "remove", never
"unlink" (docs/adr/032).
_Avoid_: tagged patch, on the bill, headliner/opener, unlink (reserved
against detach), shared event, co-owner (the owner is one patch)

**Patch links**:
The website and the list of labelled links a patch's admins keep, drawn on
the patch page as buttons in the admins' order, website first
(docs/adr/2026-12-06-a-short-domain-is-a-way-in.md). http(s) only. Not an
event link (a co-host) and not the short link below.
_Avoid_: link tree, bio links, socials (a link is whatever its label says)

**Short link**:
A patch's address on the quilt's **short domain**, if the operator set one:
`short.example/the-selvage`. It redirects to the patch page and is nothing
else: no page is served on the short domain, nobody is signed in there, and
it records nothing. Offered with a QR code under **Share** on the patch
page and in Patch Settings; a quilt with no short domain offers the page's
own address there instead.
_Avoid_: shortlink code, vanity URL, handle (the slug is the only name a
patch has), tracking link

**Cross-quilt mention**:
A display-only doorway on an event page pointing at a patch on another
quilt, named last on the "Hosted by" line as "Cool Band ⧉ other.quilt",
created when the owner pastes a remote patch URL on the event page (the
event form's co-host picker sends a remote URL there). Not an event link: no handshake, no calendar placement, no counts;
it has the standing of naming the band in the description
(docs/adr/032).
_Avoid_: remote link, federation link

**Thread**:
A connection between two patches, inferred from shared admins and members
— never declared, never drawn by hand. Followers don't make one: interest
is not overlap. A thread is what the quilt's proximity means, so it has no
control anywhere in the UI; the only way to make one is for people to
belong to both patches. Distinct from placement affinity, the broader
internal weighting the layout runs on (shared events, shared followers,
shared tags), none of which is a thread. A membership its holder has
hidden (docs/adr/006) feeds neither: hidden rows are excluded from every
placement-affinity term that reads memberships, the same way they are
excluded from the thread signal
(docs/adr/2026-09-18-a-hidden-membership-does-not-place.md).
_Avoid_: edge (the removed explicit-connection concept), link (that is an
event link, which is declared), connection (in UI copy — say thread)

**Member count**:
Admins plus members — never followers. A follower is an interested
observer, not a member; follower interest is its own count. The two are
never summed in anything user-facing.

One number, ungated. It counts every active member/admin row, including
memberships their holders have hidden (docs/adr/006) and rows a patch's
`public_member_list` withholds (docs/adr/095 decision 3). A count names
nobody — the visibility gates decide who is *listed*, not how many there
are — and the quilt already sizes a patch's tile by this number, so a
surface that counted under its own gate would contradict the front page
rather than conceal anything. The same holds for follower count. Where a
list is shorter than the count it sits under, the page says why if it can
(the roster note) and never restates the count to match the page.
_Avoid_: community size (ambiguous), total members (when it includes
followers), counting the loaded page of rows

**Follower count**:
How many people follow a patch, labelled "followers". Public at every
setting, like the member count, and never added to it. It is a number
only: there is no public list of who follows a patch, so the count leads
nowhere.
_Avoid_: following (as a count — that word is the **standing control**, a
person's own relationship, and "120 Following" above a "Following" button
reads as being about the viewer)

**Upcoming events**:
A patch's events that have not yet started — the number the patch profile
and the cards list state (the tree carries it as `upcoming_event_count`,
counted under the profile's rule). Distinct from **event count**, which is
every active event a patch owns or is linked to, past and future, and is
what sizes the quilt tile and what cross-quilt snapshots carry; a remote
patch's card therefore still says "events". The two are never labelled
with each other's word. A capped page of rows is never the count: reading five rows and
printing "5" is how a venue with forty shows came to advertise five.
_Avoid_: events (when the number is upcoming-only), event count (that is
the all-time number), "upcoming" alone as a label (it does not say what is
upcoming), future events (a second name for the same number)

**Tag**:
A label a patch wears, chosen by that patch's admins — many per patch —
from a single vocabulary curated by the instance admin. Patch admins pick
from the list, and may propose a word that is not on it (see **Suggested
tag**); only instance admins change the list itself. Tags power discovery:
filtering, onboarding interests, and the tag-derived motif. Shared tags
also weakly attract patches in the quilt — a declared similarity that
matters most for patches too new or thin to have member overlap, and that
never outweighs a single shared member. This attraction is part of the
placement algorithm, not a user-facing concept, and is not a thread.
There is no second classification system — "category" is this concept and
never a separate one. Tags never label people or events — an event matches
a tag through its patch.
_Avoid_: category, genre, topic, label (as a noun)

**Suggested tag**:
A word a patch's admin proposes for the instance's **tag** vocabulary,
worn provisionally by the patch that proposed it and invisible to everyone
else until an instance admin approves it. Until then it is not a tag: it
does not filter, does not derive a motif, does not attract patches on the
quilt, and does not travel in a member seamrip. Approving it makes it an
ordinary tag for the whole quilt at once, including any other patch that
proposed the same word. Declining it spends the word: it cannot be
suggested again, though an instance admin can still create it outright.
The vocabulary stays the instance admin's to change, and a suggestion asks
them to.
_Avoid_: tag submission (a person submits patches and events,
docs/adr/026), custom tag (no patch owns one), category (that is this
concept, see **Tag**)

**Missing-tag note**:
What a person suggesting a listing writes under "A tag you couldn't find":
free text for the instance admin who reviews the listing, cleared when the
review ends (docs/adr/2026-12-09-a-suggestion-can-name-a-word-the-list-lacks.md).
It is not a **suggested tag**: it writes no row in the vocabulary, nobody
wears it, and nothing is approved or declined. The admin reads it and adds
the word in the tag picker, or doesn't.
_Avoid_: suggested tag (that is a patch admin's pending row), tag request

**Quilt**:
The treemap visualization of all patches on one instance, placed by member
overlap (with shared tags as a weak attractor for patches that lack it). The quilt is a view, not an entity. By sanctioned metonymy, "the
quilt" also names the whole instance's community fabric as its people speak
of it — Connected Quilts, quilt icon, Quilt settings, multi-quilt. The
metonym never replaces "instance" in backend code.
_Avoid_: tree, map (for this visualization)

**Instance**:
One self-hosted Patchwork deployment. UI term: a Patchwork.
_Avoid_: site, server (when meaning the deployment)

**Patch admin**:
A person with the admin role on a specific patch. Customizes that patch,
including its tile appearance.
_Avoid_: quilt admin, moderator, owner (as a role name)

**Instance admin**:
A person with the site-wide admin role on an instance. Curates instance-wide
options; does not override per-patch choices. Their reach into any individual
patch is **custody**, never rank (docs/adr/115).
_Avoid_: quilt admin, superadmin

**Custody**:
The standing an instance admin holds over a patch that has no admin of its own,
and only for as long as that is true (docs/adr/115). A patch nobody has claimed
is held for its calendar, so its events, feeds and submissions are the instance
admin's to keep alive. A claimed patch whose last admin's role ended for
inactivity is held only to hand back: the one act is putting an admin in place, because its
members are still there and running their patch was never the steward's job. A
patch with an admin is held by nobody else at all. Distinct from the instance
admin's own surfaces (tags, claims, legal documents, reports, archive, the
quilt's identity), which were never a patch's to hold and so are not custody.
The decided rule, not yet the running code: the handlers still grant an
instance admin every patch-admin verb everywhere, deferred on purpose while the
reference instance is young (docs/adr/115, "Deferred on purpose").
_Avoid_: override, superadmin access, god mode, break-glass (deliberately not
built)

**Steward**:
A person publicly accountable for how a quilt is run, named on its Label.
Stewardship is a stated responsibility, not a permission: holding the
instance-admin role never publishes a person, and a person without it can
still be a steward. Each steward owns whether they are listed and says in
their own words what they look after; a handle alone is enough, no legal
name required. A Label always names at least one — the buck stops
somewhere — but no one is conscripted into being the face. The people who
govern the commons are these same stewards doing the money-specific part
of the job, never a second role.
_Avoid_: quilt admin, operator, maintainer, owner, host (that is the
fiscal host or the machine)

## Shell & navigation

**Global bar**:
The single slim top bar that persists on every screen: context crumb, a
contextual search, the notification bell, and the user menu. The bell and
user menu never move. The bar has no create button: adding a patch or an
event is two rows of the user menu ("Add a patch", "Add an event"), which
also holds the person's own pages (profile, Dashboard, Settings), About
above the Label, the display menu and logging out. The Dashboard is
reached from there at every width and is not an item of the discovery
rail. A signed-out visitor has no user menu: the bar offers Sign Up (and
Log In where there is room) and the display menu in the avatar's slot.
_Avoid_: top bar (per-context), header, navbar

**Context crumb**:
The global bar's leading slot. The quilt mark alone in discovery; mark /
patch name in a workspace; mark / Administration in the admin panel. The
mark is always the exit home.
_Avoid_: breadcrumb (it is not a path trail), logo

**Workspace**:
A patch's full-screen management and participation surface at the
canonical patch URLs (/patches/:slug/governance|members|events|settings;
/manage/* survives only as a redirect — docs/adr/003). Takes over below
the global bar with its own top-level nav. Not admin-only: members vote
there, followers can browse.
Design analogy: a GitHub repository — analogy only (docs/adr/005 records
why "repo" was rejected as a name). Chiefly an architecture word: the UI
speaks it in exactly one place, the patch profile's overflow ("Workspace
view"), and reaches it everywhere else by naming the room — Governance,
Members, Events, Settings (docs/adr/042).
_Avoid_: repo (collides with the git-backed governance repos), patch admin
area, manage area, workspace (as the label on a patch profile's primary
way in — that door names a room or does not exist)

**Scope**:
The switch between seeing "My Quilt" and the whole instance. A discovery
concept — it does not exist inside a workspace or the admin panel.
_Avoid_: workspace (as the switcher label), lens, view, filter (that word
belongs to tag filtering)

**My Quilt**:
The scope showing every patch a person has a relationship with — admin,
member, *and* follower alike. Deliberately wider than belonging: scope
answers "what do I care to see", not "where do I stand", so a person who
only follows still has a quilt of their own. This is the one place follows
sit beside memberships; the role mark still distinguishes them wherever a
relationship is drawn, and a follow never becomes a membership because it
appeared here. My Quilt is per-person and applies identically to every
surface that renders the quilt's patches — treemap, cards, and map.
Patches followed on other quilts appear here too, grouped by their source
quilt and never intermingled with home patches; a remote region can only
ever hold follows, since membership doesn't cross quilts.
_Avoid_: my patches (implies membership only), my memberships, joined

**Filter**:
The standing narrowing state — the tag selection plus the search chip —
that narrows every discovery surface at once: treemap, cards, map, and
events. Independent of scope: it stays on until the person clears it, so
it must never be silently active — its home is the filter chips, and
clearing is always one step. Session-ephemeral: reload clears it; nothing
else does. Filtering is a discovery concept, like scope.
_Avoid_: facet, refinement, tag search, category filter

**Filter chips**:
The filter's control and indicator, one thing: the full tag vocabulary
as toggleable chips, the search chip among them, living on every
discovery surface — over a canvas's top edge (quilt, map), at the top of
the page flow elsewhere. Wherever narrowing bites, the chips stand on
it; non-discovery pages carry nothing, since nothing on them is
narrowed. Collapsible to a single badged button — one shared preference,
open by default on desktop, closed on mobile; on mobile canvases the
chips open as a sheet, which is open-while-using, never a preference.
_Avoid_: filter card (retired), filter bar, chip row, tag toggles

**Search chip**:
The search query's standing form: a chip among the filter chips, set
only by the search dropdown's "Show matches on the quilt" row, cleared
like any tag chip. Typing alone never sets it — narrowing is always an
explicit act.
_Avoid_: saved search, active query, query lens (internal shorthand only)

**Quilt order**:
The cards list's default order: the order the layout engine placed the
tiles — the largest patch at the quilt's centre, then outward by affinity
to what is already placed. The list reads the quilt, so the two panes
state the same thing in two mediums, and the ranking needs no explaining
because it is drawn on screen beside it. Not a computed ranking: it is
the placement order the layout already produces. A→Z is the one
alternative offered, for looking a name up rather than finding something.
**Recently added** is the third: how new a patch is to the quilt, which is
when its community arrived if one has and when its listing appeared if not.
That is a looser question than the bulletin's, deliberately — an unclaimed
listing has no arrival (see **Bulletin**), but it does have a day someone
added it, and an ordering can use it where an announcement must not.
_Avoid_: relevance, recommended, ranking, sort order (as the concept —
that is the control, not the order), alphabetical (as the default)

**In view**:
The patches inside the canvas's current viewport, and the lens that narrows
the cards list to them — a toggle on the list, off until someone turns it
on. The first surface-local lens: it bites on the quilt and the map and has
no meaning on the events page, so unlike scope, filter, and query it does
not travel with a person from surface to surface. Never addressable — quilt
space is re-sewn as membership changes, so a saved viewport would come to
mean other patches. Distinct from what the layout code calls visible, which
is a patch passing the filter.

It needs two panes on screen at once, so it is absent where there is only
one: on a phone, where the panes toggle, and wherever the **cards pane**
has been put away, since there is then no list to narrow. Absent, not off
— the setting is kept and bites again when the second pane returns.
_Avoid_: visible (that word belongs to the filter), viewport (in UI copy),
bounds, this area

**Discovery mode**:
The standing surface that asks one question — what are you drawn to — and
answers with a short list of patches wearing those tags, followed inline.
Reachable by anyone at any time, anonymous visitors included, and never
spent by being used. Its whole distinction from the quilt is the asking:
the quilt shows everything and asks nothing, so discovery mode carries no
canvas and ends in follows rather than navigation. What it puts forward
comes from what this quilt wears and what is happening on it, never from
what other people follow. Its question is the one place a tag says how many
patches wear it: unscoped and whole-quilt, where that number is simply true.
The filter chips stay plain, because there the same number would describe a
corpus the person is not looking at (docs/adr/022).
_Avoid_: recommendations, for you, personalized, browse, onboarding (that
is Welcome's first step, which discovery mode is not)

**Bulletin**:
The one broadcast Patchwork sends: a monthly, complete, unranked list of
the patches that have become active since the last one — became active,
never a directory row appearing. Off unless a person turns it on, offered
as a named choice at the end of discovery mode. Every other notification is
a consequence of a relationship the recipient already holds; this is the
single exception, and it is a bulletin rather than a digest precisely
because nothing in it is selected.
_Avoid_: digest, roundup, newsletter, highlights, what's new for you

**Search**:
The global bar's contextual search: an autocomplete dropdown over the
entities of the current context, opened by typing, resolved by picking a
result. Context decides the corpus — discovery: all public patches and
upcoming events, plus the one action row that sets the search chip and (when
submissions are open) a navigation row to suggest a missing patch — the
suggest row leaves for the submission form like any result, and never sets
the chip, so "the one action row" still names the narrowing act alone;
workspace: that patch's members, proposals, documents, events; admin
panel: users, reports, submissions. Never instance-wide people: people
appear only where a context legitimizes the result (a workspace's
members, the admin panel's users) — people are discovered through
patches. In discovery, search starts where the person stands: opened
from My Quilt it searches My Quilt (follows on other quilts included, from
their snapshots) and says so on a chip, "Searching in My Quilt", whose X
widens that one search to the whole quilt without moving the page; opened
anywhere else it searches the whole quilt and shows no control. On a phone search is a screen of its own, results a full-width list, left by its back arrow. Code artifacts keep the older "finder" naming (WorkspaceSearch,
finderProviders); prose does not. Shares its implementation with the patch
picker, and is not one: search goes somewhere, a picker fills in a field.
_Avoid_: finder, scoped finder (renamed), search index, command palette,
global search

**Patch picker**:
A form field that chooses a patch from the quilt's public set — typed
into, resolved by choosing, and it goes nowhere: the chosen patch becomes
a value in whatever the surface is about to do. Used wherever something
must be pointed at a patch: routing an aggregator's name through a
crosswalk entry (docs/adr/056), proposing an event link (docs/adr/032),
and naming the patch an event is for (docs/adr/026). A patch it will not
accept is shown and refused with the reason rather than hidden — absence
would read as "not on this quilt", and so does a patch the listing never
carried: where the answer includes patches of your own, the corpus is the
public set widened by your own memberships, private ones included. Where it
stands in for a select, it opens on its corpus before anything is typed:
someone with three patches to choose between should not have to guess a
name to see the three. Not search, though it is the same dropdown: search's
corpus follows the context you are standing in, a picker's follows the
question the field is asking.
_Avoid_: patch finder, patch search, patch selector, autocomplete, typeahead

**Admin panel**:
The instance admin surface at /admin. Gets the same full-screen takeover
treatment as a workspace, and the same shape (docs/adr/2026-09-17-an-admin-tab-answers-one-question.md): five tabs,
each answering one question the admin arrived with. **Overview** (what is
waiting on me, what is unattended), **Review** (the decision queues:
reports, patch submissions, event submissions, claims, suggested tags),
**Users**, **Settings** (how this quilt is configured: quilt settings, the
Label, legal documents, the tag vocabulary, neighbors, aggregators, visitor
counting, archived patches, proving admin) and **Audit log**. Review and Settings carry a
sidebar, the same one a patch's Settings has; a section's URL is its tab's
plus one segment (/admin/review/claims, /admin/settings/legal), and a tab's
bare URL lands on its first section. The Review tab wears the count of
what is waiting, read from the Overview's own inbox so the two never
disagree. Before that record every page was a top-level tab, fifteen across; those
flat paths redirect.
_Avoid_: admin area, dashboard (that is the user's personal page), queue
(as the tab's label: the tab is Review, and a queue is one section of it)

**Overview**:
The admin panel's landing page. It shows what is waiting on the instance
admin's decision and what is unattended, and nothing else: no size, growth,
or activity figures. Something is on it only when the next act is the
instance admin's; what waits on somebody else (a claimant still setting up)
is not. Decisions a person is waiting on come first; routing work nobody is
waiting on (unrouted names) sits below them. Below that is what is broken or
unattended and the instance admin's to mend, which under custody
(docs/adr/115) means the instance's own machinery and patches held in
custody; a claimed patch with no admin leads it, and a fault on a patch that
has admins of its own never appears. Standing conditions (mail is off, the
admin holds no passkey) are stated plainly, never nagged or dismissed. A
quilt with nothing waiting shows a quiet page. Last on it is the version the
quilt runs, and the **update notice** when there is one.
_Avoid_: admin dashboard, stats, KPIs

**Update notice**:
What an instance admin is told when a newer release exists
(docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md):
a statement on Overview and one bell. It exists only on a quilt whose admins
turned the daily check on, reaches instance admins and nobody else, and
never updates anything.
_Avoid_: auto-update, upgrade prompt, changelog (that is the repository's
release notes)

**What's new page**:
A public page a quilt's stewards write to say what has changed for their
community, at `/whats-new` (same record). One document, signed by the quilt.
It notifies nobody and keeps no record of who has read it, which is what
keeps it from being a second broadcast (see the bulletin, docs/adr/076). A
quilt that has written nothing has no such page.
_Avoid_: changelog, release notes (the project's, written for operators),
announcements, "what's new for you"

## Layout & spacing

**Gutter**:
The inset between the viewport edge and content. Exactly one gutter applies
to any point on screen — it is set once by the shell and never re-applied
by a page or a surface inside it. Distinct from a card's own inner padding,
which is a different token on a different scale: shrinking the gutter for a
phone must not shrink what's inside the cards.
_Avoid_: sashing (that is the framing between remote-quilt regions — it
lives on the quilt canvas, not in page layout), margin, page padding,
container padding

**Card**:
A bordered surface holding something that could move — an item that would
still make sense on a different page (a patch tile, an event, a member, a
proposal in a list). Sections of a page are not cards: a settings section
is the page, so it separates with a heading and a rule, not a box.
_Avoid_: panel, box, tile (that is a patch on the quilt), section (a
section may or may not be a card)

**Cards pane**:
The discovery surface's second half: the column beside the quilt or the
map that holds the **patch cards**, and on a desktop the slot a **docked
profile** takes. On a phone there is no beside — the panes toggle and this
one fills the screen.

A reader can **put it away**. Shown or hidden, one bit and nothing between:
a narrower pane is a worse list and a barely better quilt, so the only
choice worth offering is whether the list is there. Shown is the width it
has always had; hidden gives the whole window to the canvas, which is the
signature visual and was never something a reader could ask to see all of.
An arrangement rather than a lens, so it persists, the way the collapsed
rail and the collapsed chips do and the filter, the order and **in view**
deliberately do not.

It arranges the room, so the control is the shell's rather than the list's,
and it never lives in the pane's own header: it parks against the pane's
edge and travels with it, because a control that can delete its own
container cannot live inside it. It is the rail's toggle mirrored — the two
edges of one room, learned once. Hiding suspends the **in view** lens rather
than clearing it: there is no list to narrow, and the reader's setting is
not the app's to discard. A docked profile opens the pane for as long as it
is docked, for the same reason — the room makes space for what was asked for
without overwriting what was chosen.

Not the list (a docked profile can occupy the pane and is not a list) and
not a panel in the **Card** sense.
_Avoid_: sidebar (the rail is the sidebar), drawer, list pane, results
panel, collapse (the rail collapses; this one is hidden), minimize

**Patch card**:
A patch as rendered in a list — its cover, name, counts, a line of
description, and the viewer's standing with it. The one rendering of a
patch outside the quilt, and deliberately the same one wherever it
appears. It has one home: the **cards pane** beside a discovery surface,
which on a phone is the list view filling the screen. It sits in a grid
where tapping a card is already the convention, so the standing stays a
labelled chip in the cover's corner rather than an invitation repeated
eighteen times — labelled, because follower, member and admin are the
ladder a reader is here to learn and an unlabelled glyph teaches nobody a
word.

Previewing costs a gesture the device can spare: where there is a pointer,
pointing at a patch previews it — its card highlights in the pane — and
clicking opens the patch. Where there is no pointer there is only one
gesture, so the first tap opens the **docked profile**. The quilt and the
map behave the same way as each other on the same hardware.

A card is never what a surface hands back to a tap: what a patch is gets
answered by the patch's own profile, docked. The card's job is to make a
list of patches readable, and a list is the one place it lives.

Not a tile (that is a patch drawn as fabric on the quilt) and not a remote
patch card (that is another quilt's patch, read-only).
_Avoid_: peek sheet, sheet (a Join sheet is an interstitial statement
passed through, not a preview glanced at), preview, tile, popup, docked
card (retired — a surface hands back the docked profile)

**Docked profile**:
A **patch profile** shown over a discovery surface — the quilt, the map or
the list — attached to an edge of it: docked at the **foot** on a phone,
docked in the **cards pane's slot** on a desktop. One thing in two forms,
and which form a reader gets follows the room on screen, never how they
arrived. It is the profile itself and not a summary of one — the same
rendering the page shows, so a patch has one face and it cannot drift.

At the foot of a phone it has two heights. At **rest** it is the same
height on every patch, showing the cover, the name and the relationship
row, which on a phone sits directly under the cover so that a long
description cannot push it off screen. **Pulled up** it shows everything
and scrolls, stopping short of the top of the screen. A **scrim** lies
behind it: light at rest, where it takes no touches and the surface behind
stays live, and full once pulled up, where a tap on it brings the profile
back to rest.

A discovery surface is the only thing that hands one back. Everywhere else
a patch is named — an events list, search results, a notification, inside
the workspace — its link opens the page, because there is no set being
worked through that a reader would lose.

On a phone it has two heights and no third. At rest it shows the profile's
**head** — cover, name, counts, and the relationship row — painted on the
first frame from the row the surface already fetched, and completed by one
request for what a quilt row cannot know: a ban that suppresses a rung, an
open claim, and the upcoming-event count, which is never the all-time count
sitting beside it on that row. Pulled up it is **full screen**: the whole
profile with its glimpses, and the pull is what fetches them. In the pane's slot there are no heights: the room already
shows a surface and a profile at once, which is the reason that form is a
panel beside the surface rather than a sheet over it, and a reader wanting
the profile alone has the page.

The surface underneath stays alive but idle, never torn down, so dismissing
returns the reader to what they tapped from — the canvas at the zoom and
pan they left it, the list at the row they had reached.

Opening one is a navigation — it takes the profile's address — and its
height is not: there is no address for a half-open sheet. Choosing another
patch while one is open replaces that address rather than pushing a second,
so one dismissal does not walk back through every patch a reader glanced
at. Full screen
leaves nothing of the surface showing, so the tap-behind that dismisses it
at rest is unavailable there; it closes by the handle, the dismiss, or
back.

The container is chosen by the room and its occupant by the address, so a
remote patch docks its **remote patch card** — one gesture on a My Quilt
surface where local and remote patches sit side by side, rather than a tap
that means two things depending on a chip in a tile's corner.

Holds the patch a reader chose until they choose another — a pointer
sweeping the canvas previews, and a preview never replaces what is open.
No lens closes it either: narrowing a set is not a request to stop reading
what is open, and the patch it names need not be in the narrowed set. On a
phone the canvas chrome steps aside while one is docked — one temporary
overlay at a time — so the lenses wait until it is dismissed; in the pane's
slot they stay live and the surface re-narrows behind it. Changing **scope**
is not a lens but another address, so it closes what is docked.
_Avoid_: peek sheet, sheet (the Join sheet is an interstitial passed
through; this is the profile, docked), bottom sheet, drawer, modal (it is
never modal — the canvas behind it stays live on a desktop), preview

**Person card**:
A person as rendered anywhere they are named — avatar, display name, their
standing in the patch at hand, and the way through to their Profile. The one
rendering of a person outside their own page, and deliberately the same one
in the Members room, on a notice's replies, and beside an event's organizer.
It follows the patch card's gesture rule rather than inventing a second one:
where there is a pointer, pointing at a person previews them; where there is
not, the first tap opens the card and the card is how the profile is reached.
A person's Profile is this card at full page size.

Its last section is the **contact card** — the items that person shares with
a patch this viewer is also in — and that section is the one part that
differs by who is looking. It is absent far more often than it is present,
so the card has to be worth opening without it. Never a directory: a person
card is reached from somewhere a person already stands, never from a search
over people.
_Avoid_: member card (an admin is not a member), user card, profile card,
contact card (that is the data the last section shows), hover card, popup

**Interruption**:
The one other thing that earns a border: a surface that is loud on purpose
because it breaks the reading flow — a danger zone, a warning callout, an
unsaved-changes banner. A closed category, deliberately small, so that
"but this needs a box" can't re-admit page sections as cards.
_Avoid_: alert card, notice card, banner (that is the global bar's word)

## People & profiles

**Person**:
A human with an account, as the UI speaks of them. Deliberately no textile
coinage — people are not artifacts; the textile vocabulary is reserved for
the things people make and do. Backend term: user. The role words (admin,
member, follower) carry the relationships.
_Avoid_: quilter (brushes against quilt, the instance view), maker,
stitcher (collides with the removed stitch concept)

**Profile**:
A person's public page at /users/:username — name, avatar, bio, and their
visible memberships, each showing its role (admin or member) so the
contributor ladder is legible. Follows never appear on a profile; only the
person sees their own follows. Readable by anonymous visitors. The person's
federated actor carries identity only (name, bio, avatar); memberships
appear on the profile but never federate, so hiding one takes effect
immediately on every surface the instance controls. A patch's equivalent
public page is the patch profile.
_Avoid_: account page (that is settings), dashboard (the personal page),
profile (unqualified, when a patch is meant — say patch profile)

**Username**:
A person's permanent handle, chosen by them at account creation — never
derived from their email address, never assigned. Lowercase letters,
digits, and hyphens only; immutable once chosen, because it is the
profile URL (/users/:username) and the federated acct: identity.
Usernames share one namespace with patch slugs (WebFinger resolves both),
so a username can never claim an existing patch's slug. Reserved words
(admin, patchwork, …) can't be claimed by anyone.
_Avoid_: handle (informal), account name, login (nobody logs in with it)

**Membership visibility**:
A per-membership choice owned by the member: visible or hidden. One switch
controls both directions — whether the membership appears on the person's
profile and whether the person appears in the patch's public member list.
Default: visible. A hidden membership is still seen by that patch's admins
and members inside the workspace. There is no profile-only or list-only
hiding; the two surfaces never disagree. The patch's own **public member
list** setting can withhold the list on the patch's side, but never puts a
hidden membership back — this switch is the member's, and only ever loses
an argument in the hiding direction.

The profile and the member list are where the switch is *read*, not the
whole of what it means. The rule is that no public read names a membership
its holder hid, and a surface that names people by something only a member
can do is such a read: a patch's voter list is a member list assembled from
the other end, and named one until it was fixed. Where withholding a name
would damage a record, the name is **substituted**, not the row dropped —
see `HiddenMemberName` beside `DeletedAccountName` in
`internal/handler/deleted_accounts.go`, which is the same move for a
different reason. Deliberately still named, because the act is the person's
own public speech rather than a byproduct of membership: a proposal's
author, a comment's author, a candidate standing for a seat.
_Avoid_: private membership (collides with private patches), profile
visibility (it is per-membership, not per-profile)

**Public member list**:
Who a visitor sees listed on a patch: **everyone**, **admins only**, or
**nobody** (docs/adr/095). A patch-level setting owned by its admins,
edited at Patch Settings → Roles and requests, and the answer to a different question
from membership visibility — "may this patch be enumerated" rather than
"is this person listed". It only subtracts: the listing's gate is this
setting *and* the member's own switch. It withholds identities, never the
count — a patch's member count stays public at every setting, because the
quilt draws its tile from it. A patch whose size is itself sensitive wants
a private patch, not this. It governs the patch's own surfaces (the member
list, the profile's glimpse, the workspace tab) and stops at
/users/:username, where what a person says about their own memberships
stays theirs.
_Avoid_: private members, member privacy (the members are not what is
private; the list is), roster (fine in an ADR, not a UI word), hidden
members (that is membership visibility)

**Public governance record**:
Whether a patch's deliberation can be read from outside it: **everyone** or
**nobody**. A patch-level setting owned by its admins, the sibling of the
public member list and asked in the same grammar — "may this patch's
decisions be read" beside "may this patch be enumerated". It covers what
the patch argued and decided: proposals and their bodies, the discussion
under them, attestations and the names they seat. It does not cover
**charters**, which carry their own per-document visibility and are
published one at a time; it does not cover the **lining**; and it does not
cover counts.

Two rungs, not three. The public member list has a middle rung because a
roster is a list of names with a natural subset. A deliberation record is
prose that names people inside itself — a nomination's subject is in its
own title — so there is no state between open and closed that says what it
means.
_Avoid_: governance visibility (that is a charter's, per document),
private governance (the governing is not private; the record of it is),
anonymous proposals (there are none; the record is readable or it is not)

**Contact card**:
Every way a person is willing to be reached, kept once on the account. The
card is a set of **contact items** — one phone number, one email address to
reach them at (never the sign-in address), one handle, one line of plain
text — each carrying its own kind, so a channel is a fact about the item
rather than something typed into the value. The card has no fixed length
and no required item; an empty card is the normal starting state.
_Avoid_: contact info (say the card, or an item), contact details, phone
number (one item of it), private contact (all of it is private; say "shared
with" a patch), directory (there is no people search)

**Contact sharing**:
The disclosure a single item carries into a single patch, chosen by its
owner and by nobody else. Every pairing is decided on its own and nothing
is ever shared by a rule, a default, or an act of the app: there is no
share-with-everything, so a patch joined later starts shared with nothing
and a person is never surprised by a room they did not hand something to.
A shared item is seen by that patch's admins and members, and by them
wherever they look: in the patch's Members room, and on the person's
profile, which shows a visitor exactly the items they could already have
read by walking into a room they share. The profile is a window onto that
audience, never a wider one, and it never names the patch an item came
through — an item shared through a private or hidden membership shows the
same as any other. Nothing is public, nothing federates, and a follower has
no room to share into. A second axis beside membership visibility, not a
second visibility switch: visibility says whether a membership is *known*,
sharing says whether the people already in the room can *reach* you
(docs/adr/083).
_Avoid_: visible/hidden (that pair belongs to membership visibility), public
(no item ever is), all/everyone (there is no such choice), default

**Role mark**:
The icon that carries a person's relationship to a patch, used the same
way everywhere the relationship shows: heart = follower, three users =
member, wrench = admin. On a quilt tile the relationship is a corner mark
in the bottom-right, and the star there means belonging — patches where the
person is a member or admin — never a follow; a followed patch is marked
with the heart. Where space allows, the mark is paired with its word rather
than standing alone.
_Avoid_: star for follows, favorite, bookmark, owner (as a role name)

**Patch profile**:
A patch's public face at /patches/:slug, shown in one of two homes: as a
**page**, and — where a discovery surface is on screen to keep — as a
**docked profile** over it. One address either way, and which home it
lands in follows the room, never how the reader arrived: a link opened
cold has no surface to sit over.
Read at a glance: cover, description, and a glimpse of each of the
patch's surfaces. Deliberately not the workspace and deliberately without
the workspace's tab row; a person with standing enters through the
glimpses themselves — each one both a preview of a room and the way into
it — rather than through a door named for the container. Two named doors
sit in the header rather than in a glimpse: "Settings", shown to the
patch's admins because that room has nothing to preview and so can have no
glimpse of its own, and the overflow's "Workspace view", a fallback that
exists because it costs nothing, not because the glimpses need it. Paired
with a person's Profile, which does the same job for a person.
_Avoid_: patch page (too vague — every /patches/:slug/* URL is one), patch
home, landing page, lobby

**Relationship row**:
The one row of controls on a patch profile, and the only thing on the page
that is a control rather than a glimpse. It says where the viewer stands
and offers the next rung, and it holds nothing else — no navigation, no
contribution, no moderation. At most two controls in any state: a standing
control, and the next rung if there is one. The rung's word is always
"Become a member"; "Join" belongs to joining the quilt and is never used
for a patch.
_Avoid_: action bar (it holds one kind of act, not all of them), CTA row,
join buttons

**Standing control**:
The resting form of a person's standing with a patch — "Following",
"Member", "Admin" — shown as a control rather than inferred from whatever
verb happens to be on offer. Leaving is inside it, never beside it:
Unfollow and Leave are its menu, so departure costs one deliberate extra
step and the exit never sits at the weight of a rung. It is the only place
standing is stated on a public page, so a member learns the page knows
them without having to read the word "Leave".
_Avoid_: follow button (it is not a toggle), membership badge (a badge is
not clickable), leave button

**Requester**:
A person who has asked to join an approval-required patch and has not been
answered. Outside the ladder, not a fourth rung on it: a request is an
outstanding ask, not a relationship, so it confers no standing, no role
mark, and no thread, and the requester is absent from the member list and
the member count until an admin admits them. A request sits beside
whatever standing the person already has rather than replacing it
(docs/adr/2026-12-02-a-request-sits-beside-a-follow.md): a follower who
asks is still a follower while they wait, and stays one if the request is
withdrawn or turned down. Unfollowing does not withdraw it, and a
requester with no standing may follow while they wait.
_Avoid_: pending member (a request is not a diminished membership),
applicant (there is no application), prospective member

**Request control**:
The resting form of an outstanding request — "Membership requested" — in
the place the member rung would sit, beside the standing control or Follow,
and under the standing control's discipline: Withdraw is inside it, so
retracting costs the deliberate step departure costs. It is a sibling of
the standing control, never one of them: it states no standing and wears
no role mark, because a request confers none, and it is muted where a
standing is not. A follower who has asked sees both: Following and
Membership requested.
_Avoid_: standing control (a request is not standing), pending badge (a
badge is not clickable), cancel button

**Invited**:
A person an admin has asked into a patch by username and who has not yet
answered (docs/adr/098). The requester's mirror image: the ask runs the
other way and the answer is theirs. Not a member and not a requester — no
role, no thread, absent from every count, listing, audience and electorate
until they accept; declining leaves no row, or only the follow. A follower can be invited too,
and the invitation sits beside the follow
(docs/adr/2026-12-02-an-invitation-sits-beside-a-follow.md): they stay a
follower while they decide, declining or a rescind leaves them following,
and accepting makes them a member. It is how a follower becomes a member at
an admin's asking, since an admin cannot promote one (docs/adr/117). The
membership status of an invitation with no standing is `invited`; on a
follower's row it is `memberships.invited_at`, and `openInvitation` reads
both. A request stays `pending`. An invitation names the admin who
made it (`memberships.invited_by`), on the invited person's patch page and
Dashboard and on the patch admins' Members tab and Roles and requests,
and the name goes when the invitation is answered.
_Avoid_: pending (that is a request nobody answered), requested, pending
invite, invitee (in UI copy — say "invited")

**Removal**:
Ending somebody's membership without their asking
(docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md). The
row goes to `left`, as if they had left, and they may come back through the
patch's ordinary door, so on an open patch a removal keeps nobody out. Who
removes follows the patch's decision method: the admin on an admin-decides
patch or one that decides at meetings, a **removal proposal** the members
vote on everywhere else, which the person named reads and does not vote
on. A follower is never removed, only banned.
_Avoid_: kick, expel, remove (for a ban; they are different acts)

**Ban**:
A removal that also closes every door, following included, until it ends
(`memberships.banned_until`, or never). An ended ban leaves the person
outside, not back in. An **interim ban** is one an admin places at once
while a removal vote runs; that vote is 48 hours, and if it does not carry
the person is back exactly as they were. Not a suspension: that is the
instance admin's quilt-wide act on an account (`users.suspended_at`).
_Avoid_: block, suspend (in a patch), removed (as the word for banned)

**Adder**:
The person who put a patch on the quilt by suggesting it, recorded in
`nodes.submitted_by`. Adding is the whole of it: an adder holds no role on
the patch and gains none when it is claimed. Named only if they turned on
"Show my name on patches I add" (off by default): then an unclaimed patch
says "Unclaimed. Submitted by" with their name and their profile lists it under "Brought to the quilt".
Once the owner arrives the line leaves the patch page, and the owner may
take the patch out of the adder's list. A list, never a count
(docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md).
_Avoid_: founder, creator, owner, contributor score, points

**Trusted contributor**:
A person the calendar's reviewer has said need not be reviewed. The grant
is given by whoever would otherwise review, explicitly, and never earned
automatically
(docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md).

On an unclaimed patch that is an instance admin. Their grant has a scope:
the whole quilt, or one patch. The quilt-wide grant waives every queue the
instance admin holds alone: events on any unclaimed patch, and the review
of a suggested listing, which lands as an unclaimed patch at once. The
per-patch grant is the same standing on one unclaimed patch and nothing
else, and the ordinary way it is given is at the moment an instance admin
approves that person's patch suggestion, where it is offered as a checked
line the admin may uncheck: approving a listing is a judgement about the
place, and letting its suggester keep its calendar is a second judgement
the admin should see before making. It ends when the patch is claimed,
because the calendar it opened now has an owner.

On an active patch it is that patch's own admins, and never an instance
admin: the quilt-wide grant is not read there. It is offered on the review
card, as an unchecked line beside approving a suggestion, with "Invite to
join" next to it. It is narrower than on an unclaimed patch: the holder
posts their own events without review, makes them repeat, and edits what
they made, all of it public. Feeds, CSV upload and co-host links stay with
the patch's admins.

Either way it is orthogonal to patch roles and is not a rung between
follower and member. It adds no vote, no place in the member list or the
member count, no thread, and no reading of what the room keeps. A
membership replaces it, and a ban ends it. Trust is per-instance, and
standing on another quilt earns it nowhere.
_Avoid_: correspondent, steward, keeper, moderator, contributor (alone),
trusted user, patch contributor, suggester's rights

**Trust request**:
A person's ask to an instance admin to become a trusted contributor on
unclaimed patches. It is made in two places, which are one component: the
event form, when the event is about to queue on an unclaimed patch, and
that patch's own page at `/patches/{slug}/contribute`, which other surfaces
link to. Neither is in navigation or account settings: nobody should go
looking for a rank. From the form it names a scope, that patch by default,
more unclaimed patches, or the whole quilt; from the page it names that
patch and no other. It may carry a short message. One open request per
person. It is answered, never merely seen: an instance admin approves it at
whatever scope they judge right, wider or narrower than what was asked, or
declines it, and the requester is told either way. A declined person may
ask again after a while, because a person is not a word to be spent. The
asker may withdraw a waiting request, which tells nobody and starts no
wait. A named patch that is claimed before the answer drops off the
request, and a request with nothing left resolves itself as moot. Active
patches are never askable: there the grant is the patch's own admins' to
offer, and what a suggester is offered is membership.
_Avoid_: application, apply (both read as a job posting), trust
application, contributor request, promotion request

**Community-submitted**:
The label every event on an unclaimed patch wears: recorded by the
community, not announced by the organization. Derived from the patch's
unclaimed status, never stored per event — even an instance admin's event
on an unclaimed patch carries it. An event suggested to an active patch
and approved by its admins is simply an event: adoption erases provenance.
Said on the event's own page and once on the patch, never on a row of an
events list, where it would sit on most rows (issue #575).
_Avoid_: unverified (doubts the event, not the source), unofficial
(apologizes for it), community-recorded

**Session**:
A person's signed-in presence in one browser or device — the thing a
cookie holds. Deliberately has no textile coinage: the UI says plain
"session" and "active sessions", because a security surface where someone
decides which of their devices to sign out has to be read literally, and a
quilt metaphor would only fog it. A person sees and revokes only their own
sessions; no one, not even an instance admin, sees another's. Each carries
a coarse device label ("Chrome on Windows") derived from the stored
User-Agent — recognition, not fingerprinting. Signing out the current
session is logout; "sign out everywhere else" keeps it and cuts the rest.
_Avoid_: any textile term, login (the act, not the standing state),
device (a session is per-browser, not per-machine)

## Onboarding

**Intro card**:
The one-line strip a signed-out visitor meets on their first landing on
any public surface except the quilt: that this is a quilt of the
communities around them, and the way to the About page. Overlaid on a
corner of the surface, never covering it. Dismissed once, gone forever;
the sidebar's "What is Patchwork?" entry remains as the standing path to
the About page. Signed-in people never see it. It had a fuller form, with
a pitch, Join and a worded decline, until the quilt walkthrough took its
place on the quilt
(docs/adr/2026-12-20-the-quilt-gets-a-walkthrough-and-nothing-else-does.md).
_Avoid_: welcome modal, splash screen, announcement banner, popup (as a
UI word)

**Quilt walkthrough**:
Three cards shown over the quilt the first time a browser opens it,
signed in or not, each pointing at what it describes: a patch, two
patches side by side, the switch to the map and the list. It explains the quilt and
nothing else, every card can be skipped, and "How the quilt works" shows
it again. The only walkthrough the app has.
_Avoid_: tour (it visits no pages), onboarding (that is Welcome and the
agreement), tutorial, coach marks, wizard

**Join sheet**:
The statement shown between clicking Join and either standing as a member
or holding an open request: the patch's membership policy, its lining
state (including an amended lining, with the changes one link away), and
its published charters. A lens over the patch's public face, never a
bypass of document visibility — a members-only charter stays unseen.
Informative, not contractual: nothing is ticked to agree; joining informed
is the agreement. It also says where the membership will be listed (the
profile, and the patch's member list if the patch publishes one) and
carries the member's own listing switch, which is a setting and not consent
(docs/adr/2026-12-07-joining-says-where-you-are-listed.md). On
approval-required patches it carries the one optional intro message to the
admins, and may carry a few questions the patch wrote
(docs/adr/2026-12-16-a-patch-may-ask-a-few-questions-at-its-door.md,
designed and not built). Both are a note to the door: read by whoever
answers the request and erased when it is answered. Follows never see it: following
has no ceremony.
_Avoid_: join agreement, application form, consent modal, membership form

**Home patch**:
The one patch a quilt's stewards name for newcomers to start in
(docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md): an
instance setting, empty by default, chosen at Admin → Quilt settings. A
new account follows it from signup, so a person's quilt holds one real
patch from the first minute, and Welcome says so. A follow and never a
membership: becoming a member is the ordinary join on the patch's page.
It is an ordinary patch and the word is an admin's and a developer's: no
page a visitor reads says "home patch", and the patch wears nothing that
marks it. Copy says it is for talking about the quilt and never that it
runs it, and says "become a member", never "join", because the reader
has an account on a quilt the patch is likely named after.
_Avoid_: official patch, main patch, default patch, meta patch, quilt
government, auto-join, auto-member

**Unlock panel**:
The dismissible panel a new member meets on their first workspace visit
after joining or being approved: what membership just made visible —
members-only charters, proposals and their vote, the member list. The
full governance introduction happens here, after acceptance, because
this is when the documents become readable: nobody agrees to documents
they weren't allowed to read. A panel, not a wizard — it never blocks
the workspace.
_Avoid_: welcome wizard, tour, member orientation (as a blocking step)

**Setup checklist**:
The panel a patch's admins see in their workspace until their patch has
its footing: tile designed, tags chosen, whereabouts stated (skippable —
not every patch is a place), first event posted, patch link shared,
governance decided (optional — a band never needs it). Completion is
derived from real state, never stored progress, so it cannot lie or nag
about done work. Per-admin dismissible, collapses when complete, blocks
nothing — the workspace is fully usable from second one. Applies equally
to a claim-completed owner. Deliberately never says "invite members":
account invites are instance-scoped (docs/adr/001); a patch grows by its
link traveling.
_Avoid_: onboarding wizard, getting-started guide (that is prose, this
is state), progress tracker, gamification

## Governance

**Charter**:
A governance document a patch keeps — community standards, bylaws,
whatever the patch writes down about how it runs itself. Versioned and
diffed; the database is canonical and a per-patch git repository mirrors
the history (docs/adr/011). Amended through proposals. Each charter
carries its own visibility — members only (the default for a new one) or
public; a patch **publishes** a charter, it isn't published by default
(docs/adr/036). "Governance doc" remains the backend term in code and
endpoints.
_Avoid_: lining (that is one specific charter, not the type), policy,
rules doc; "private charter" (the pair is members only / public, and
"private" is the patch-level word)

**Lining**:
The shared baseline community-standards charter — the one every active
patch on the quilt agrees to, carrying the anti-discrimination baseline.
Adoption is an act performed by a person, at patch creation or patch
setup; unclaimed patches carry no lining because nobody has performed it.
"The lining" names this document specifically, the layer that sits behind
every patch; it is not the generic word for charters. The lining is
project-owned: its text ships with Patchwork itself, and no instance
admin setting changes it — a quilt that wants a different baseline forks
the open source repo.
_Avoid_: using "lining" for governance documents in general; "default
lining" implying an instance could have a non-default one

**Amended lining**:
The user-facing state of a patch whose lining text no longer matches any
version Patchwork has shipped. Every active patch starts with the lining
and may amend it by proposal — but the lining is always public, the amendment is
public, and the patch wears an "Amended lining" badge. Reverting to a
shipped version clears the state. Viewers and instance admins can filter
amended-lining patches out of discovery. A patch on an older shipped
version is stale, not amended — staleness is resolved by auto-update, not
worn as a badge. "Diverged" is the backend/predicate term.
_Avoid_: diverged (in UI copy), modified/forked lining

**Proposal**:
Something a patch votes on. It opens for voting the moment it is raised
(docs/adr/048) and runs until its window closes: voting, then approved or
rejected, then in effect. Discussion happens alongside the vote in the
proposal's Discussion tab, not in a stage before it — the `draft` and
`discussion` states in the migration-016 column are retired and nothing
writes them. On an admin-decides patch the maintainer decides it instead
(docs/adr/092): born **waiting on the maintainer** when a member raises
it, born applied as a **direct change** when an admin does, and any vote
held on it is an **advisory vote**.
Deliberately the same word in the UI and the backend; the textile coinage
"baste request" is retired. It explained a metaphor before it explained
the feature — every UI surface had already grown Proposals headings and
routes while "baste request" survived mainly in docs and shipped
document templates. A term nobody reaches for when building the thing
isn't the thing's name.
_Avoid_: baste request (retired), motion, petition

**Follower permissions**:
What a patch offers its followers — which workspace tabs they get, whether
they may take part in proposals, and what its non-public events are worth
to them. Three of the four switches are real. Charters carry per-document
visibility and can genuinely be withheld. Proposals gates commenting and
reacting. Events is a ceiling on an **event visibility** tier: switch it
off and a Followers event reads as Members only on every surface, which is
what makes the rules editor honest about it
(docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-the-patch-allows.md).
Members is the roster gate. What none of them do is hide a *public* page:
a patch's public events, proposals and roster stay readable by anyone
signed out, so switching a tab off is a statement about followers rather
than a wall (docs/adr/050). A patch that switches proposals off is saying
followers are not part of its deliberation, and that is honoured where it
can be — commenting — rather than pretended at by hiding public pages.
_Avoid_: permissions (in prose about what followers can *see* of a public
page — the word promises a boundary that isn't there), access level

**Electorate**:
The people who may vote in a patch: active admins and members who have
been there at least as long as the patch's minimum voting tenure. One
set, not two — the gate that admits a vote, the denominator quorum
divides by, the ballots a tally counts, and every surface that asks
someone to vote all name this same group (docs/adr/044). A follower is
never in it. Neither is an instance admin who holds no role in the patch:
they curate the instance, they don't vote in its patches. Distinct from
**member count**, which is the same roles without the tenure condition —
a patch can have twelve members and an electorate of four. The electorate
is who may *decide*, and nothing else gates on it: authoring a proposal
is an admin/member act with no tenure condition, and commenting is open
to followers too. Tenure asks whether someone has been here long enough
to decide, so it applies only where deciding happens.
_Avoid_: eligible members (blurs into member count), voters (that's who
actually voted), the membership (follower-inclusive)

**Voting terms**:
The rules a vote runs under, fixed when voting opens and unchanged for
that vote's life: who may vote, what quorum it needs, what threshold
carries it. A patch can amend its rules at any time; a vote already in
progress keeps the terms it opened with, because rules that move
mid-vote redraw a contest people have already cast ballots in. A rules
amendment therefore resolves under the old terms — you don't get to use
the new rules to pass the change to the new rules. Whether an approved
amendment applies itself is not a term: that switch takes effect the
moment it is flipped, because it is a safety valve, not a rule of the
contest.
_Avoid_: current rules (the point is that they may no longer be
current), snapshot (implementation), frozen rules (says how, not what)

**Direct change**:
A governance change an admin applies immediately on a patch whose
decision method is admin-decides — born applied, never voted. Stored as
an instantly-applied proposal record so it shares the governance
timeline, notifications, and history with voted proposals; the UI never
says "propose", "submit", or "vote" for one. Which framing a patch gets
follows the rules in force, not its size: the words are "change these
rules" / "rule change · applied by …" on admin-decides patches, and
"proposal" everywhere a vote actually happens. An admin who would rather
hear from the members first opens an **advisory vote** instead
(docs/adr/092); the maintainer's decline is worded the same way — "Declined
by …" — never as a vote that failed.
_Avoid_: proposal (nothing is proposed to anyone), fast-track (an
implementation word, not a concept), edit (undersells that it's tracked
and visible)

**Venue**:
Where a patch's decisions actually happen — in Patchwork, or somewhere
Patchwork is not. Declared per patch and asked twice, once of proposals
and once of leadership, because a community can hold its board election
in a room and still decide everything else here. A patch with no votes to
convene for (one that runs on a maintainer) has no leadership venue to
declare.
_Avoid_: external (says where it isn't), offline (an AGM on Zoom is not
offline), integration, source of truth

**Open for discussion**:
What a proposal is on a patch whose proposal **venue** is elsewhere. It
can be raised, argued over, revised and withdrawn; what it does not have
is a tally, because a patch with both a ballot and an **attestation**
would let an admin who disliked where a tally was heading record a
meeting result instead. The decision comes back as an attestation on the
charter. Not a draft and not a discussion stage: nothing promotes out of
it, and no vote is coming (docs/adr/048, docs/adr/053).
_Avoid_: draft, pending, awaiting vote (none is), informal, unofficial

**Advisory vote**:
A vote held on an admin-decides patch (docs/adr/092). It runs on the
ordinary ballot with the ordinary electorate and decides nothing: the
maintainer approves or declines at any moment, mid-vote included, and
when the window closes the proposal goes back to **waiting on the
maintainer** with the tally attached. Said in the first breath wherever
it appears — "Advisory vote. The maintainer decides." — because a bar
filling toward a majority that has no force is the lie the word exists to
end. The members can be asked once per proposal. Opened by an admin, on
their own proposal ("Ask the members first") or on a member's.
_Avoid_: poll (undersells that it is the patch's real ballot), vote
without the adjective, referendum, binding (it never is)

**Sense check**:
A question raised like a **proposal** that decides nothing
(docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md). Members
answer Looks good, Could be better or Needs a rethink; the page shows how
many gave each answer and never who, counting people still in the room. It has no quorum, no threshold and no
result: when its window ends it is closed. It is on every patch whatever its
rules, including one that decides at meetings, and it never becomes a
proposal. One that should go to a vote is **raised as a proposal**, a new one
born voting. Backend: a `proposals` row with `sense_check = 1` in state
`sounding`, then `sounded`; answers in `sense_answers`, never in `votes`.
Not an **advisory vote**, which is a real ballot the maintainer may overrule.
_Avoid_: poll, straw poll, temperature check, vote, ballot (it has none),
approve and reject (its answers are not a yes and a no), passed, failed

**Waiting on the maintainer**:
The state a proposal is in on an admin-decides patch while nobody has
decided it (`state = 'awaiting_admin'`, docs/adr/092): a member's
proposal from the moment it is raised, and an admin's or a member's after
an **advisory vote** closes. Open, discussable, withdrawable, and carrying
no ballot and no clock — the only things that end it are the maintainer's
approve or decline, or the author taking it back. Shaped like
**elsewhere** (an open proposal the tally does not decide) rather than the
retired `discussion` stage, which sat ahead of a vote that would come.
_Avoid_: pending (which review queues already use), awaiting approval (an
admin may also decline), draft

**Lapsed**:
A proposal whose voting window closed under quorum (`state = 'lapsed'`,
docs/adr/097). Nobody decided it either way, so every surface says "not
decided": the banner, the list row, the notice. It carries `status =
'rejected'` because that is the schema's only terminal "no" (the CHECK
constraint predates the word), which is exactly why the UI reads `state`
first and never shows a lapsed vote as one the community turned down. The
clock closes it — the hourly proposal sweep, or a read after the deadline —
and votes are refused after the window as before. An election that settles
nothing is not lapsed but **unsettled** (holdover, docs/adr/051).
_Avoid_: rejected, failed (both say the members said no), expired (says
the proposal went stale rather than that the vote did), abandoned

**Unsettled**:
An election that decided nothing (`state = 'unsettled'`, docs/adr/051's
holdover): nobody stood, or quorum went unmet, or no candidate was
approved. The sitting council keeps serving — "directors serve until
their successors are elected and qualified" — so the record says the
contest settled nothing, never that a council was turned down. The
election-shaped sibling of **lapsed**, and it carries `status =
'rejected'` for the same reason and with the same rule: read `state`
first. A contest that settles nothing seats nobody, so nobody in it is
**seated**, however the approvals fell.
On a chip or a row, where there is no room for the sentence, it reads
**nobody elected** rather than "unsettled": the state name is ours, and
on its own it is as easily read as *still running* as *ended having
settled nothing*, which is the reading a founder took. The sentence
forms stay — the banner's "This election settled nothing; nobody was
seated", the Record's "Nobody was elected."
_Avoid_: failed, rejected, void, cancelled (nothing was called off — the
contest ran and ended), unsettled as a label a reader sees on its own

**Attestation**:
A record of a decision the community made at a venue that isn't
Patchwork — an election held at the annual meeting, an amendment carried
on a show of hands. Its claim is "the membership decided this,
elsewhere", which is a far larger claim than a **direct change**'s "an
admin decided this, under rules that allow it", so the two are never
worded alike. Only offered where the patch has declared that venue:
somewhere that decides here, attesting would be a way around the vote.
Corrected only by a later attestation naming the one it corrects, never
by editing — a record that can be rewritten unseen is worth nothing.
Patchwork cannot check one, and does not pretend to: it records who
asserted what, and when, in public.

What can be attested is a **text a meeting adopted** — a charter, bylaws,
an operating agreement — and who a meeting seated. Never the **lining**,
whose body only a passed amendment proposal changes (docs/adr/037), and
never the governance rules: those are configuration rather than a text
anyone adopts, so on a patch that decides elsewhere they move by **direct
change** instead. That line also closes a hole, since a rules attestation
could have flipped the very venue that permits attesting.

What reaches another quilt is the **text**, not the account of how it was
adopted: an attested charter and a voted one arrive alike, and the record
of the meeting stays on the patch's own page. Who a meeting seated reaches
nobody — holding admin is a relationship inside one quilt, and it does not
travel however it was decided (docs/adr/054).
_Avoid_: import, sync, manual override, verified (nothing was verified),
minutes (those are the community's own document)

**Record**:
What a patch has settled, in order — every **proposal** that closed, every
**direct change**, every election, and every **attestation** of something a
meeting decided. Assembled from those rather than kept as its own thing, so
it can never disagree with the pages it links to (docs/adr/055). Only
settled things: an open proposal is an argument in progress, and the
proposals list is already where those live. Public to read, like the
proposals it draws from.
_Avoid_: minutes (those are the community's own document), log, audit trail
(that is the instance's, not the patch's), history (too close to a
document's version history), timeline

**Unrealized name**:
Someone an attestation names who has not joined the patch. The record is
the community's own statement about itself, so it may name anyone; what
requires the person to have arrived is the **effect** — holding admin,
counting toward member count, feeding the quilt's affinity, receiving
anything. An unrealized name holds none of it and is never quietly
upgraded: joining is what turns it into the role the record already said
they held.
_Avoid_: pending member, ghost admin, placeholder, invited (they may
never have been)

**Council**:
The admin set of a patch that elects its leadership — not a separate body
and not a fourth role. "An elected council of up to 7 admins" is the
Formal charter's own phrasing: the council is simply who holds admin,
chosen by election rather than by appointment. A patch that appoints its
admins has no council and never sees the word.
_Avoid_: board, committee, leadership team, steward (that is quilt-level,
publicly accountable, and not a permission)

**Seat**:
A governed admin position that outlives whoever fills it, holding a term
end whether occupied or vacant. Seats exist only where leadership is
elected — they are what a term attaches to, so a patch with no terms has
admins rather than seats. A seat's holder holds the ordinary admin role;
there is no permission a seated admin has that an appointed one lacks.
The Formal charter's "when a seat opens" on a meritocratic patch is a
figure of speech for "we could use another admin", not this.
_Avoid_: chair, post, slot, council seat (redundant), position

**Term**:
The clock on a seat — the period its holder serves before that seat
stands again. The clock belongs to the seat, not the person: someone
appointed to a vacancy serves out what remains, so filling a gap can
never manufacture a fresh mandate. Terms and seats arrive together, and
only under elected leadership; the other two models rotate their admins
without either. Distinct from **tenure**, which is how long someone has
been a member and is what gates voting: a term is about holding power,
tenure is about having standing to decide.
_Avoid_: tenure (that is membership length), mandate, session

**Election cycle**:
The run of an election from nominations opening to the council being
seated. A patch's cycles are anchored by nothing configured — adopting
elected leadership starts the first one, and each cycle after is
scheduled from when the last seated its council. Distinct from a
**term**, which is what the seating starts.
_Avoid_: election season, campaign, the election (when the period rather
than the contest is meant), annual meeting (there is no meeting)

**Lapsed term**:
A seat whose term has ended while its holder is still serving — because
the election cycle has not come round, or because it ran and settled
nothing. The holder loses nothing and keeps serving until a successor is
elected. Deliberately not a removal: a clock must never be able to leave
a patch leaderless, and a community content with its leadership is not
overruled for failing to hold a vote. Publicly visible, because a council
that has not faced election in years should show it.
_Avoid_: expired (says the person is invalid), overdue, vacant (it is
filled), holdover (the mechanism's name, not a word for members)

**Election**:
A proposal that fills one or more seats. It is a proposal like any other
— same electorate, same quorum, same terms fixed when voting opens —
differing only in what a ballot says and how the result is read: the
electorate approves as many candidates as it likes, and the most-approved
take the open seats.
The UI word is **election**, everywhere and only. Four words for it
reached one reader in one sitting — the hub said *contest*, the proposal
said *Council election*, the panel headed itself *The ballot*, the bell
said *nominations* then *voting* — and he could not tell whether they
were one event or four he was behind on. *Contest* is fine in this
glossary and in code comments, where the reader is us; it is not a word
the product says. *Nominations*, *voting* and *result* are the phases,
and the panel and the bell use exactly those three. A **ballot** is the
thing a voter casts, never the event they cast it in.
_Avoid_: race, poll, vote (that is the act of casting), ranked-choice
(elections approve, they do not rank), contest (ours, not theirs), the
ballot (as a name for the election)

**Candidate**:
A person named on an election's ballot for a seat. Note the collision:
**standing** in this glossary is a person's relationship to a patch (see
standing control), so a candidate *runs* for a seat and is never said to
"stand" for one.
_Avoid_: nominee (there is no separate nomination step), runner, standing
for a seat

**Recusal**:
A patch rule that keeps the person a proposal is *about* from voting on
it — a nominee sits out their own nomination. Off by default and chosen
per patch. Recusal is about one proposal, never about the person: they
remain in the electorate for everything else, and it stands down entirely
rather than leave a vote with nobody eligible to decide it. Being a term
of the contest, it freezes when voting opens like every other rule that
decides an outcome.
_Avoid_: conflict of interest (names the reason, not the rule),
abstention (that is a ballot someone chose to cast), self-vote ban

**Ballot**:
What one person casts in one contest — approve, reject, or abstain on an
ordinary proposal; the set of candidates they approve in an election. One
ballot per person per contest, always. Distinct from the **tally**, which
is what the ballots add up to, and from the **electorate**, which is who
was entitled to cast one.
_Avoid_: vote (the act of casting), ranking, preference

## Noticeboard

**Noticeboard**:
A patch's members-only room for notices: the fourth workspace tab beside
Governance, Members, and Events. Read by the patch's active admins and
members and by nobody else — never followers, never the public, never
another quilt — and so the second genuinely withheld thing in a workspace
after members-only charters (docs/adr/050 names the first). A patch
setting says who may put up a notice: its admins, or its members too. It
is a place a member walks into, not a stream that arrives: no unread
count, no badge. One word, because *board* alone is a governing body
(see **Council**) and *bulletin* is the quilt's monthly note (docs/adr/081).
_Avoid_: board (a governing body), bulletin (the monthly broadcast),
feed (the calendar feeds, and the thing the front door promises not to
be), forum, wall, timeline, channel

**Pinned notice**:
A notice a patch admin keeps at the top of the noticeboard, at most three to a
patch. Pinning tells nobody. Not a map pin, and never a word for an event.

**Notice**:
Something put up on the noticeboard by an admin or member — a title and a
markdown body with, at most, one image reference (docs/adr/007), read by
the room. Travels with the patch in a seamrip, as proposal comments do;
reports about it do not. Born quiet: it reaches the bell only when its
author checks **Tell members**, off by default, and a notice that did
wears a *members told* mark afterwards so the room can see who pages
everyone and how often. Whether a notice takes replies is the author's
choice per notice, changeable at any time by the author or a patch admin;
switching replies off keeps the replies already made and removes the box.
A notice can be taken down by its author or a patch admin, and reported
to the patch's admins — not the instance's, who cannot read the room.
_Avoid_: post (the event verb — members *post* events), announcement (a
notice that told members is still a notice, not a second kind), pin
(retired, docs/adr/027), message, update, status

**Reply**:
A member's response under a notice, in a flat list — no reply to a reply.
A notice and a reply both take reactions, which tell nobody. Made by anyone who can read the room. Reaches the bell only
for the notice's participants: its author and the people who already
replied; nobody is told about a conversation they have not joined, and
there is no way to summon someone into one (no @mentions, no @patch —
docs/adr/081 parks the first and refuses the second). Removed by its
author or a patch admin, and reportable to them. Deliberately not
*comment*, which stays the proposal's word, so "replies are off" never
reads as a closed deliberation.
_Avoid_: comment (proposals), thread (the inferred connection between
patches), discussion (the proposal's tab), conversation (as a UI noun)

## Help requests

Designed, and built as far as a patch's own setup (its areas, its kinds of
help with their guidelines and questions, and its coordinators) and people
asking to volunteer, and single help requests from members or taken down by a
coordinator
(docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md). Matches
and the public help page are not built. The words are
fixed here first so the code is written in them.

**Ask for a hand**, **Lend a hand**:
The two doors, and the only brand the feature has. "Ask for a hand" is what
a recipient does, on a patch's public help page, headed "Ask {patch} for a
hand". "Lend a hand" is what a volunteer does, and is the label of the
workspace tab, where coordinators work too. Where a kind of help takes its
volunteers by asking, "Lend a hand" is also a door on the patch's page beside
Join, for a person who is not a member yet: two doors, because a coordinator
answers one and the patch's admins the other. The room itself has no name:
the patch is who a person is asking. Plain speech and not coinages, so
nobody learns a metaphor first; an idiom, so a translation re-says them.
_Avoid_: request help, get help, volunteer (as the button), Requests (as
the tab: membership requests are one tab over), Handwork (on
record as the name only if this becomes a product of its own), Many Hands,
bee (an event, docs/adr/081)

**Help request**:
Something a person asks a patch to do for them: a ride, yard work, a meal.
Two words in code and in prose; the UI says "request" where the surface
already says which kind. Read by the coordinators of its kind, the patch's admins
and the volunteer who accepted it, and by nobody else; it never federates
and never appears on a public surface. It moves from received to open to
given to confirmed, or ends declined or withdrawn; a given request the person
says was not done is open again, one nobody answers for fourteen days is
confirmed, and one the patch can no longer serve is withdrawn. So it always
ends, is never left with nobody responsible for it, and its personal details
are erased thirty days after it does. Whether a volunteer has accepted is a
fact about the volunteer, never a state of the request.
_Avoid_: request (alone: there are trust requests and membership requests),
ticket, task, job, order, errand, case

**Kind of help**:
A named thing a patch offers, defined by that patch: Rides, Yard work,
Meals. On a screen it is a "help type", said once in the heading "Help
types" and left out of the controls under it ("Add", "None yet", "Delete");
code and docs keep "kind", since "type" is a reserved and overloaded word
there. Each kind carries three settings its patch chooses: the clearances a
volunteer must hold, whether a coordinator reviews a request before
volunteers see it, and how a request reaches a volunteer. A kind also names
its coordinators, which is how a help request reaches the right people
inside one patch without patches inside patches.
_Avoid_: request type, category (that is a tag), service, program (that is
an event source's), committee (a kind may be handled by one; it is not one)

**Recipient**:
The person a help request is for. May have no account: the patch then holds
a record of their name and one way to reach them, entered by themselves on
the patch's help page or by a coordinator for somebody who phoned; a member
may give a way to reach them too. Follows their request on a private link.
Their name, contact and address are shown only to coordinators and to the
volunteer who accepted, only until that volunteer has given the help, and are
erased after the request closes.
_Avoid_: requester (a person who asked to join a patch), client, customer,
user, beneficiary, neighbor (as a term; fine in prose)

**Coordinator**:
A member or admin of a patch who handles the help requests of one kind of
help: reads them, assigns or sends them, declines them, and reads the notes
left on them. A grant on a kind, given by the patch's admins, and not a
role: it is not a rung between member and admin, carries no power over the
patch's settings, and is held kind by kind. Where the patch keeps areas, the
grant may name the areas it covers, and a coordinator then handles the
requests of those areas only.
_Avoid_: dispatcher, moderator, manager, admin, organizer, lead, block
captain or block ambassador (a block is a quilt block), steward (the
quilt's)

**Area**:
A named part of the ground a patch serves: Southeast, Cabbage Hill, West
End. A name on a list the patch's admins write, and never a shape on a map:
nothing works out an area from an address. A help request carries one, taken
from the sign it was scanned from or chosen by the recipient, and a
coordinator may move a request that landed in the wrong one. A coordinator
and a volunteer each say which areas they cover. The list always ends with
"Not sure", for a recipient who cannot name theirs, and such a request goes
to the coordinators who cover every area. The area's name is all a volunteer
is told of where a request is before accepting it. A patch that keeps no
list has no areas and nothing here applies to it.
_Avoid_: zone, district, ward or precinct (a city's own lines, which an
area need not follow), region (a My Quilt region is another quilt's
patches), neighborhood (as the term; an area may be one), block, location
(a patch's own address and marker)

**Volunteer**:
A member or admin of a patch who signed up for a kind of help. Signing up is
what makes an alert something they asked for; nobody is alerted about a kind
they did not put their name to. Not a role and not a rung. A follower who
wants to help becomes a member. A kind of help may take its volunteers by
asking: a person asks to volunteer, naming their areas, and a coordinator of
each area answers for it. That yes is to volunteering, never to joining, and
it carries membership with it: a person who was not a member becomes one by
the same answer, and the patch's admins are not asked again.
_Avoid_: helper, driver (one kind's volunteer), responder, provider, worker

**Match**:
A standing arrangement between one recipient and one volunteer for one kind
of help: this volunteer clears this walk whenever it snows. Made by a
coordinator of the recipient's area, by hand, and never worked out by the
software. It stands until the season ends, either of the two steps back, or
the coordinator makes another. It is the main way a kind of help that comes
round again is answered, and a single help request is the fallback for a
person who was never matched and for the time a matched volunteer cannot
come. The word city snow programs already use. On a screen it is mostly a
sentence and not a noun: "Maria will clear your walk when it snows".
_Avoid_: pairing, standing request (standing is a person's relationship to a
patch), adoption, buddy, assignment (that is how one request is dispatched)

**Occasion**:
One time a kind of help with matches is needed: a snowfall. Declared by a
person, any coordinator for the areas their grant names, who may give a
time to be done by. Each match in those areas is then waiting, done, handed
back by a volunteer who cannot come, or missed (the recipient says nobody
came), and whatever is not done by the time is with the coordinator.
Nothing but a person declares one. A working word for code and docs that
never has to appear on a screen, which says "It snowed" and "Tuesday's
snow".
_Avoid_: event or snow event (an event is on the calendar), turnout, call
(on call is a volunteer's window), round, alert (sent for a single request)

**Arrangement**:
A standing agreement between two patches that they may pass help requests
to each other. One between any two patches, made by the admins of both,
working both ways, and ended by either. Each side says what its own patch
will take under it: any help, or the kinds of its own it names. The two
patches' kinds are never mapped to each other; the coordinator who takes a
request files it under one of their own. A coordinator starts an
arrangement by picking a patch from the list of those a request could go
to, and that pick asks both sets of admins at once.
_Avoid_: partnership, federation (that is between quilts), link (an event
link is a co-host), alliance, agreement (alone)

**Pass**:
To move a help request from one patch to another under an arrangement. It
takes three yeses: the arrangement, a coordinator of the second patch saying
they can take it, and the recipient agreeing to their details moving. The
recipient may give theirs on the form when they ask, for that request and
the patches the form names, or is asked once the second patch has said yes;
either way nothing moves before the second patch's yes. The first patch then keeps one line saying where it went. A referral
is the other thing: the written pointer on a declined request, which names
another patch and moves nothing.
_Avoid_: handoff, transfer, escalate (no patch stands above another),
forward, share (a request is never in two patches at once)

**Guidelines**:
The two texts a kind of help carries, written by its patch: one for a person
asking and one for a person volunteering. Each says who the help is for,
what will and will not be done, and what is not promised. Shown before a
person goes on, under "Before you ask" and "Before you lend a hand", so the
word itself is for settings, code and docs. A statement and nothing more,
unless the patch turns on a recorded agreement for that kind
(docs/adr/2026-12-16-a-signature-is-for-something-a-person-takes-on.md).
_Avoid_: expectations, terms (a vote's frozen terms, and the legal page),
rules (governance's), policy (the membership policy), waiver or release (a
patch may put one in its guidelines; the guidelines are not one), agreement

**Hours**:
How long help took, kept for a kind of help whose patch has turned it on:
said by the
volunteer when they mark help given, or entered by a coordinator for a group
or for somebody who phoned. Designed and not built
(docs/adr/2026-12-22-a-patch-may-keep-hours-and-the-hours-decide-nothing.md).
A kind keeps no hours (help freely given, the default), hours given only,
or hours given and received, which is how a time bank works. It is a
setting on "Lend a hand" and not a feature beside it. They are added up when read and decide nothing: no request
is refused or reordered by them, and an hour is an hour whatever the help. A
person reads their own and the patch's coordinators read each person's;
nothing ranks anybody. Hours are counted in the patch where the help was
given, and a person's own figures add up every patch on the quilt. On a
screen it is two figures, "given" and
"received", and never one subtracted from the other.
_Avoid_: balance, credit or time credit, debt, earn, spend, bank (a patch
may call itself a time bank; the feature is not called one), points, score
(the first help record refuses scores), time dollars

**Clearance**:
A statement a patch stands behind about one of its members: that it verified
something, and until when. A patch defines its own (a background check, a
license and insurance check, an orientation) and an admin records who holds
which, with an expiry. Patchwork runs no check and stores no document. A
clearance always carries its patch's name, and where a volunteer holds none
the recipient is told so in the same place.
_Avoid_: vetted or verified (bare, with no patch named), background check
(one kind of clearance), certification, badge, attestation (governance's
word, docs/adr/052), trusted (that is the trusted contributor grant)

**On call**:
A window of time a volunteer has said they are free to answer help requests
at once. A kind of help may send its requests only to volunteers on call.
The public help page says whether anybody is on call now, and never how
many when the number is small.
_Avoid_: available (too loose), online, active, shift (the stored row; the
UI says on call)

**Alert**:
What a volunteer receives when a help request is sent to them rather than
assigned by a coordinator. Goes to every eligible volunteer, or only to
those on call, and the first to accept takes it.
_Avoid_: broadcast (Patchwork does not broadcast, docs/adr/093), offer (an
event source's word), ping, page, blast

## Event sources

**Event source**:
A standing feed a patch pulls events from — an ICS calendar URL (a Google
Calendar's secret address, a venue tool's calendar export), a Squarespace
events page, or any page carrying schema.org Event markup (Humanitix host
pages among them) — the kind is auto-detected from a pasted address.
Attached by a
patch admin to their own patch, or to an unclaimed patch by an instance
admin or a trusted contributor whose grant reaches it, never by anyone
else: attaching is vouching for the feed once, so imported events publish
without per-event review (docs/adr/031). A patch suggestion may carry a
feed, checked when it is offered and attached when the listing publishes,
vouched for by whoever held standing at that moment. The
source stays authoritative — its events are read-only and follow the feed
until detached. An unreachable feed never removes anything; only a
successful fetch that no longer carries an event cancels it. The UI may
say "feed" informally.
_Avoid_: calendar sync (implies two-way), import (a one-time act; a
source is standing), integration (vague), crawler, aggregator (that is
the instance-level thing that owns nothing)

**Detach**:
The explicit act of cutting one imported event loose from its event
source: it becomes an ordinary local event — editable, deletable, no
longer synced — and the source ignores it from then on. The escape hatch
that lets imported events stay read-only without trapping admins.
_Avoid_: unlink, unsync, override

**Repeating event**:
An event a patch's own members or admins said repeats: weekly on chosen
days, or monthly by date or by nth weekday. Behind it is a rule (backend:
an `event_series` row), and in front of it are ordinary events, one per
date, added to the calendar about three months ahead and topped up
hourly. Nothing in the product treats a date of one differently from any
other event, which is the point. Editing or deleting **one date** takes it
out of the series; **Edit every date** changes the rule and every upcoming
date still following it; **this date and later ones** changes the rule
from one date on and leaves the earlier dates as they were; **Stop
repeating** ends it and keeps what already
happened (docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md).
An imported calendar's repeating entries are not this: they follow their
event source.
_Avoid_: recurring event and recurrence (the retired label that never put
more than one date on the calendar, docs/adr/101), series in the UI (it is
the backend's word, and a **program** already warns against it), instance
or occurrence in the UI (say "date")

**Aggregator**:
An instance-level feed that lists events it does not own — a city tourism
calendar, a chamber of commerce, an alt-weekly, a county parks
department. One feed, many patches: that fan-out is the whole difference
from an event source, which is one feed a patch's own admins attached to
themselves. An aggregator owns nothing, has no tile on the quilt, and
creates no event until a crosswalk entry addresses one. Attached by the
instance admin, and its standing is ADR 026's trusted-contributor grant
made non-human: it may place events on unclaimed patches, and reaches an
active patch only where that patch's own admins have mapped it
(docs/adr/056).
_Avoid_: aggregator patch (it is not a patch and has no tile), city
calendar (one instance's example, not the concept), scraper, directory

**Crosswalk**:
The table mapping a name in an aggregator's listings to a patch — events
that say Binns Park belong to Binns Park. Several names may point at one
patch (a venue is misspelled and re-addressed constantly), matching is
exact on the normalized first field of the location (docs/adr/046), and
it is never fuzzy: a wrong match puts a stranger's event on your
calendar. An entry is a standing consent rather than an approval — made
once, it addresses every listing that name will ever carry. The instance
admin maps unclaimed patches, and may point a name at a claimed patch
only where it accepts event suggestions — that entry **suggests**: what
it brings waits in the patch's review queue and publishes nothing until
its own admins approve. A patch mapping itself publishes directly, which
is the only standing consent. Every entry pointing at a patch is visible
in its settings, names whoever set it up, and can be stopped there. A
name is the only key that routes: every listing carries both a place and
a title, so if both decided ownership one listing would answer to two
sources. What a title can do instead is a **program** (docs/adr/063).
_Avoid_: routing rule (reads as plumbing; a crosswalk is curated),
mapping table (backend flavour), alias, matcher

**Program**:
A recurring title in an aggregator's feed that a human has recognized and
**credited** to a patch — the seven listings titled African American
Heritage Walking Tour are the historical society's, though the feed names
it nowhere. A program never routes; it decides nothing about who owns an
event, only who else belongs on one. What it produces is an offer to the
credited patch, whose admins propose an ordinary event link (docs/adr/032)
that the owning patch confirms — so nothing lands without that hand, and a
wrong program is declined rather than suffered. Promoted from inside a
name's listings, where the evidence is: a title does not say who runs it
and the feed usually does not say at all, which is why a program is
recognized and never inferred. Several programs may be credited to one
patch, the way several names may point at one. Inert until its name is
routed — with no events there is nothing to offer. Credited by whoever
speaks for the patch being credited and by nobody else: the venue whose
event it is may tag a patch one event at a time, but never point standing
machinery at a stranger who would then owe a refusal every month
(docs/adr/063).
_Avoid_: series (Tockify gave one tour seven series ids; the word
misleads), candidate (that is a person on a ballot), suggestion (that is
what a crosswalk entry does to a review queue), rule, alias, credit as a
noun (crediting is the act; the thing is a program)

**Offer**:
What a credited program presents to its patch — an event routed from a
listing whose title that program names, waiting for a person to propose an
ordinary event link (docs/adr/032) that the owning patch confirms. Never
stored: an offer is what remains after subtracting the links already made
and the offers already declined, so there is nothing for the reconciler to
write and a program cannot quietly become a route. Shown at Patch Settings
→ Sources beside the crosswalk entries and held duplicates. Crediting
back-fills its offers silently — nobody wants six notifications for a
decision they just made — and every offer after that announces
(docs/adr/063).
_Avoid_: candidate (that is a person on a ballot), suggestion (a crosswalk
entry does that to a review queue), match, proposal (that is the link, and
a person makes it)

**Listing**:
One item in an aggregator's feed — deliberately not an event, because it
may never become one. A listing whose name carries no crosswalk entry is
**unrouted**. Opening a name shows its listings as the feed published
them, including a link out to the publisher's own page: whether a name
means an organization is not answerable from the name alone, and neither
is who runs what it hosts.
_Avoid_: submission (a person makes those, docs/adr/026), pending event
(it is not an event yet), unmatched (names what failed, not what it is)

**Ignore**:
Setting a name aside as meaning no organization — "PA", "Downtown", a
room number. It hides the name from the instance admin's own list and
nowhere else: a patch's picker still offers every unmapped name, because
whether a patch answers to one is that patch's judgement (docs/adr/056).
Reversible, and it touches no listings — the name is set aside, not
deleted. Any programs under that name go with it, which costs nothing: an
ignored name never routes, so they could never have offered anything.
_Avoid_: reject, dismiss, hide (each implies the name is gone rather
than set aside), blocklist

**Event upload**:
A one-time batch of events from a spreadsheet (CSV), previewed row by
row before anything is created. An admin act, deliberately narrower than
single-event posting: patch admins upload to their own patch; on
unclaimed patches the instance admin and trusted contributors do,
members and suggesters never. Not an event source — nothing syncs and
nothing stays authoritative; the rows become ordinary events the moment
they land. Re-uploading skips rows already on the calendar, and uploads
are quiet: a season arriving is not forty notifications.
_Avoid_: import (that is the sources' word for synced events), bulk
create (backend term), CSV sync (nothing syncs)

**Personal feed**:
A person's private calendar feed of every event on their My Quilt,
subscribed from their own calendar app via a secret URL they can
regenerate at any time — read-only, and never shown to anyone else.
Distinct from a patch's public calendar feed, which is anonymous and
carries only public events.
_Avoid_: my calendar (that is the person's own app), export (a download,
not a subscription), feed token (the secret is part of the URL, not a
credential the person handles)

## Quilt identity

**Quilt settings**:
The admin panel's Settings → Quilt section (/admin/settings/quilt) where the
instance's community identity lives: rename, description, quilt icon, data
export, and the danger zone.
Community identity is editable by the instance admin in the UI; deployment
concerns (domain, ports, SMTP, federation) stay in patchwork.yaml and
belong to whoever operates the machine.
_Avoid_: instance settings (UI label), site settings, general settings

**Quilt icon**:
The block that represents a whole quilt wherever quilts are listed or
switched between — the scope switcher, Connected Quilts. Drafted in the
block drafter, the same one patches use for their tiles, and stored as a
design (block plus bundle) that the server renders to SVG; there is no
image upload (docs/adr/043). Unset means hash-assigned from the quilt's
name, stable but not chosen (same rule as tile appearance). Instance
identity: it never travels in a seamrip — a fork re-brands.
_Avoid_: logo (that is branding.logo_url, a different slot), avatar (people
have those), favicon

**About page**:
The public orientation page at /about: what this quilt is and how a
Patchwork works, in the product's voice — patches, following and joining,
the quilt view, no algorithm, community-run. Orientation, not disclosure:
it exposes the Label's gist inline and hands off to /label for the full
statement of who runs the quilt and what it costs; the two pages never
trade jobs. The community's own voice here is the instance description
and the exposed Label, never a separate editable document. Reached from
the sidebar's "What is Patchwork?" entry (anonymous visitors only), the
intro card, the footer's "About Patchwork" link, and, signed in, the
user menu's "About" row, which sits above the Label.
_Avoid_: help page, FAQ, marketing page, landing page (discovery is the
landing), about (as a name for the Label)

**Governance page**:
The public explanation of how a patch decides things, at /governance,
reached from the About page. The second and last explaining surface the
app carries (docs/adr/068) — every other public prose route shows an
artifact that exists without it, and this one explains something a reader
cannot go and look at, because governance is hidden from non-members. Its
subject is patch governance only; who runs the quilt belongs to the
Label. Project-owned and fixed like the lining's text, never an instance
override: a description of what the software does is the project's claim
to make, and an instance that could edit it could narrate behavior it
does not control.
_Avoid_: docs, help, guide, manual, governance hub (that is the patch
workspace surface at /patches/{slug}/governance)

**Label**:
The quilt's public statement of how it is run and paid for — who stewards
it, what outside services it depends on and why, what those cost, and how
to support or challenge the people running it. Named for the label sewn
to the back of a real quilt: maker, date, materials. A disclosure about
the deployment, not a biography of its admin — stewards are named inside
it and link to their own profiles, so the page survives a handoff
unchanged. Knowing what a quilt is made of is what makes a seamrip
actionable, so the Label always says where the door is (docs/adr/023).
Costs on it are stated by the stewards, not audited, and it says so —
each figure carries the date it was stated and the page admits when those
have gone stale.
_Avoid_: about page (boilerplate register, and it hides that the subject
is the deployment), colophon (right idea, wrong audience), credits,
imprint, quilt label (that is the name badge on a tile)

**Wipe**:
The danger-zone action that erases a quilt's community data — every patch,
person, event, proposal, and governance record — returning the deployment
to first-run. The deployment itself (domain, config, container) survives;
wiping data is not tearing down the machine.
_Avoid_: delete quilt (ambiguous about the deployment), reset (too soft),
uninstall

**Bootstrap token**:
The single secret that claims a fresh instance: while no accounts exist,
creating the first account — the one that becomes instance admin —
requires presenting it (docs/adr/070). Supplied via config or
environment, or generated into the first-run log notice; dead the moment
the first account exists — it gates bootstrap, never registration.
_Avoid_: setup code, admin password (nothing about it is a password),
invite (invites are minted by an admin, who doesn't exist yet)

## Multi-quilt

**Quilt switcher**:
The global-bar dropdown holding two clearly different kinds of rows:
scope (this quilt / My Quilt), which changes the view in place, and
connected quilts, every one a doorway that opens that quilt's own site.
Objects blend, places don't: no surface ever renders another quilt's
whole view inside this one — a place is visited at its own address.
Only My Quilt blends, and only follows.
_Avoid_: instance switcher, scope switcher (scope is one kind of row
here, not the whole control)

**Neighbor quilt**:
A quilt this instance has publicly connected to, curated by the instance
admin in Quilt settings. A statement the community makes about its own
adjacency — every visitor, anonymous included, sees neighbor quilts in the
quilt switcher.
_Avoid_: partner instance, linked instance, sister quilt

**Connected quilt**:
A quilt a signed-in person has personally added for themselves, on top of
the instance's neighbor quilts. Personal, account-backed, and invisible to
everyone else. The switcher shows neighbors and connected quilts together.
_Avoid_: my quilts (collides with My Quilt, the scope), followed quilt
(quilts are connected; patches are followed)

**Remote follow**:
A follow of a patch that lives on another quilt. The UI word is simply
"follow" — same heart, same promise — because the relationship is the
same; "remote follow" exists only to talk about the mechanics. Recorded by
the follower's home instance; where both quilts federate, the person's
quilt follows the patch on their behalf — one relayed follow no matter
how many of its people follow — so events come back as notifications while
no person is ever listed on the remote quilt. A follow is as private
across quilts as it is at home. Remote follows are what My Quilt draws in a
source quilt's region — with or without that quilt staying connected, and
even while its instance is unreachable (a stored snapshot keeps the tile).
Only the person ends a follow: a patch gone from public view is marked,
never auto-unfollowed, because deletion and going-private are
indistinguishable from outside.
_Avoid_: bookmark, watch, subscription

**Doorway**:
The labeled link that hands you to another quilt's own site: every
switcher entry for another quilt, and the deeper-than-looking actions on
a remote patch card (join, propose, workspace). Whole quilts are always
entered through doorways — places are visited at their own address,
never rendered inside this one. A doorway is always marked as leaving.
Declining cross-quilt reads (the multi-quilt flag off) is respected,
never proxied around: such a quilt's My Quilt region draws from
snapshots, and its patches' cards fall back to pure doorways.
_Avoid_: external link (undersells the concept), redirect, mirror

**Remote patch card**:
The one in-app surface for another quilt's content: a read-only card
about a single patch from another quilt, framed in its source quilt's
sashing color, always naming where it lives. A card about the patch,
never that quilt's site embedded. Follow lives here (and posts home);
everything deeper is a doorway. Reached from My Quilt tiles,
notifications, and pasted patch links — pasting a patch's URL into the
search opens its card. Has the two homes a patch profile has: a page, and
docked over a discovery surface, where a remote patch's tap lands it. Its head draws
from the follow's display snapshot, so it appears whether or not the other
quilt is reachable.
_Avoid_: remote profile, embedded view, preview (it is the full public
face)

**Sashing**:
The strip that frames each source quilt's region when My Quilt draws more
than one quilt — colored by that quilt's own branding color and carrying
its icon and name. Tiles inside keep their chosen appearance; difference
lives between tiles, never on them. Quilts are peers: once sashing
appears, every region gets it, the home quilt included. A single-region
My Quilt has no sashing at all.
_Avoid_: border (vague), frame, group outline

**Registry**:
A shareable published list of quilts that seeds the switcher for whoever
opens it — a discovery flyer, not a data source. Opening a registry link
overlays its quilts for that visit only; nothing is saved unless a person
connects a quilt themselves.
_Avoid_: directory, index, federation list

## Seed data

**Seed**:
The single fictional dataset loaded by the seeder for local development,
E2E tests, and evaluation demos. A fixture, never production content: it
must never become the starting content of a real community, and the seeder
refuses databases that hold real users. Serving the seed and nothing else
is allowed (that is an **example quilt**), because nobody's community is
being started on it.
_Avoid_: seed profile (the multi-profile mechanism is gone, docs/adr/010),
sample deployment, demo instance (both name the dataset as if it were a
deployment; the hosted thing is an example quilt)

**Example quilt**:
A hosted instance holding only the seed, which docs/adr/009 calls a
hosted showcase. Two things make it one rather than a real instance
bootstrapped from fiction: it has no real users, and it says it is
fiction. The seed's own Label says so, and the seeder writes the
dev sessions, whose tokens are public, only when asked (`-dev-sessions`),
so a plain seed leaves no published way in.
_Avoid_: demo, sandbox (both promise something a visitor can try)

**Real places, fictional actors**:
The rule for real-world references in seed profiles. Real geography —
streets, parks, neighborhoods, the city — may appear as setting. Any actor
in the fiction (a patch, a venue hosting a seeded event, an employer or
partner in a bio) must be invented. The test: if the reference puts a real
organization into a fabricated relationship, it's out.
_Avoid_: "based on real venues", "real Lancaster orgs"

## Leaving

**Seamrip**:
The full export of an instance's data — including member emails — that
lets a community stand up again elsewhere. A custody transfer: it moves
other people's secrets, so it is admin-gated by design (docs/adr/012).
_Avoid_: fork (the git operation), backup (that is an ops practice, not
an egress right)

**Member seamrip**:
An export any member can take of what they can already see — enough to
seed a fork, never containing other people's secrets (emails, hidden
memberships). Other people travel as a **stub**: id, username, display
name, avatar, and nothing else, which is enough for the memberships to
keep their shape so the threads survive the move. People join the fork by
choice and re-set their own visibility there. Offered at Account settings
beside the personal export; a zip, in the same format the full seamrip
writes, with a manifest naming who took it (docs/adr/089).
_Avoid_: public export (it includes member-visible data, not just
public), scrape, "the member's seamrip" (it is the community's quilt, not
theirs — the member is who may take it, not what it contains)

**Personal export**:
Everything about *you* — profile, your memberships including hidden
flags, your proposals, votes, and comments. A member right, no admin
involved.
_Avoid_: my data download, GDPR export (the right exists regardless of
jurisdiction)

**Seamripped from**:
A quilt's own line on its Label naming the quilt it forked out of, with a
link. Prefilled on import and removable without ceremony — lineage is
worth recording, but a community that left its stewards is never made to
keep a link to them. The inverse of a moved-to pointer: that one is the
old home pointing forward, this one is the new home looking back, and
neither forwards anything automatically.
_Avoid_: parent quilt (there is no hierarchy between instances), upstream
(git register), origin

**Moved-to pointer**:
A profile's or patch's own signpost to its new home on another quilt
(docs/adr/090). Set by that patch's admins at Patch Settings, or by the
person themselves at account settings. The UI word is plain: a patch that
has one says it has **moved**, and the discovery card's chip reads
**Moved**. The old page keeps working and stays readable — what stops is
new joins, new follows, and event suggestions from outside, each answered
with the new address. Carried on the ActivityPub actor as `movedTo`; the
federated `Move` activity is still future work, on purpose.
_Avoid_: redirect (nothing is forwarded automatically), migration (the
pointer points; people choose), moved patch as a status (it is a field on
a patch, not a fourth value beside active / unclaimed / archived)

## Place

**Address**:
A patch's free-text description of where it is, in its own words —
"Lancaster, PA", "above the record shop on Prince St", or nothing at all.
Prose meant for people to read, never parsed and never stored as anything
but itself. Naming a place here does not put the patch on the map: an
address and a map position are separate acts, so a patch can say where it
is without being findable there. Where a **gazetteer** is installed the
text is looked up to offer a **suggested placement**, but that is a
proposal shown to a person, never a value written from prose — the third
example above is the reason, and it resolves to nothing by design. Backend
column: `nodes.address`. The word `location` is reserved for
an event's venue text (`events.location`) and never names this field.
_Avoid_: location (it means the event field), place, venue (events have
those), where

**Location**:
An event's venue in prose, written name-first — "The Selvage", or "Lanc
Workshop & Tool Library, 433 Ice Avenue, Lancaster, PA". One free-text
field, never parsed into parts and never geocoded; a map position is a
separate act (`events.latitude`, `events.longitude`). Name-first is a
contract, not a coincidence: every importer that assembles a location puts
the venue ahead of the street, so a surface short on room truncates from
the tail and still names the place (docs/adr/046). The patch's own prose
field is **Address** above — the two never name each other. Backend
column: `events.location`.
_Avoid_: address (that is the patch's field), venue and address as two
fields (it is one), place, where

**Map location**:
A patch's placed marker on the map — a numeric latitude/longitude pair a
patch admin sets by dragging a marker on the Leaflet map the app already
ships. Deliberately plain, no textile coinage: it is a coordinate, not a
woven thing. Independent of the address above it — an address is prose, a
map location is a placed point, and naming one never sets the other. Unset
position means the patch is simply off the map; there is no separate on/off
flag. Placement is always an explicit act (drop or drag the marker,
confirm), so its coarseness is the admin's to choose — a marker can sit at
neighbourhood level on purpose, and a **suggested placement** becomes a map
location only when someone confirms it. Backend columns: `nodes.latitude`,
`nodes.longitude`.
_Avoid_: pin (retired — docs/adr/027), coordinates (as the UI label),
address (that is the prose field, not the marker), geocoded location (a
lookup proposes, a person places)

**Locations** (of a patch):
The places a patch is: one list of equals, each a name ("Studio"), an
address in prose and an optional marker, in the order the patch's admins
keep (docs/adr/2026-12-12-no-location-is-the-main-one.md). None is the
main one. The **Address** and **Map location** entries above describe any
one of them. Backend: the first in the order is stored on `nodes`, the
rest in `node_locations`; on the wire, `locations`.
_Avoid_: primary, main or other location (none is), branch, venue (events
have those), location on its own for a patch's (that is the event field)

**Suggested placement**:
A marker the **gazetteer** proposes from a patch's **address**, shown
provisionally and saved only when a person confirms it. It is not a map
location until then: an unconfirmed suggestion leaves the patch off the
map, which is what keeps a placed point placed rather than derived.
_Avoid_: guess, auto-location, geocoded marker, best guess

**Gazetteer**:
An index of the places inside an instance's own geographic radius — named
venues and street addresses — built offline from an OpenStreetMap extract
and copied onto the server as a file beside the database. Optional
infrastructure, never community data: an instance without one simply
offers no **suggested placement**, and it is a cache of somebody else's
dataset, so it does not travel in a seamrip.
_Avoid_: geocoder (it names the process, not the thing), place index,
address book, place database

## Tile appearance

**Tile**:
A patch as rendered in the quilt: its palette, block, and rotation.
_Avoid_: square, cell

**Tile seam**:
The line two neighbouring tiles share. It belongs to the boundary, not to
either tile: both neighbours read the same wandering lattice
(docs/adr/066). Since
docs/adr/2026-12-09-tiles-stand-a-small-gap-apart.md the tiles no longer
meet on it. Each steps back half a **tile gap** from the seam, so the seam
is the centre line of the gap and is not itself drawn.

**Tile gap**:
The space between two tiles, 5 screen pixels, with the page showing
through. Cut from the lattice, so it follows the seam's wobble and two
tiles can never overlap; held at its width by re-cutting the fabric when
the zoom crosses a power of two. It grows a little close up, and a re-cut
fades in rather than snapping
(docs/adr/2026-12-14-the-gap-grows-as-you-zoom-in.md). Each tile's own edge carries the stitch
ink (screen pixels) and the bevel, puff and light (world units, a
property of cloth). There is no **binding** any more: a quilt of separate
tiles has no outer join to bind.

Plain "seam" is the block drafter's (below): a line sewn *within* one
block. Same word, two scales, as in real quilting — say which when both
are in play. The quilt canvas draws the drafter's seams too, as the
hairlines between fabrics inside a tile.
_Avoid_: border, gutter, raw edge (the retired per-tile outline),
sashing (that is the framing between remote-quilt regions — see above)

**Name badge**:
The pill floating over a tile that names its patch: the patch's motif and
its name, centered. The motif is the same mark the tile otherwise wears in
its corner, moved into the badge while the badge is on screen, so a tile
carries one mark of what it is rather than two. How the viewer stands with
the patch, and whether it is unclaimed, stay corner marks on the tile
itself. The glyph is one muted color on every badge, never the patch's
own. Badges reveal progressively as tiles earn
on-screen room, and where badges would crowd the larger tile's wins — the
rest wait for a closer zoom. What a badge needs to *appear* and what it
needs to *stay* are deliberately different: a badge already on screen is
placed first, holds down to a smaller tile, and — while its tile is roomy
enough to be worth reading — may sit closer to its neighbours than a new
one would be allowed. A name a reader has already read should not blink
off and back on while they pinch; a quilt shrunk to a thumbnail should
still give its names back.
A badge's *text* is its name alone; how that text breaks across lines
is decided where the badge lands. A name sits flat on one line until its
neighbours leave no room for a pill that wide, and then stacks onto two
or three — tiles are square and a pill is wide and short, so wrapping
spends the dimension that has room. At the viewport edge it clips rather
than reshapes.
_Avoid_: label / quilt label (the Label is the stewardship disclosure),
pin (retired — docs/adr/027), card, marker

**Corner mark**:
A small glyph a quilt tile wears in one of its corners, drawn straight on
the fabric with no disc under it. Two of them, one per corner and one job
each: the **motif** (top-left) says what the patch is, and the viewer's
**role mark** (bottom-right) says how they stand with it. (A third, the
unclaimed mark, was retired: see **Unclaimed outline**.) The motif is white
on every tile, never the patch's identity color:
the fabric already shows how a patch looks, and a colored disc in three
corners of every tile was the loudest thing on the quilt. The role mark
keeps its gold star and red heart, which is how it stays distinct from the
motif beside it. Where the fabric a glyph can land on is too light for it to
read alone (under 3:1 against the glyph's own color), the glyph sits on a
soft dark shadow that fades to nothing at its edge; everywhere else it is
bare. The shadow is decided from the block's own fabrics when the tile is
built, never from what is on screen, so it does not come and go with zoom.
Status, not fabric: like a name badge a corner mark holds a fixed on-screen
size whatever the zoom, and it is never clipped by the tile's seam. One
size is computed per tile and shared by all of its marks, so a tile's marks
appear and vanish together; they shrink, then go, when the tile is too small
to host them. The one exception is the motif on a tile whose name badge is
on screen: the badge carries it, and the corner gives it up until the badge
goes. So every tile still says what it is at every zoom a mark survives,
including where no name badge fits, and none says it twice. A static hero
miniature wears none of them, the same way it wears no name badges.
_Avoid_: pip, chip, badge (that's the name badge), overlay

**Unclaimed outline**:
How the quilt shows that a patch is unclaimed: its name badge is outlined in
dashes where a held patch's has a hairline. Dashed means provisional here as
it does on a suggested placement's marker. It is on the badge and not the
tile, so a tile showing no badge shows nothing; the tooltip, the patch popup
and the patch page say "Unclaimed" in words, and the badge says it to a
screen reader. A patch card does not wear the outline: it carries an
**Unclaimed chip**, the word itself on the card's image. The word is the
patch's state, not what a visitor should do about it.
_Avoid_: unclaimed mark, broken chain link (both retired: a corner glyph
nobody could read without a hover, GitHub issue 574), question mark
(retired — read as "unknown", not "unclaimed"), badge (that's the name
badge), warning, flag

**Palette**:
A named, pre-cut bundle of fabrics a tile is drawn with (the classic
album-art sets). A palette is curated, never free-form; it is one kind of
bundle, not a separate color system.
_Avoid_: theme (overloaded: light/dark UI theme), color scheme

**Block**:
A geometric quilt pattern that a tile is drawn as. Either curated — a
named traditional pattern (Pinwheel, Ohio Star, Log Cabin…) — or drafted
by the patch's admins in the block drafter.
_Avoid_: pattern (overloaded), design

**Blocked person**:
Someone a reader has chosen not to hear. The verb is "block", and it is the
reader's own: it hides that person's notices, replies and proposal comments
from the reader and nobody else, and quiets their words on the reader's bell.
It hides no act (proposals, ballots and the Record are untouched), and the
blocked person is not told. The list is private to the person who made it. Not
the **Block** above, which is a quilt pattern; tables, routes and files say
`blocked`. See docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md.

**Starter block**:
A traditional pattern offered as a draft to open and take apart rather
than a fixed choice to pick between — how drafting the quilt icon begins
(docs/adr/043). Choosing one replaces what is on the canvas; nothing is
saved until you save.
_Avoid_: template, preset, default block (that is the old fixed-choice thing)

**Drafting**:
Designing a block on the grid, the way quilters draft on graph paper:
choose a grid, sew seams between anchors, color the resulting pieces with
fabrics from the bundle. The tool is the block drafter; its output is a
drafted block.
_Avoid_: custom block editor, designer, builder

**Seam**:
A straight line sewn between two anchors, *within* one block. Seams split
every piece they cross. A design has a seam budget — seams are counted,
not unlimited.
_Avoid_: line, stroke, edge; do not confuse with the **tile seam**, the
line between two tiles on the quilt (see Tile appearance)

**Anchor**:
A point on a cell wall where a seam can start or end: corners plus fixed
subdivision points. Anchor density is a function of grid size — finer
grids offer fewer subdivision points per cell. Seams connect anchors only;
there is no free placement.
_Avoid_: vertex, snap point, handle

**Piece**:
A colorable region of a block: a grid cell, or the part of one left after
seams cut through it. Every piece is colored with one fabric from the
bundle. Pieces are always local to one cell — a seam crossing many cells
makes pieces in each, so edits never scramble colors elsewhere.
_Avoid_: face, region, shape, segment

**Fabric**:
A single color as design material. Pieces are colored by fabric slot,
never by raw color value, so a design stays recolorable by swapping
fabrics.
_Avoid_: color (as the stored concept), hex, swatch (that is a fabric as
displayed on the wall)

**Fabric wall**:
The curated set of swatches every design draws from — one wall for the
whole quilt, tuned so any combination coexists. Users pick from the wall;
there is no free color picker.
_Avoid_: color picker, color library, swatch book (that is a bundle's
register)

**Bundle**:
The handful of fabrics a design draws with, chosen from the fabric wall
into a fixed number of slots. Slot one is the patch's identity color. The
classic palettes are pre-cut bundles. Every block is drawn from a bundle,
curated and drafted alike — there is one color system, not a drafter-only
mode.
_Avoid_: color scheme, custom palette (a palette is pre-cut by definition)

**Motif**:
The small mark that stands for a patch: its top-left corner mark on a quilt
tile, and beside its name on a patch card. Chosen from a curated set; unset means it is derived from the
patch's tags — each tag in the vocabulary may carry a motif, and the
patch's first motif-bearing tag wins — falling back to the quilt mark.
Motifs are marks, never uploaded images. Backend key: `icon`.
_Avoid_: icon (overloaded — the UI is full of icons), logo, avatar,
emblem, label (that is the quilt's stewardship disclosure)

**Appearance**:
A patch's chosen palette + block + rotation + motif, treated as one
concept. Unset appearance means the tile is hash-assigned from the patch
ID and the motif is tag-derived — stable but not chosen. User-facing
name: "Patch Appearance".
_Avoid_: theme, style, customization (as a noun), tile settings

**Identity color**:
The single color that represents a patch anywhere it isn't drawn as a full
tile (card banners, the motif corner mark's disc). Always the patch's
palette primary.
Distinct from tag colors, which color tags, not patches.
_Avoid_: brand color, accent

**Muted colors**:
The second way a patch's colors are drawn: every fabric in its tile becomes
that patch's identity color at a fixed lightness step, with chroma only ever
capped, never added. The lightness ramp is shared by every tile, so a muted
quilt varies by hue alone — and a patch that chose neutrals stays neutral,
because nothing is invented for it. It reaches every colour that stands for
something — tiles, card covers, map markers, profile banners, tag chips,
neighbour-quilt sashing — with one exception: the **block drafter** always
draws Default, because a tool for choosing fabric must show the fabric that
was chosen. The block, the rotation and the stored bundle are untouched:
what changes is how a viewer is shown them, never what the patch chose.
Every instance opens in Default, and no instance setting moves that —
Default is the intent, Muted is the accommodation.
_Avoid_: theme (that is light/dark), appearance (that is the patch's own
tile design), palette (that is a pre-cut bundle), quilt mode (a CSS class
already means "on a quilt route"), calm/quiet/low-stimulation mode (they
name a complaint rather than the colours), accessibility mode

**Hover dim**:
The scrim every tile *except* the hovered one takes while a pointer rests on
the quilt, so the tile under the pointer is the one at full strength. A
behaviour, not a preference — nothing to set and nothing to persist. It dims
rather than mutes, deliberately: **Muted colors** owns chroma, so a hover
that muted would do nothing at all for a reader already in Muted. It engages
after a short dwell and holds while the pointer crosses between tiles, for
the reason the name badges hold theirs — a whole-canvas scrim flipping at
every tile boundary strobes. Desktop only; a touch reader gets the docked
profile instead (docs/adr/094).
_Avoid_: spotlight, focus mode, highlight (the hovered tile is not
brightened — everything else is dimmed), muting (that is the standing
colour choice)

**Display menu**:
The two standing choices a viewer makes about how Patchwork looks to them —
**Theme** (light · dark · system) and **Colors** (default · muted). Held per
browser, never on the account, so it reaches a reader with no account; it
sits in the account menu in the global bar when signed in and in that same
slot when signed out, so the control does not move when somebody joins.
_Avoid_: settings (that is the Settings page), preferences, appearance,
view options

**Ink on fabric**:
Anything drawn over a patch's own fabric rather than over a theme surface
— the cover's name and stats, the block drafter's seams and grid.
Ink on fabric does not belong to the light/dark theme and must not flip
with it: what is underneath is a member-chosen bundle under a scrim, never
`--color-bg`. So the tokens live in `:root`, not in the two theme blocks,
and they are where these colors are named — stylesheets reach for the
token, not the literal:
`--color-on-fabric` and `-muted` are the light ink, primary and secondary;
`--color-fabric-scrim` and `-soft` are the dark pad laid behind that ink so
it survives a pale fabric; `--color-fabric-mark` is a dark mark drawn on
fabric (drafter seams and anchors); `--color-fabric-rule` is the grid
beneath them, which must stay quieter than a seam.

Two rules follow, and both were bugs before they were rules. Reaching for
`--color-text` over fabric inverts the ink and it vanishes in one theme.
And ink is set on the element that draws it, never on a container — a
`color` on a wrapper is inherited by everything mounted inside it,
including modals that have nothing to do with the cover (the subscribe
modal shipped white-on-cream this way). A component that paints its own
surface sets its own text color.

The name badge is the deliberate exception: it sits on fabric but wears the
`--color-label-*` family, which does flip with the theme. A badge earns its
contrast by being a frosted pill in the reader's own theme rather than
white ink under a scrim, so it stays legible at a size where a scrim would
swallow the tile beneath it.
Two literals survive on purpose. The Settings pill's pad is tuned between
`-scrim` and `-scrim-soft` for a pill that small, and the quilt canvas
draws its marks from JS, which passes a fill rather than reading a custom
property. Neither is license for a new one in a stylesheet.
_Avoid_: white / #fff (write the token), overlay text, on-cover (fabric is
the material; the cover is only one place it is shown), theme color
