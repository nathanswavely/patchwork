package handler

// Default legal documents (docs/adr/028). Every deployment serves these
// from first boot; the instance admin can replace either wholesale from
// the admin panel (stored in instance_settings, docs/adr/014 pattern).
//
// These templates describe what the SOFTWARE actually does — every claim
// here is checked against the codebase. If a feature changes in a way
// that falsifies a sentence below (e.g. adding analytics, changing what
// federates, changing what account deletion erases), update the sentence
// in the same PR. A privacy policy that drifts from the code is worse
// than none.
//
// The deletion section is the sharpest case of that rule and the reason it
// is written down: it enumerates what account_deletion.go erases, what it
// keeps, and both refusals. Change that handler's lists and this text is
// wrong the same day (docs/adr/086).
//
// {quilt_name} and {domain} are substituted at serve time with the
// effective instance name (DB override or patchwork.yaml) and configured
// domain, so a rename never strands a stale name inside a legal document.
// {usage_stats} is substituted with whichever of the two paragraphs below
// is true of this deployment right now, because visitor counting is a
// switch and the policy has to say which way it is set.
//
// The paragraph on embeds is bound the same way to
// internal/handler/embed.go and to where its route is registered
// (docs/adr/2026-12-09-a-patch-shows-its-events-on-its-own-site.md): no
// script, no cookie, nothing stored, outside the visitor counter.
//
// The paragraph on requests for help is bound to
// internal/handler/help_request_state.go and help_room.go
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decisions 9 and 17): who may read a request is helpRequestViewSQL, and
// its two numbers are helpEraseAfter and helpGivenConfirmAfter.
// TestThePrivacyPolicySaysWhatHelpHolds fails when either constant moves
// and the sentence does not.
//
// Formatting: one line per paragraph and per list item — the frontend
// renders markdown with breaks:true (single newlines become <br>), so a
// wrapped paragraph would render ragged.

