<script>
  import {
    addRoute,
    matchRoute,
    navigate,
    replaceRoute,
    getPath,
    getQuery,
    isSafeRedirectPath,
  } from './stores/router.svelte.js';
  import { checkAuth, isLoggedIn, isAuthChecked, isAdmin, getUser, logout } from './stores/auth.svelte.js';
  import { isMembershipsLoaded, getMemberships } from './stores/memberships.svelte.js';
  import { getPatchName } from './stores/patchName.svelte.js';
  import {
    setRegistryQuilts, loadMultiQuilt, clearMultiQuilt,
  } from './stores/multiQuilt.svelte.js';
  import { loadInstance, loadTags } from './stores/quilt.svelte.js';
  import { scopeForRoute, surfaceForRoute, scopedPath } from './lib/scope.js';
  import { loadRegistry } from './lib/registry.js';
  import { isOnboardingDismissed, welcomePath } from './lib/onboarding.js';
  import { markFamiliar } from './lib/vocab.js';

  // Layout shells
  import SocialShell from './components/SocialShell.svelte';
  import AdminShell from './components/AdminShell.svelte';
  import UserSettingsShell from './components/UserSettingsShell.svelte';
  import ThresholdShell from './components/ThresholdShell.svelte';

  // Social mode pages
  import SocialHome from './pages/SocialHome.svelte';
  import PatchProfile from './pages/PatchProfile.svelte';
  import RemotePatch from './pages/RemotePatch.svelte';
  import UserProfile from './pages/UserProfile.svelte';
  import EventsPage from './pages/EventsPage.svelte';
  import EventDetail from './pages/EventDetail.svelte';
  import PatchShell from './components/PatchShell.svelte';
  import PatchMembers from './pages/PatchMembers.svelte';
  import PatchEvents from './pages/PatchEvents.svelte';
  import PatchNoticeboard from './pages/PatchNoticeboard.svelte';
  import PatchModerationLog from './pages/PatchModerationLog.svelte';
  import NoticeDetail from './pages/NoticeDetail.svelte';
  import EventForm from './pages/EventForm.svelte';
  import PatchForm from './pages/PatchForm.svelte';
  import PatchSetup from './pages/PatchSetup.svelte';
  import ProposalList from './pages/ProposalList.svelte';
  import ProposalForm from './pages/ProposalForm.svelte';
  import ProposalDetail from './pages/ProposalDetail.svelte';
  import GovernanceList from './pages/GovernanceList.svelte';
  import GovernanceRecord from './pages/GovernanceRecord.svelte';
  import GovernanceDetail from './pages/GovernanceDetail.svelte';
  import GovernanceEdit from './pages/GovernanceEdit.svelte';
  import GovernanceVersionHistory from './pages/GovernanceVersionHistory.svelte';
  import GovernanceHub from './pages/GovernanceHub.svelte';
  import PatchSettings from './pages/PatchSettings.svelte';
  import AccountSettings from './pages/AccountSettings.svelte';
  import SecuritySettings from './pages/SecuritySettings.svelte';
  import QuiltsSettings from './pages/QuiltsSettings.svelte';
  import UserSettingsPatches from './pages/UserSettingsPatches.svelte';
  import BlockedSettings from './pages/BlockedSettings.svelte';
  import Dashboard from './pages/Dashboard.svelte';
  import AdminDashboard from './pages/AdminDashboard.svelte';
  import AdminReports from './pages/AdminReports.svelte';
  import AdminTags from './pages/AdminTags.svelte';
  import AdminTagSuggestions from './pages/AdminTagSuggestions.svelte';
  import { adminTabLanding, legacyAdminPath } from './lib/adminPanel.js';
  import { workspaceUpLink } from './lib/patchWorkspace.js';
  import { isNarrow } from './stores/viewport.svelte.js';
  import AdminUsers from './pages/AdminUsers.svelte';
  import AdminAuditLog from './pages/AdminAuditLog.svelte';
  import AdminSubmissions from './pages/AdminSubmissions.svelte';
  import AdminEventSubmissions from './pages/AdminEventSubmissions.svelte';
  import AdminClaims from './pages/AdminClaims.svelte';
  import AdminArchivedPatches from './pages/AdminArchivedPatches.svelte';
  import AdminQuiltSettings from './pages/AdminQuiltSettings.svelte';
  import AdminNeighborQuilts from './pages/AdminNeighborQuilts.svelte';
  import AdminAggregators from './pages/AdminAggregators.svelte';
  import AdminLabel from './pages/AdminLabel.svelte';
  import Label from './pages/Label.svelte';
  import Feedback from './pages/Feedback.svelte';
  import About from './pages/About.svelte';
  import Lining from './pages/Lining.svelte';
  import Governance from './pages/Governance.svelte';
  import AdminLegal from './pages/AdminLegal.svelte';
  import AdminOutreach from './pages/AdminOutreach.svelte';
  import AdminUsage from './pages/AdminUsage.svelte';
  import AdminAttestation from './pages/AdminAttestation.svelte';
  import AdminApps from './pages/AdminApps.svelte';
  import LegalDoc from './pages/LegalDoc.svelte';
  import AiPage from './pages/AiPage.svelte';
  import WhatsNew from './pages/WhatsNew.svelte';
  import SubmitPatch from './pages/SubmitPatch.svelte';
  import ClaimPatch from './pages/ClaimPatch.svelte';
  import PatchContribute from './pages/PatchContribute.svelte';
  import ClaimVerifyEmail from './pages/ClaimVerifyEmail.svelte';
  import AmendmentEditor from './pages/AmendmentEditor.svelte';
  import RulesProposalEditor from './pages/RulesProposalEditor.svelte';
  import GovernanceRules from './pages/GovernanceRules.svelte';
  import Notifications from './pages/Notifications.svelte';
  import Activity from './pages/Activity.svelte';
  import NotificationPreferences from './pages/NotificationPreferences.svelte';
  import PatchSettingsNotifications from './pages/PatchSettingsNotifications.svelte';
  import Login from './pages/Login.svelte';
  import InviteLanding from './pages/InviteLanding.svelte';
  import PatchInvite from './pages/PatchInvite.svelte';
  import PatchForOwner from './pages/PatchForOwner.svelte';
  import SignupComplete from './pages/SignupComplete.svelte';
  import SignInLink from './pages/SignInLink.svelte';
  import Welcome from './pages/Welcome.svelte';
  import Discover from './pages/Discover.svelte';
  import StepUpPrompt from './components/StepUpPrompt.svelte';

  // --- Routes ---
  // Home / discovery. Scope lives in the URL (docs/adr/035): the whole
  // quilt is the unmarked default; My Quilt is the `/my` suffix on each
  // surface. `/events/my` is all-static, so it outranks `/events/:id`.
  addRoute('/', 'home');
  addRoute('/my', 'homeMy');
  addRoute('/patches', 'patchList');
  addRoute('/map', 'map');
  addRoute('/map/my', 'mapMy');
  addRoute('/events', 'eventList');
  addRoute('/events/my', 'eventListMy');
  // /events/new and /:id/edit must register before /events/:id — first match
  // wins, and ':id' would swallow "new".
  addRoute('/events/new', 'eventNew');
  addRoute('/events/:id/edit', 'eventEdit');
  addRoute('/events/:id', 'eventDetail');

  // Community submissions
  addRoute('/submit', 'submitPatch');

  // The Label (docs/adr/023) — public, readable logged out.
  addRoute('/label', 'label');

  // Onboarding-as-statement public surfaces (docs/adr/040) — public,
  // readable logged out, same register as /label.
  addRoute('/about', 'about');
  addRoute('/lining', 'lining');
  addRoute('/governance', 'governance');

  // Feedback to the people who run this quilt — public, readable logged
  // out, and the quilt's rather than the Label's
  // (docs/adr/2026-12-09-feedback-belongs-to-the-quilt.md).
  addRoute('/feedback', 'feedback');

  // Legal documents (docs/adr/028) — public, readable logged out.
  addRoute('/privacy', 'privacy');
  addRoute('/terms', 'terms');
  addRoute('/ai', 'ai');
  addRoute('/whats-new', 'whatsNew');

  // Patch routes
  addRoute('/patches/new', 'patchNew');
  addRoute('/patches/:slug/claim', 'claimPatch');
  // How to add this patch's events without review: the trust ask on an
  // unclaimed patch, joining on an active one
  // (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md,
  // decision 11). Public, and inside the patch shell like the claim.
  addRoute('/patches/:slug/contribute', 'patchContribute');
  // The page a visitor sends to whoever runs an unclaimed patch
  // (docs/adr/2026-12-05-anyone-can-tell-the-owner.md). Public and
  // standalone: it is a doorway for someone with no account, and the link
  // carries no proof, so it leads to the ordinary claim above.
  addRoute('/patches/:slug/yours', 'patchForOwner');
  // Patch setup (docs/adr/039): the second half of a claim, completed
  // through the creation flow prepopulated with the listing's data.
  addRoute('/patches/:slug/setup', 'patchSetup');

  // Email-claim link landing (docs/adr/030) — public: the token is the
  // proof, and the click may happen in a browser with no session.
  addRoute('/claims/verify-email', 'claimVerifyEmail');

  // Social profile
  addRoute('/patches/:slug', 'patchProfile');

  // A patch on another quilt, rendered read-only in-app (docs/adr/024).
  addRoute('/quilts/:host/patches/:slug', 'remotePatch');

  // User profile — public page (docs/adr/006). Also the landing target of
  // the backend's /ap/users/{id} browser redirect.
  addRoute('/users/:username', 'userProfile');

  // Patch shell — canonical URLs (ADR 003: governance is participation,
  // settings is administration; there is exactly one URL per screen).
  addRoute('/patches/:slug/governance/new', 'governanceProposalNew');
  addRoute('/patches/:slug/governance/rules/propose', 'governanceRulesPropose');
  // Reading the rules, which until now had no URL of its own: the only
  // way in was the change form (F-117). Registered after /propose so the
  // more specific path still wins.
  addRoute('/patches/:slug/governance/rules', 'governanceRules');
  addRoute('/patches/:slug/governance/docs/new', 'governanceDocNew');
  addRoute('/patches/:slug/governance/docs/:id/propose', 'governanceDocPropose');
  addRoute('/patches/:slug/governance/docs/:id/history', 'governanceDocHistory');
  addRoute('/patches/:slug/governance/docs/:id', 'governanceDocDetail');
  addRoute('/patches/:slug/governance/docs', 'governanceDocs');
  addRoute('/patches/:slug/governance/proposals', 'governanceProposals');
  addRoute('/patches/:slug/governance/record', 'governanceRecord');
  addRoute('/patches/:slug/governance/:id', 'governanceProposal');
  addRoute('/patches/:slug/governance', 'governanceHub');
  addRoute('/patches/:slug/members', 'patchMembers');
  addRoute('/patches/:slug/events', 'patchEvents');
  addRoute('/patches/:slug/noticeboard/new', 'patchNoticeNew');
  addRoute('/patches/:slug/noticeboard/:id', 'patchNotice');
  addRoute('/patches/:slug/noticeboard', 'patchNoticeboard');
  addRoute('/patches/:slug/moderation', 'patchModerationLog');
  addRoute('/patches/:slug/settings/info', 'patchSettingsInfo');
  addRoute('/patches/:slug/settings/appearance', 'patchSettingsAppearance');
  addRoute('/patches/:slug/settings/members', 'patchSettingsMembers');
  addRoute('/patches/:slug/settings/sources', 'patchSettingsSources');
  addRoute('/patches/:slug/settings/notifications', 'patchSettingsNotifications');
  addRoute('/patches/:slug/settings/noticeboard', 'patchSettingsNoticeboard');
  addRoute('/patches/:slug/settings/verification', 'patchSettingsVerification');
  addRoute('/patches/:slug/settings/intro', 'patchSettingsIntro');
  addRoute('/patches/:slug/settings/danger', 'patchSettingsDanger');
  addRoute('/patches/:slug/settings', 'patchSettings');

  // Retired URL schemes (ADR 003) — redirect to canonical, keep old links alive.
  addRoute('/patches/:slug/manage', 'redirectManage');
  addRoute('/patches/:slug/manage/*', 'redirectManageDeep');
  addRoute('/patches/:slug/charters', 'redirectCharters');
  addRoute('/patches/:slug/charters/*', 'redirectChartersDeep');
  addRoute('/patches/:slug/proposals', 'redirectProposals');
  addRoute('/patches/:slug/proposals/new', 'redirectProposalNew');
  addRoute('/patches/:slug/proposals/:id', 'redirectProposalDetail');
  addRoute('/patches/:slug/governance-setup', 'redirectGovernanceSetup');
  // Not a retired scheme — a shape that was never routed at all. Every event
  // notification, reminder email, and ICS/RSS item pointed here and fell
  // through to the home quilt (issue #56). The producers now emit /events/:id
  // (internal/weblink) and migration 042 repaired the stored rows, but links
  // already sent and feeds already subscribed can't be recalled, so honor it.
  addRoute('/patches/:slug/events/:id', 'redirectPatchScopedEvent');

  // Auth + onboarding
  addRoute('/login', 'login');
  addRoute('/invite/:token', 'invite');
  // The page a patch's invite link opens. Public: it spends nothing, and
  // the reader signs in from it
  // (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md).
  addRoute('/join/:token', 'patchInvite');
  addRoute('/signup/complete', 'signupComplete');
  // The page a sign-in email's link opens. Public: the token is the proof,
  // and the click may happen in a browser with no session.
  addRoute('/login/link/:token', 'signInLink');
  addRoute('/welcome', 'welcome');
  // Discovery mode (docs/adr/075): standing, public, re-enterable. Welcome's
  // steps 2 and 3 used to live behind /welcome's auth gate and were spent
  // after one showing; only the orientation step still belongs there.
  addRoute('/discover', 'discover');

  // User pages
  addRoute('/settings', 'settings');
  addRoute('/settings/notifications', 'settingsNotifications');
  addRoute('/settings/security', 'settingsSecurity');
  addRoute('/settings/patches', 'settingsPatches');
  addRoute('/settings/blocked', 'settingsBlocked');
  addRoute('/settings/quilts', 'quilts');
  addRoute('/notifications', 'notifications');
  addRoute('/activity', 'activity');
  addRoute('/dashboard', 'dashboard');

  // Admin
  // Admin panel — five tabs, two with sections (docs/adr/2026-09-17-an-admin-tab-answers-one-question.md). A section's
  // URL is its tab's plus one segment; a tab's bare URL lands on its first
  // section. The flat scheme this replaced (/admin/reports, /admin/quilt…)
  // survives as a redirect alias below, so old notification links land.
  addRoute('/admin', 'adminDashboard');
  addRoute('/admin/review', 'adminReviewIndex');
  addRoute('/admin/review/reports', 'adminReports');
  addRoute('/admin/review/submissions', 'adminSubmissions');
  addRoute('/admin/review/event-submissions', 'adminEventSubmissions');
  addRoute('/admin/review/claims', 'adminClaims');
  addRoute('/admin/review/tags', 'adminTagSuggestions');
  addRoute('/admin/users', 'adminUsers');
  addRoute('/admin/settings', 'adminSettingsIndex');
  addRoute('/admin/settings/quilt', 'adminQuilt');
  addRoute('/admin/settings/label', 'adminLabel');
  addRoute('/admin/settings/legal', 'adminLegal');
  addRoute('/admin/settings/outreach', 'adminOutreach');
  addRoute('/admin/settings/tags', 'adminTags');
  addRoute('/admin/settings/neighbors', 'adminNeighbors');
  addRoute('/admin/settings/aggregators', 'adminAggregators');
  addRoute('/admin/settings/usage', 'adminUsage');
  addRoute('/admin/settings/archived', 'adminArchived');
  addRoute('/admin/settings/attestation', 'adminAttestation');
  addRoute('/admin/settings/apps', 'adminApps');
  addRoute('/admin/audit', 'adminAudit');
  addRoute('/admin/*', 'redirectAdminLegacy');

  // --- Derived state ---
  let path = $derived(getPath());
  let currentRoute = $derived.by(() => {
    void path;
    return matchRoute();
  });
  let routeName = $derived(currentRoute?.name || 'home');

  // Route categories
  const socialHomeRoutes = new Set([
    'home', 'homeMy', 'patchList', 'map', 'mapMy',
  ]);
  let isSocialHome = $derived(socialHomeRoutes.has(routeName));

  // --- The overlay route (docs/adr/094) --------------------------------
  // A patch profile has one address and two containers, and the room picks:
  // where a discovery surface is on screen to keep, the profile docks over
  // it; where there is none, it is the page. "Is a surface on screen" is a
  // fact only this component holds — the router knows the address it is at,
  // not what that address replaced — so the surface is remembered here
  // while a docked profile sits on top of it.
  //
  // Dropped the moment the reader goes anywhere else: a profile reached
  // from a third page has no surface to keep, so it renders as the page,
  // and the canvas is never rebuilt behind a sheet just to have something
  // there. Which is also what keeps a cold link a page — nothing was ever
  // recorded for it.
  const dockableRoutes = new Set(['patchProfile', 'remotePatch']);
  let isDockable = $derived(dockableRoutes.has(routeName));
  let dockedOver = $state(null);

  $effect(() => {
    const name = routeName;
    if (socialHomeRoutes.has(name)) {
      dockedOver = { routeName: name, quiltScope: scopeForRoute(name) };
    } else if (!dockableRoutes.has(name)) {
      dockedOver = null;
    }
  });

  let docked = $derived(isDockable && dockedOver ? dockedOver : null);
  // Dismissing goes back rather than forward: the entry behind a docked
  // profile is always the surface it was docked over, because opening one
  // pushes and changing which patch is docked replaces (SocialHome).
  function closeDock() {
    history.back();
  }

  // Patch shell routes (governance participation + admin settings)
  const patchShellRoutes = new Set([
    'claimPatch', 'patchContribute',
    'governanceHub', 'governanceProposals', 'governanceProposalNew', 'governanceProposal',
    'governanceRecord',
    'governanceDocs', 'governanceDocNew', 'governanceDocDetail', 'governanceDocHistory', 'governanceDocPropose', 'governanceRulesPropose', 'governanceRules',
    'patchMembers', 'patchEvents',
    'patchNoticeboard', 'patchNoticeNew', 'patchNotice', 'patchModerationLog',
    'patchSettings', 'patchSettingsInfo', 'patchSettingsAppearance', 'patchSettingsMembers', 'patchSettingsSources', 'patchSettingsNotifications', 'patchSettingsNoticeboard', 'patchSettingsVerification', 'patchSettingsIntro', 'patchSettingsDanger',
  ]);
  let isPatchShellRoute = $derived(patchShellRoutes.has(routeName));

  const settingsRoutes = new Set(['settings', 'settingsNotifications', 'settingsSecurity', 'settingsBlocked', 'settingsPatches', 'quilts']);
  const adminRoutes = new Set(['adminDashboard', 'adminReviewIndex', 'adminReports', 'adminTags', 'adminTagSuggestions', 'adminUsers', 'adminAudit', 'adminSubmissions', 'adminEventSubmissions', 'adminClaims', 'adminSettingsIndex', 'adminArchived', 'adminQuilt', 'adminNeighbors', 'adminAggregators', 'adminOutreach', 'adminUsage', 'adminLabel', 'adminLegal', 'adminAttestation', 'adminApps']);
  let isSettingsRoute = $derived(settingsRoutes.has(routeName));
  let isAdminRoute = $derived(adminRoutes.has(routeName));

  // Standalone routes — no shell wrapper
  const standaloneRoutes = new Set(['welcome', 'login', 'invite', 'signupComplete', 'signInLink', 'patchForOwner', 'patchInvite']);
  let isStandaloneRoute = $derived(standaloneRoutes.has(routeName));

  // Social shell wraps everything except standalone pages (admin included —
  // it renders inside the shell so admins keep the global nav and identity).
  let isSocialRoute = $derived(!isStandaloneRoute);

  // Derive active tab for PatchShell. 'claimPatch' gets its own id, distinct
  // from 'governance': it's the one patch-shell route an unclaimed patch
  // must render, and PatchShell redirects any 'governance'-tagged route
  // away from an unclaimed patch (docs/adr/039) — folding claim into
  // 'governance' here would bounce the claim page itself.
  function derivePatchTab(name) {
    if (name === 'patchMembers') return 'members';
    if (name === 'patchEvents') return 'events';
    // Before the settings check: 'patchSettingsNoticeboard' is a settings
    // page, and 'patchNotice*' are the room's.
    if (name.startsWith('patchSettings')) return 'settings';
    if (name.startsWith('patchNotice')) return 'noticeboard';
    // The moderation log is the room's, like the noticeboard it is reached from.
    if (name === 'patchModerationLog') return 'noticeboard';
    if (name === 'claimPatch') return 'claim';
    // Its own id for the reason the claim has one: an unclaimed patch must
    // render it, and a 'governance' tab is redirected away from one.
    if (name === 'patchContribute') return 'contribute';
    return 'governance';
  }
  let patchTab = $derived(derivePatchTab(routeName));

  // Auth-guarded routes.
  let authRequired = $derived(
    ['settings', 'settingsNotifications', 'settingsSecurity', 'settingsBlocked', 'settingsPatches', 'notifications', 'activity', 'dashboard', 'submitPatch', 'claimPatch', 'patchSetup', 'patchNew', 'eventNew', 'eventEdit',
     'governanceProposalNew', 'governanceDocNew',
     'patchNoticeboard', 'patchNoticeNew', 'patchNotice', 'patchModerationLog',
     'adminDashboard', 'adminReviewIndex', 'adminReports', 'adminTags', 'adminTagSuggestions', 'adminUsers', 'adminAudit', 'adminSubmissions', 'adminEventSubmissions', 'adminClaims', 'adminSettingsIndex', 'adminArchived', 'adminQuilt', 'adminNeighbors', 'adminAggregators', 'adminOutreach', 'adminUsage', 'adminLabel', 'adminLegal', 'adminAttestation', 'adminApps'].includes(routeName)
  );

  // The gate is a detour, not a destination, so it carries where the person
  // was headed — query string included, since that is where the errand's
  // details live (a suggest-a-patch CTA arrives with the typed name in
  // ?name=, and dropping it makes them retype what they just typed). The
  // rest of the round-trip already worked: Login honors ?redirect= and
  // persists it across the magic-link hop; only this href threw it away.
  // Seeing a patch as a stranger sees it (F-126).
  //
  // A board member wanted to check what she would be forwarding and the
  // product's only answer was to sign out: "signing out is how I lost my
  // account this afternoon." The mode lives in the URL rather than in a
  // store, which buys two things. A reload keeps the preview, so it is a
  // page you can sit on and read. And any ordinary navigation drops the
  // parameter, so the mode cannot be left on — a person who wandered off
  // still previewing would decide they had lost their access.
  // The banner's own state. api.js reads the same parameter straight off
  // the URL on every call rather than being told by an effect here, which
  // ran after the components under it had already fetched.
  let previewingAsVisitor = $derived(getQuery().get('as') === 'visitor');

  // The way out is the same page without the parameter, as a real page
  // load rather than a client-side navigation.
  //
  // Entering and leaving a preview is a mode switch, not a move between
  // pages: the components that fetch a patch key their effects on its
  // slug, which does not change, so a soft navigation left every one of
  // them holding the answers it already had. Leaving the preview looked
  // like it had done nothing. A reload is the honest mechanism here and
  // costs a rare click a fraction of a second.
  function leavePreview() {
    window.location.assign(getPath());
  }

  let loginHref = $derived.by(() => {
    const qs = getQuery().toString();
    const target = getPath() + (qs ? `?${qs}` : '');
    // Same open-redirect guard the consuming end applies. getPath() is
    // same-origin by construction; this holds if that ever stops being true.
    return isSafeRedirectPath(target)
      ? `/login?redirect=${encodeURIComponent(target)}`
      : '/login';
  });

  // Scope is derived from the URL, never held in memory (docs/adr/035).
  // 'my' or 'local' — other quilts are doorways, never a scope (objects
  // blend, places don't — docs/adr/024). There is no auth-conditional
  // default: `/` is the whole quilt for everyone. A per-person "start on
  // My Quilt" preference redirects once at cold load (below) instead.
  let quiltScope = $derived(scopeForRoute(routeName));

  // The path the app was opened on — captured once, before any in-app
  // navigation, so the landing-preference redirect fires only on a genuine
  // cold entry to `/`, never when the person later navigates to `/`.
  const initialPath = window.location.pathname;
  let didScopeRedirect = false;

  // Landing preference (docs/adr/035): a one-shot at cold load. Gated on
  // auth being resolved; runs at most once regardless. replaceRoute (not a
  // push) so a bare `/` never enters the back stack — back from a patch
  // returns to `/my`, and explicit later visits to `/` still show the whole
  // quilt because this never re-fires.
  $effect(() => {
    if (didScopeRedirect || !isAuthChecked()) return;
    didScopeRedirect = true;
    if (initialPath !== '/') return;
    if (isLoggedIn() && getUser()?.start_on_my_quilt) {
      replaceRoute('/my');
    }
  });

  // A logged-out visitor on a My Quilt route has no quilt of their own to
  // show; drop them to the whole-quilt equivalent of the same surface
  // rather than an empty view. Discovery is public, so this beats a login
  // wall for a bookmarked `/my`.
  $effect(() => {
    if (!isAuthChecked() || isLoggedIn()) return;
    if (scopeForRoute(routeName) === 'my') {
      replaceRoute(scopedPath(surfaceForRoute(routeName) || 'quilt', 'local'));
    }
  });

  let routeParams = $derived(currentRoute?.params || {});

  // Redirects from retired URL schemes (ADR 003). History-replacing so the
  // canonical URL is what people copy and share. The setup flow is gone
  // entirely, so /governance-setup lands on the governance hub.
  const REDIRECTS = {
    redirectManage: (p) => `/patches/${p.slug}/governance`,
    redirectManageDeep: (p) => `/patches/${p.slug}/${p.rest}`,
    redirectCharters: (p) => `/patches/${p.slug}/governance/docs`,
    redirectChartersDeep: (p) => `/patches/${p.slug}/governance/docs/${p.rest}`,
    redirectProposals: (p) => `/patches/${p.slug}/governance/proposals`,
    redirectProposalNew: (p) => `/patches/${p.slug}/governance/new`,
    redirectProposalDetail: (p) => `/patches/${p.slug}/governance/${p.id}`,
    redirectGovernanceSetup: (p) => `/patches/${p.slug}/governance`,
    redirectPatchScopedEvent: (p) => `/events/${p.id}`,
    // A tab with sections has no page of its own on a wide screen
    // (docs/adr/2026-09-17-an-admin-tab-answers-one-question.md). On a
    // narrow one its bare URL is the list of its sections, which the
    // drill-down navigates through, so it stays put.
    adminReviewIndex: () => (isNarrow() ? null : adminTabLanding('review')),
    adminSettingsIndex: () => (isNarrow() ? null : adminTabLanding('settings')),
    // The flat admin scheme, one level up from where each page now lives.
    // Null for a path that never existed: that is a not-found, not a bounce.
    redirectAdminLegacy: (p) => legacyAdminPath(p.rest),
  };
  $effect(() => {
    const target = REDIRECTS[routeName]?.(routeParams);
    if (target) replaceRoute(target);
  });

  // /login should never render the form for an already-authenticated
  // visitor — bounce immediately, honoring ?redirect= the same way
  // Login.svelte does post-auth (docs: issue #9). Gated on isAuthChecked()
  // so this fires once session state is actually known, rather than
  // racing the initial checkAuth() call — otherwise a logged-out visitor
  // could get bounced on stale state, or a logged-in one would see the
  // form flash before the redirect lands.
  $effect(() => {
    if (routeName === 'login' && isAuthChecked() && isLoggedIn()) {
      const requested = getQuery().get('redirect');
      replaceRoute(isSafeRedirectPath(requested) ? requested : '/');
    }
  });

  // /welcome is auth-gated the other direction (docs/adr/040): it's
  // reachable only from signup/invite completion, so an anonymous visitor
  // who lands there directly is bounced to /login instead of rendering the
  // onboarding flow. Same isAuthChecked() gate as the /login redirect above
  // so this fires once auth state is actually known.
  $effect(() => {
    if (routeName === 'welcome' && isAuthChecked() && !isLoggedIn()) {
      replaceRoute('/login');
    }
  });

  function handleNav(e, target) {
    e.preventDefault();
    navigate(target);
  }

  // --- Init ---
  $effect(() => {
    checkAuth();
    loadInstance();
    loadTags();
    // Progressive vocabulary disclosure: after enough visits, VocabLabel
    // drops the plain-language subtitles (see lib/vocab.js).
    markFamiliar();

    // Registry links are a discovery flyer: a session-only overlay on
    // the switcher, never persisted (docs/adr/024, docs/adr/025).
    const params = new URLSearchParams(window.location.search);
    const registryUrl = params.get('registry');
    if (registryUrl) {
      loadRegistry(registryUrl)
        .then((data) => setRegistryQuilts(data.quilts))
        .catch(() => {});
    }
  });

  // Account-backed cross-quilt state: connected quilts + remote follows.
  let multiQuiltLoadedFor = null;
  $effect(() => {
    const loggedIn = isLoggedIn();
    if (loggedIn && multiQuiltLoadedFor !== getUser()?.id) {
      multiQuiltLoadedFor = getUser()?.id;
      loadMultiQuilt();
    } else if (!loggedIn && multiQuiltLoadedFor) {
      multiQuiltLoadedFor = null;
      clearMultiQuilt();
    }
  });

  // After auth, check for a persisted redirect (from owner claim flow).
  $effect(() => {
    if (isLoggedIn()) {
      const pendingRedirect = localStorage.getItem('patchwork_auth_redirect');
      if (pendingRedirect) {
        localStorage.removeItem('patchwork_auth_redirect');
        navigate(pendingRedirect);
      }
    }
  });

  // Redirect new users (zero memberships) to onboarding — unless they've
  // dismissed it (skip must genuinely exit; on an empty instance there is
  // nothing to join, so without this the redirect softlocks). patchNew is
  // exempt: creating a patch is the natural first act on a fresh instance.
  $effect(() => {
    if (isLoggedIn() && isMembershipsLoaded() && getMemberships().length === 0) {
      // 'discover' is exempt for the same reason 'patchNew' is: it is a
      // place a new person can deliberately go, and yanking them back to
      // orientation from the surface orientation hands off to is a loop.
      if (!['welcome', 'discover', 'login', 'invite', 'signupComplete', 'claimPatch', 'patchSetup', 'patchNew', 'signInLink', 'patchForOwner', 'patchContribute', 'patchInvite'].includes(routeName)
          && !isOnboardingDismissed(getUser()?.id)) {
        // The address they asked for rides along (F-053): someone who
        // followed a link to a patch is returned there, not to /discover.
        // Replaced rather than pushed, so Back does not land on the page
        // that redirects here again.
        const qs = getQuery().toString();
        replaceRoute(welcomePath(getPath() + (qs ? `?${qs}` : '')));
      }
    }
  });
