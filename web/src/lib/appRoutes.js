import { addRoute } from '../stores/router.svelte.js';

// The SPA's route table, moved out of App.svelte unchanged. Registration
// order matters (first match wins), so it stays one list in source order.
export function registerAppRoutes() {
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

  // The page somebody is sent to make a patch of their own
  // (docs/adr/2026-12-13-someone-can-be-sent-a-link-to-make-a-patch.md).
  // Public and standalone, a doorway like /patches/:slug/yours: the link
  // carries nothing, and the button leads to the ordinary form below.
  addRoute('/start', 'patchStart');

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
  // Help requests' workspace page; its sections come from lib/helpSections.js.
  addRoute('/patches/:slug/lend-a-hand/:section', 'patchHelpDeskSection');
  addRoute('/patches/:slug/lend-a-hand', 'patchHelpDesk');
  // One request for help, and the form a coordinator takes one down on.
  addRoute('/patches/:slug/ask-for-a-hand', 'patchHelpDeskAsk');
  addRoute('/patches/:slug/help/new', 'patchHelpDeskRequestNew');
  addRoute('/patches/:slug/help/:id', 'patchHelpDeskRequest');
  addRoute('/patches/:slug/settings/info', 'patchSettingsInfo');
  addRoute('/patches/:slug/settings/appearance', 'patchSettingsAppearance');
  addRoute('/patches/:slug/settings/members', 'patchSettingsMembers');
  addRoute('/patches/:slug/settings/sources', 'patchSettingsSources');
  addRoute('/patches/:slug/settings/notifications', 'patchSettingsNotifications');
  addRoute('/patches/:slug/settings/noticeboard', 'patchSettingsNoticeboard');
  addRoute('/patches/:slug/settings/help', 'patchSettingsHelp');
  addRoute('/patches/:slug/settings/help/:kind', 'patchSettingsHelpKind');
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
}