const defaultPrivacyPolicy = `*This is the default privacy policy that ships with the Patchwork software. It describes what the software actually does. The people who run {quilt_name} can replace it with their own, and if they have, this notice won't be here.*

## The short version

This site, {quilt_name}, is not for profit and there is no monetization. There are no ads or trackers, no analytics scripts, and none of your data gets sold or rented to anyone (even in anonymized form). The site keeps the bare minimum it needs to function: an email address to sign you in, your submitted profile details, and a record of which patches you join and what you post there. Real people run this server. The [Label](/label) is where you can find their info.

## What this site collects

**Account information.** Your email address, if provided, which is used to send sign-in links and any notifications you turn on, plus your chosen username. A display name, bio, and avatar are stored only if you add them. Passkeys are stored as public keys. The private key never leaves your device, and there are no passwords anywhere in the system.

**Activity.** The patches you join, follow, or administer, the proposals and votes you take part in, and anything you post or edit, events included. There is no RSVP on this site and no record of whether you went to anything.

**Events you say you are going to.** If you mark that you are going to an event, the site keeps that mark so the event shows on your own calendar. Nobody is shown your name, and nothing lists who is going. The event's hosts see how many people are going; on a small event that can be one, so a host may guess who. The mark is deleted 30 days after the event, when you take it back, or when you delete your account. It is never sent to other servers. Whoever runs the database can read it, like everything stored here.

**People you block.** If you block someone, the site keeps that list. It is private to you, no patch admin or site admin screen shows it and it writes nothing to the audit log, and the person who runs the database can read it, as they can everything else stored here.

**Feedback.** The [feedback form](/feedback) keeps your message, your account or the address you gave, and when you sent it. A "something is broken" report also keeps the page, the site version and your browser or app. Only administrators can read it.

**Requests for help.** A patch can take down a request for help for a person who has no account here, such as someone who phoned. For that person it keeps a name, one way to reach them, an address if they gave one, and what they asked for. Only the patch's coordinators for that kind of help and its admins can read it, and a volunteer can read it only once they accept the request. It is erased 30 days after the request closes. A request marked done closes after 14 days if nobody says otherwise.

**Technical records.** Signing in stamps your session with an IP address. Administrative actions go into an audit log along with the acting account and IP address. The IP address is removed from each entry after 30 days. The audit log records that you voted on a proposal, never how. The web server as shipped keeps no log of visits. All of this exists for security and troubleshooting. None of it is used for profiling.

{usage_stats}

**Embeds.** A patch can embed its public events on its own website. The embed runs no script, sets no cookie and is not counted. Loading it sends this server your IP address, as any web request does.

## What other people can see

Profiles are public pages showing your username, display name, bio, avatar, and whichever memberships you have chosen to show. Each membership has its own visibility switch, and you hold it. The same switch controls both your profile and the patch's public member list, so the two never disagree. A membership you hide stays visible to that patch's admins and members inside the patch workspace, since the people you organize with can already see you in the room. The list of patches you follow never appears on your profile.

Your email address is never shown publicly. Only this site's administrators can see it.

A patch's noticeboard, meaning its notices and the replies under them, is visible only to that patch's admins and members. Nothing on it appears publicly, reaches followers, or leaves this site. A report about a notice goes to that patch's admins, who are the only people besides its members who can read it.

You can add a contact card (a phone number, an email address to reach you at, and a short note) and share it patch by patch. It is shown only to the admins and members of the patches you switch sharing on for, inside that patch's Members room. It never appears on your profile, in a public member list, or anywhere outside this site, and sharing is off for every patch until you turn it on.

## Federation: where your public content travels

This site can speak ActivityPub, the protocol behind Mastodon and similar networks. With federation enabled, public content can be copied to other servers when someone there follows a patch here. That covers patch profiles, public events, and public posts. Two things to understand:

- Other servers keep their own copies under their own policies. Deleting something here sends a deletion notice, but this site cannot force another server to honor it.
- When you follow a patch on another quilt, the follow is relayed through this site's shared service account rather than your own identity, so your name never appears in a remote follower list.

Membership records never federate. What leaves this server is only what was already public on it.

## Maps

The map is drawn from tiles fetched from OpenFreeMap, or from OpenStreetMap's own tile server on a browser that cannot draw the vector kind. Opening a map page sends those servers your IP address, the way any server your browser fetches from receives it, and nothing else. Apart from map tiles, a page here fetches only from this site, unless you have connected another quilt in your settings, in which case your browser reads that quilt's public pages directly.

## Cookies

This site sets one cookie. It's the HTTP-only session cookie that keeps you signed in. That's it. There are no advertising or third-party cookies here, and no cross-site tracking of any kind. There is no cookie banner because there is nothing to consent to.

A few conveniences are kept in your browser's own storage rather than on the server: whether you collapsed the sidebar, a draft you were writing, that you have seen the introduction. That storage never leaves your browser, nobody here reads it, and it is yours to clear.

## Email

Sign-in links and any notifications you turn on go out through the email server this site's stewards configured. So does a patch invitation sent by email. The address is deleted when the invitation is used, taken back or expires. Email always passes through the providers involved on both ends, yours and this site's.

## The seamrip: data portability

Patchwork is built so a community can pack up and leave. Site administrators can export the instance's data, membership records included, to start a successor site. That is deliberate: it is the safety valve if this community's leadership goes sideways. The community can fork itself under new stewards, and the connections between people and patches survive the move. Sessions, passkeys, email delivery settings, and federation keys never travel in an export. A deleted account travels as the emptied record it became, not as an account, so the successor site inherits the erasure along with everything else.

You do not need an administrator to get your own copy. **Download my data** in your account settings hands you one file with everything this site holds about you: your profile and contact card, every membership including the ones you keep hidden, the proposals, votes, comments, notices and events you wrote, your settings and notifications, and the log of your own sign-ins. It contains nothing anyone else wrote and no sign-in secrets, so the file cannot be used to get into your account.

The same goes for the quilt itself. **Member seamrip** in your account settings hands you this site as you can already see it, in the format a new Patchwork reads. It holds the patches, events, charters, proposals and member lists that are open to you. It holds no email addresses, no contact cards, no noticeboards, and nothing from a patch you are not in. Other people appear in it as a username, a display name and an avatar, which is enough for a new site to invite them back. Nobody can be signed in from that file either. Taking a copy is recorded in the audit log, and there is a limit of two a day.

## How long things are kept, and deletion

Your content and account stay until you delete the account yourself, from Settings. Deleting is immediate and cannot be undone. It asks you to confirm with a passkey and to type your username. It treats two kinds of data differently.

**Erased.** Your email address, display name, bio, links, avatar, and contact card. Your passkeys, recovery codes, and sessions, so nobody can sign in as you again. Your personal calendar link, your notification settings, and any unread notifications. The quilts you had connected, the patches you followed on other quilts, and every membership you held here. Any claim on a patch still waiting for review, and any candidacy in an election that had not closed.

**Kept, with your name removed.** The things you took part in: proposals you wrote, votes and ballots you cast, comments, notices and replies, events you posted, calendar feeds you attached, and decisions you recorded on a patch's behalf. This site exists to hold a community's record of what it decided. A tally that quietly loses a voter is not a record anyone can check. Those entries stay, and they now read as "Deleted account" with no name and no link. Your account row survives with nothing in it. Your username stays retired rather than freed, so no stranger inherits links that pointed at you. Your profile page stops existing.

One consequence is worth stating plainly. A vote of yours on a proposal that is still open stops counting toward its result, because the tally counts current members and you are no longer one. This is exactly what happens when anybody leaves a patch. Anything already decided stays decided.

**Two refusals.** You cannot delete your account while you are the only admin of a patch. The site names those patches and asks you to hand them over first, because the alternative is a community nobody can administer. The last remaining administrator of the whole site cannot delete their account either.

Deletion cannot reach outside this server. Anything federation already copied elsewhere is held by those servers under their policies. This site sends a deletion notice for your account to every server known to follow it and stops answering for it afterwards, but it cannot make anyone honor that notice. Data that went out in an export made before you deleted is likewise a copy nobody here can reach.

If you would rather have a steward do this, or want specific content removed without closing your account, the people on the [Label](/label) can help. Their tools can hide content and suspend an account. The erasure described above is the one you perform yourself.

## Age

This site is not directed at children under 13, and nobody under 13 may create an account.

## Changes

If this policy changes, the change shows up on this page. The software keeps no hidden version of it. What you read here is what the site operates under.

## Who to talk to

The stewards named on the [Label](/label) run {quilt_name}. For any question about your data, they are the people to ask.`