</script>

{#if isStandaloneRoute}
  <!-- ===== STANDALONE PAGES: threshold shell (docs/adr/040) ===== -->
  <ThresholdShell>
    {#snippet children()}
      {#if routeName === 'welcome'}
        {#if isAuthChecked() && isLoggedIn()}
          <Welcome />
        {/if}
      {:else if routeName === 'login'}
        {#if isAuthChecked() && !isLoggedIn()}
          <Login />
        {/if}
      {:else if routeName === 'invite'}
        <InviteLanding />
      {:else if routeName === 'signupComplete'}
        <SignupComplete />
      {:else if routeName === 'signInLink'}
        <SignInLink />
      {:else if routeName === 'patchForOwner'}
        <PatchForOwner />
      {:else if routeName === 'patchInvite'}
        <PatchInvite />
      {/if}
    {/snippet}
  </ThresholdShell>

{:else if isAdminRoute}
  <!-- ===== ADMIN PANEL: full-screen takeover (docs/adr/005) ===== -->
  {#if authRequired && !isLoggedIn()}
    <main class="takeover-gate">
      <div class="auth-gate">
        <h2>Sign in required</h2>
        <p class="lt-muted" style="margin-bottom: 1rem;">You need to be logged in to view this page.</p>
        <a href={loginHref} class="lt-btn lt-btn-primary" onclick={(e) => handleNav(e, loginHref)}>Log In</a>
      </div>
    </main>
  {:else}
    <AdminShell>
      {#snippet children()}
        {#if routeName === 'adminDashboard'}
          <AdminDashboard />
        {:else if routeName === 'adminReports'}
          <AdminReports />
        {:else if routeName === 'adminTags'}
          <AdminTags />
        {:else if routeName === 'adminTagSuggestions'}
          <AdminTagSuggestions />
        {:else if routeName === 'adminUsers'}
          <AdminUsers />
        {:else if routeName === 'adminAudit'}
          <AdminAuditLog />
        {:else if routeName === 'adminSubmissions'}
          <AdminSubmissions />
        {:else if routeName === 'adminEventSubmissions'}
          <AdminEventSubmissions />
        {:else if routeName === 'adminClaims'}
          <AdminClaims />
        {:else if routeName === 'adminArchived'}
          <AdminArchivedPatches />
        {:else if routeName === 'adminLabel'}
          <AdminLabel />
        {:else if routeName === 'adminLegal'}
          <AdminLegal />
        {:else if routeName === 'adminOutreach'}
          <AdminOutreach />
        {:else if routeName === 'adminUsage'}
          <AdminUsage />
        {:else if routeName === 'adminQuilt'}
          <AdminQuiltSettings />
        {:else if routeName === 'adminNeighbors'}
          <AdminNeighborQuilts />
        {:else if routeName === 'adminAggregators'}
          <AdminAggregators />
        {:else if routeName === 'adminAttestation'}
          <AdminAttestation />
        {:else if routeName === 'adminApps'}
          <AdminApps />
        {/if}
      {/snippet}
    </AdminShell>
  {/if}

{:else if isPatchShellRoute}
  <!-- ===== WORKSPACE: full-screen takeover (docs/adr/005) ===== -->
  {#if authRequired && !isLoggedIn()}
    <main class="takeover-gate">
      <div class="auth-gate">
        <h2>Sign in required</h2>
        <p class="lt-muted" style="margin-bottom: 1rem;">You need to be logged in to view this page.</p>
        <a href={loginHref} class="lt-btn lt-btn-primary" onclick={(e) => handleNav(e, loginHref)}>Log In</a>
      </div>
    </main>
  {:else}
    <PatchShell slug={routeParams.slug} activeTab={patchTab} up={workspaceUpLink(routeName, routeParams.slug)}>
      {#snippet children()}
        {#if routeName === 'governanceHub'}
          <GovernanceHub />
        {:else if routeName === 'governanceDocPropose'}
          <AmendmentEditor />
        {:else if routeName === 'governanceRulesPropose'}
          <RulesProposalEditor />
        {:else if routeName === 'governanceRules'}
          <GovernanceRules />
        {:else if routeName === 'governanceProposals'}
          <ProposalList />
        {:else if routeName === 'governanceProposalNew'}
          <ProposalForm />
        {:else if routeName === 'governanceProposal'}
          <ProposalDetail />
        {:else if routeName === 'governanceRecord'}
          <GovernanceRecord />
        {:else if routeName === 'governanceDocs'}
          <GovernanceList />
        {:else if routeName === 'governanceDocNew'}
          <GovernanceEdit />
        {:else if routeName === 'governanceDocDetail'}
          <GovernanceDetail />
        {:else if routeName === 'governanceDocHistory'}
          <GovernanceVersionHistory />
        {:else if routeName === 'patchMembers'}
          <PatchMembers />
        {:else if routeName === 'patchEvents'}
          <PatchEvents />
        {:else if routeName === 'patchNoticeboard' || routeName === 'patchNoticeNew'}
          <PatchNoticeboard />
        {:else if routeName === 'patchNotice'}
          <NoticeDetail />
        {:else if routeName === 'patchModerationLog'}
          <PatchModerationLog />
        {:else if routeName === 'claimPatch'}
          <ClaimPatch />
        {:else if routeName === 'patchContribute'}
          <PatchContribute />
        {:else if routeName.startsWith('patchSettings')}
          <PatchSettings />
        {/if}
      {/snippet}
    </PatchShell>
  {/if}

{:else}
  <!-- ===== SOCIAL SHELL (discovery + personal pages) ===== -->
  <!-- While a profile is docked the shell is told the surface's route, not
       the profile's: the surface is what is on screen, and a shell told
       "patchProfile" leaves quilt mode — bordered bar, page gutters, no
       view pill, no chips — around a quilt that is still there. -->
  <SocialShell
    routeName={docked ? docked.routeName : routeName}
    quiltScope={docked ? docked.quiltScope : quiltScope}
    dockOpen={!!docked}
  >
    {#snippet children()}
      {#if authRequired && !isLoggedIn()}
        <div class="auth-gate">
          <h2>Sign in required</h2>
          <p class="lt-muted" style="margin-bottom: 1rem;">You need to be logged in to view this page.</p>
          <a href={loginHref} class="lt-btn lt-btn-primary" onclick={(e) => handleNav(e, loginHref)}>Log In</a>
        </div>

      <!-- ===== SOCIAL HOME: Quilt + Cards =====
           Also the branch a docked profile takes: the surface stays mounted
           under it, at the zoom and pan the reader left it, and the profile
           is drawn at one of the surface's edges (docs/adr/094). The
           surface is the one component that knows which edge it can spare,
           so it draws the dock rather than this chain. -->
      {:else if isSocialHome || docked}
        <SocialHome
          quiltScope={docked ? docked.quiltScope : quiltScope}
          routeName={docked ? docked.routeName : routeName}
          dockedSlug={docked ? routeParams.slug : null}
          dockedHost={docked && routeName === 'remotePatch' ? routeParams.host : null}
          onDockClose={closeDock}
        />

      <!-- ===== EVENTS ===== -->
      {:else if routeName === 'eventList' || routeName === 'eventListMy'}
        <EventsPage {quiltScope} />
      {:else if routeName === 'eventDetail'}
        <EventDetail eventId={routeParams.id} />

      <!-- ===== PATCH PROFILE: Social view ===== -->
      {:else if routeName === 'patchProfile'}
        <PatchProfile slug={routeParams.slug} />

      <!-- ===== REMOTE PATCH: read-only view of a patch on another quilt ===== -->
      {:else if routeName === 'remotePatch'}
        <RemotePatch host={routeParams.host} slug={routeParams.slug} />

      <!-- ===== USER PROFILE ===== -->
      {:else if routeName === 'userProfile'}
        <UserProfile username={routeParams.username} />

      <!-- ===== THE LABEL (docs/adr/023) ===== -->
      {:else if routeName === 'label'}
        <Label />
      {:else if routeName === 'feedback'}
        <Feedback />

      <!-- ===== ABOUT + THE LINING (docs/adr/040) ===== -->
      {:else if routeName === 'discover'}
        <Discover />
      {:else if routeName === 'about'}
        <About />
      {:else if routeName === 'lining'}
        <Lining />
      <!-- The second explaining surface, admitted by docs/adr/068 because
           governance is permission-gated from the reader who needs it. -->
      {:else if routeName === 'governance'}
        <Governance />

      <!-- ===== LEGAL DOCUMENTS (docs/adr/028) ===== -->
      {:else if routeName === 'privacy' || routeName === 'terms'}
        <LegalDoc doc={routeName} />

      <!-- ===== WHERE AI IS (docs/adr/2026-10-20-the-site-says-where-ai-is.md) ===== -->
      {:else if routeName === 'ai'}
        <AiPage />

      <!-- ===== WHAT'S NEW (docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md) ===== -->
      {:else if routeName === 'whatsNew'}
        <WhatsNew />

      <!-- ===== EMAIL-CLAIM CONFIRMATION (docs/adr/030) ===== -->
      {:else if routeName === 'claimVerifyEmail'}
        <ClaimVerifyEmail />

      <!-- ===== USER SETTINGS ===== -->
      {:else if isSettingsRoute}
        {#if routeName === 'settingsNotifications'}
          <NotificationPreferences />
        {:else}
          <UserSettingsShell>
            {#snippet children()}
              {#if routeName === 'settings'}
                <AccountSettings />
              {:else if routeName === 'settingsSecurity'}
                <SecuritySettings />
              {:else if routeName === 'settingsBlocked'}
                <BlockedSettings />
              {:else if routeName === 'settingsPatches'}
                <UserSettingsPatches />
              {:else if routeName === 'quilts'}
                <QuiltsSettings />
              {/if}
            {/snippet}
          </UserSettingsShell>
        {/if}

      <!-- Standalone social pages — no wrapper: .social-main owns the
           gutter (docs/adr/038), so each page renders directly. -->
      {:else if routeName === 'notifications'}
        <Notifications />
      {:else if routeName === 'activity'}
        <Activity />
      {:else if routeName === 'submitPatch'}
        <SubmitPatch />
      {:else if routeName === 'dashboard'}
        <Dashboard />
      {:else if routeName === 'patchNew'}
        <PatchForm />
      {:else if routeName === 'patchSetup'}
        <PatchSetup slug={routeParams.slug} />
      {:else if routeName === 'eventNew'}
        <EventForm />
      {:else if routeName === 'eventEdit'}
        <EventForm eventId={routeParams.id} />

      {:else}
        <div class="auth-gate">
          <h2>Page not found</h2>
          <p class="lt-muted" style="margin-bottom: 1rem;">The page you're looking for doesn't exist.</p>
          <a href="/" class="lt-btn lt-btn-secondary" onclick={(e) => handleNav(e, '/')}>Back to Quilt</a>
        </div>
      {/if}
    {/snippet}
  </SocialShell>
{/if}

{#if previewingAsVisitor}
  <!-- Always on screen while the mode is on. A preview you cannot tell
       you are in is worse than no preview: every surface is quietly
       answering a different question. -->
  <div class="visitor-banner" role="status">
    <span>You are seeing this patch as a visitor sees it. Nothing you do here changes anything.</span>
    <button class="lt-btn lt-btn-sm" onclick={leavePreview}>Leave preview</button>
  </div>
{/if}


<!-- Mounted once, for every surface (docs/adr/099). Registering it here is
     what lets lib/stepUp.js ask for a recovery code without the seven
     screens that confirm irreversible actions each carrying their own copy
     of the flow. With it unmounted, withStepUp throws as it always did. -->
<StepUpPrompt />

<style>
  .visitor-banner {
    position: fixed;
    left: 50%;
    bottom: 1rem;
    transform: translateX(-50%);
    z-index: 60;
    display: flex;
    align-items: center;
    gap: 0.75rem;
    max-width: calc(100vw - 2rem);
    padding: 0.55rem 0.9rem;
    border: 1px solid var(--color-accent);
    border-radius: var(--radius);
    background: var(--color-surface);
    box-shadow: 0 4px 16px rgb(0 0 0 / 18%);
    font-size: 0.85rem;
    line-height: 1.4;
  }

  .takeover-gate {
    display: flex;
    align-items: center;
    justify-content: center;
    min-height: 100vh;
  }

  .auth-gate {
    text-align: center;
    padding: 3rem 0;
  }
</style>
