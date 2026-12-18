/**
 * Which workspace surfaces a patch exposes, given the viewer's relationship
 * and the patch's claim state. Kept as pure functions so the tab/section
 * subset is unit-testable on its own — the Svelte shells only map the ids
 * returned here onto icons, hrefs, and page components.
 */

/**
 * Workspace tabs for the patch shell.
 *
 * Unclaimed patches (#6, docs/adr/026) get a purpose-built subset: nobody
 * runs them yet, so there is no governance and no membership to manage. The
 * only live surfaces are the community-recorded events calendar (with the
 * instance admin's submission-review queue) and, for that admin, a pared-down
 * Settings. Claimed patches keep the full role-gated tab row.
 *
 * @param {object} opts
 * @param {boolean} opts.isUnclaimed
 * @param {boolean} opts.isAdmin
 * @param {string}  opts.membershipRole
 * @param {object|null} opts.followerPermissions
 * @param {string} opts.publicMemberList
 * @param {boolean} opts.takesVolunteers the node payload's takes_volunteers
 * @param {boolean} opts.takesRequests the node payload's takes_requests
 * @returns {Array<{id: string, label: string}>}
 */
export function workspaceTabs({
  isUnclaimed = false,
  isAdmin = false,
  membershipRole = '',
  followerPermissions = null,
  publicMemberList = 'everyone',
  takesVolunteers = false,
  takesRequests = false,
} = {}) {
  if (isUnclaimed) {
    const t = [{ id: 'events', label: 'Events' }];
    if (isAdmin) t.push({ id: 'settings', label: 'Settings' });
    return t;
  }

  const t = [{ id: 'governance', label: 'Governance' }];
  const fp = followerPermissions;
  const isFollower = membershipRole === 'follower';

  // What the patch publishes (docs/adr/095) — a different question from
  // the follower key beside it, which hides a tab over a read that stays
  // public. This one is the read. Anyone outside the room gets the public
  // answer; the room itself, and an instance admin, always get the tab.
  const rosterInsider = isAdmin || membershipRole === 'member' || membershipRole === 'admin';
  const rosterHidden = !rosterInsider && publicMemberList === 'nobody';
  const rosterAdminsOnly = !rosterInsider && publicMemberList === 'admins';

  // A tab naming what is behind it: "Members" over a list of three admins
  // misreports the patch, and the page under it says the same word.
  if ((!isFollower || fp?.members !== false) && !rosterHidden)
    t.push({ id: 'members', label: rosterAdminsOnly ? 'Admins' : 'Members' });
  // Events never hides for a follower any more (docs/adr/050's costume
  // objection, discharged for this switch by
  // docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-the-patch-allows.md):
  // follower_permissions.events is now enforced as a read ceiling in Go, so
  // the tab always shows and the list it renders is whatever the server
  // already hands this viewer — that patch's public events when the switch
  // is off, same as the quilt, the map, and the public feed already give.
  t.push({ id: 'events', label: 'Events' });
  // The noticeboard is the room's, and only the room's (docs/adr/081): a
  // member or admin, never a follower, and never a follower-permissions
  // key — those hide tabs over public reads, and this read is withheld.
  // `isAdmin` is not enough on its own, since the node payload sets it for
  // an instance admin with no role here.
  if (membershipRole === 'member' || membershipRole === 'admin')
    t.push({ id: 'noticeboard', label: 'Noticeboard' });
  // "Lend a hand" (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md):
  // where a member volunteers and a coordinator answers, shown only while
  // the patch takes volunteers. A coordinator is always a member or admin.
  // Anybody else who can open the patch reaches the page from the door on
  // its public page, not from a tab.
  if (((membershipRole === 'member' || membershipRole === 'admin') && takesVolunteers) ||
      (membershipRole === 'admin' && takesRequests))
    t.push({ id: 'lend-a-hand', label: 'Lend a hand' });
  if (isAdmin)
    t.push({ id: 'settings', label: 'Settings' });

  return t;
}

/**
 * Where "up" goes from a workspace page that has no section list of its
 * own on screen: a charter, a proposal, a notice, or one of their forms.
 * On a phone the workspace draws it beside the relationship cluster, since
 * the context crumb names only the patch and the browser's back button was
 * the only way out. Section pages return null: their own list is the way
 * around. A page that knows a nearer parent (a charter's history knows its
 * charter) says so through the shell's breadcrumb instead, and that wins.
 *
 * @param {string} routeName
 * @param {string} slug
 * @returns {{href: string, label: string} | null}
 */