// The two states of the visitor-counting paragraph
// (docs/adr/2026-09-18-counting-visitors-without-watching-anyone.md). Every
// clause of the "on" text is a property of internal/middleware/usage.go;
// change one and change the other.
const usageStatsOnText = `**Visitor counts.** The stewards have turned on visitor counting. The server counts how many times each kind of page was loaded on each day, and how many different browsers loaded any page that day. To tell browsers apart within a day it hashes your address and browser type with a secret it draws at random, keeps only in memory, and replaces every midnight, so the count cannot be turned back into you and no two days can be joined. No script runs in your browser for this, nothing is stored there, only daily totals are ever written down, and they are deleted after 13 months. Pages are counted by their shape, never with anything typed after a question mark.`

const usageStatsOffText = `**Visitor counts.** This site does not count its visitors. The software can keep daily page-view totals, computed on the server with no script and no cookie, but the stewards have not turned that on. If they do, this paragraph will say so.`

const defaultUserAgreement = `*This is the default user agreement that ships with the Patchwork software. The people who run {quilt_name} can replace it with their own, and if they have, this notice won't be here.*

## The short version

Be someone your community would vouch for. Your posts are yours, the stewards can moderate the site, and since this is run by your community, uptime may not be guaranteed. If you ever stop trusting how the place is run, the software guarantees your community the right to leave with its data.

## What this is

{quilt_name} is a community site run by the people named on the [Label](/label), called the stewards from here on, using the open-source Patchwork software. Nobody operates it as a company or a commercial service. Creating an account or using the site means you agree to what's on this page.

Every group here is a patch, and the patches govern themselves. People and shared events are the only thing connecting them: nothing on this site ranks what you (individually) see or competes for your attention. [What is Patchwork?](/about) explains how the place works.

## Who can join

You must be at least 13 years old to have an account. Accounts are for people. Bots and automated posters don't get one.

## Your account

Sign-in is by email links and passkeys, so there is no password to guard. The email account and devices you use to sign in are still your responsibility, and what happens through your account is yours to answer for. Don't share access to your account or use someone else's.

## Your content

What you post is yours, and you keep every right you already had. So the site can function, you give {quilt_name} permission to store your content, show it to the people it's addressed to, and, where federation applies to public content, pass it along to other servers that follow this one. The same permission covers the seamrip: if this community exports its data to continue elsewhere, public content and membership records go with it, as described in the privacy policy. Anything you post publicly can be seen, copied, and shared the way public things on the internet are, and you agree to that too.

## Conduct

These rules apply everywhere on this site:

- No harassment, and no content that attacks people for who they are. Racism, antisemitism, misogyny, homophobia, transphobia, ableism, and fascist organizing are not welcome here. 
- No illegal content, no spam, no impersonation, and no attempts to break or abuse the platform or other people's accounts.
- Every patch starts from [the lining](/lining), the shared community-standards baseline that ships with the software. A patch can amend its copy, but amendments are public and the patch is visibly marked as having changed them. Joining a patch means playing by its standards and published charters, whatever they currently say.

These expectations don't wait for you to join anything. They cover every way you use the site, from following and reading to commenting and voting, member of a patch or not.

## Moderation

The stewards can remove content, restrict accounts, or close accounts that violate this agreement, without prior notice where they judge that necessary to protect people or the site. Posting content that infringes someone else's copyright will, if repeated, cost you your account. To report copyright infringement or any other abuse, contact the stewards through the [Label](/label).

## If you don't like how this place is run

Disagreement is not a violation. Patchwork keeps governance visible and makes leaving real: any member can export what they can already see, and a community can seamrip itself to new stewards. The [Label](/label) explains how this site is run, what it costs, and where the exit is.

## No warranty

Volunteers run this site on real hardware, with no promise of uptime, availability, or permanence. It is provided **as is**, without warranty of any kind. To the fullest extent permitted by law, the stewards are not liable for damages arising from your use of the site or from content other people post, so back up anything you can't afford to lose.

## Changes and ending

This agreement can change, and the current version is always this page. Using the site after a change means accepting it. You can stop using the site whenever you like, and you can delete your account yourself from Settings. The privacy policy sets out exactly what that erases and what stays in the community's record. Two things it will not let you do: walk out as the only admin of a patch, or as the last administrator of the site. Hand those over first. The stewards can end the agreement on their side by closing your account, as described under Moderation.`