export function workspaceUpLink(routeName, slug) {
  const base = `/patches/${slug}`;
  switch (routeName) {
    case 'governanceDocDetail':
    case 'governanceDocNew':
    case 'governanceDocHistory':
    case 'governanceDocPropose':
    case 'governanceRulesPropose':
      return { href: `${base}/governance/docs`, label: 'Documents' };
    case 'governanceProposal':
    case 'governanceProposalNew':
      return { href: `${base}/governance/proposals`, label: 'Proposals' };
    case 'patchNotice':
    case 'patchNoticeNew':
    case 'patchModerationLog':
      return { href: `${base}/noticeboard`, label: 'Noticeboard' };
    default:
      return null;
  }
}

/**
 * What actually happens when this viewer posts an event to this patch.
 *
 * Mirrors the server's rule in events.go (docs/adr/026) rather than the
 * patch's state, because the label has to name the outcome: "New event"
 * when it publishes, "Suggest an event" when it enters review (docs/adr/042).
 * The old profile-side check short-circuited on `isUnclaimed` before it
 * considered direct-post rights, so instance admins and trusted
 * contributors were offered a review queue they bypass.
 *
 * `isMemberOrAdmin` is the role test, not "has a membership row": following
 * is frictionless and grants no write rights, so a follower suggests like
 * anyone else. The node payload's `is_member` now answers the same question
 * (docs/adr/117); before that it was true for followers too, which is why
 * every caller passes the role.
 *
 * `viewerTrusted` reads the node payload's `viewer_trusted`: true when the
 * trusted-contributor grant that applies to this patch reaches this viewer.
 * Trust is given by whoever would otherwise review
 * (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md), so
 * on an unclaimed patch that is the instance admin's grant, quilt-wide or
 * scoped to this one patch, and on an active patch it is the grant that
 * patch's own admins gave. It is about one patch, unlike the signed-in
 * user's own flag, which only ever meant "quilt-wide".
 *
 * @returns {'direct'|'suggest'|'none'}
 */
export function eventPostingRight({
  signedIn = false,
  isInstanceAdmin = false,
  viewerTrusted = false,
  isUnclaimed = false,
  isMemberOrAdmin = false,
  isBanned = false,
  submissionsEnabled = true,
  acceptSuggestions = false,
  hasMoved = false,
} = {}) {
  if (!signedIn || isBanned) return 'none';
  if (isInstanceAdmin) return 'direct';

  // A patch that has moved takes no suggestions from outside (docs/adr/090),
  // and the server says so. Its own members and admins still post, because
  // the old home stays a record and a record can be corrected. This sits
  // after the instance-admin line for the same reason the rest of the
  // function does: it names the outcome, and that one is still 'direct'.
  //
  // Nor does it turn away a trusted contributor: the grant is something the
  // patch gave, so it sits on the members' side of this line.
  if (hasMoved && !isMemberOrAdmin && !viewerTrusted) return 'none';

  if (isUnclaimed) {
    if (viewerTrusted) return 'direct';
    return submissionsEnabled ? 'suggest' : 'none';
  }

  if (isMemberOrAdmin || viewerTrusted) return 'direct';
  if (!submissionsEnabled) return 'none';
  return acceptSuggestions ? 'suggest' : 'none';
}

/**
 * Patch Settings sections.
 *
 * Unclaimed patches drop Members and Notifications — both meaningless for a
 * patch with no membership — and gain Verification, the pre-claim concerns
 * (the trust anchor and claim state, docs/adr/030). Info, Appearance, and the
 * Danger Zone (archiving still applies) are shared with claimed patches.
 *
 * @param {object} opts
 * @param {boolean} opts.isUnclaimed
 * @returns {Array<{id: string, label: string}>}
 */
export function patchSettingsSections({ isUnclaimed = false } = {}) {
  if (isUnclaimed) {
    return [
      { id: 'info', label: 'Patch Info' },
      { id: 'appearance', label: 'Appearance' },
      { id: 'sources', label: 'Event Sources' },
      { id: 'verification', label: 'Verification' },
      // Writing to the listing's owner
      // (docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md).
      // Unclaimed only: an active patch has its owner already.
      { id: 'intro', label: 'Intro' },
      { id: 'danger', label: 'Danger Zone' },
    ];
  }

  return [
    { id: 'info', label: 'Patch Info' },
    { id: 'appearance', label: 'Appearance' },
    { id: 'members', label: 'Roles and requests' },
    { id: 'sources', label: 'Event Sources' },
    { id: 'noticeboard', label: 'Noticeboard' },
    // Areas, kinds of help, their guidelines and their coordinators
    // (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).
    // Claimed only: an unclaimed patch has no admins to keep them.
    { id: 'help', label: 'Help' },
    { id: 'notifications', label: 'Notifications' },
    { id: 'danger', label: 'Danger Zone' },
  ];
}
