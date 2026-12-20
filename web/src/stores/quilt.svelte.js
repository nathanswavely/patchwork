/**
 * Shared quilt state — used by QuiltCanvas, sidebar panels, and overlays.
 * Extracted from Home.svelte so it's accessible across the app.
 */
import { api } from '../lib/api.js';
import { setTagMotifs } from '../lib/patchIcons.js';
import { setSiteMeta } from '../lib/pageMeta.js';

// --- Instance info ---
let instanceName = $state('Patchwork');
let instanceDescription = $state('');
let instanceModules = $state({ map: true, governance: true, ledger: false });
let instanceSubmissionsEnabled = $state(true);
let instanceIconUrl = $state('');
let instanceStats = $state({ node_count: 0, event_count: 0, member_count: 0 });
let instanceLoaded = $state(false);
// Neighbor quilts (docs/adr/024): the instance's public adjacency list,
// shown to every visitor in the quilt switcher.
let neighborQuilts = $state([]);
let instanceTimezone = $state('');
let instanceDomain = $state('');
// Whether this quilt federates (docs/adr/059). Gates the patch handle in
// Subscribe: without it the actor endpoints are not mounted, so the
// address would resolve to nothing.
let instanceFederation = $state(false);
// Whether this quilt can send mail (docs/adr/071). Signup reads it to decide
// which floor a new account gets — an emailable address, or recovery codes —
// and the sign-in page to decide whether offering to email a link is honest.
// Defaults true so a failed /instance fetch still shows the email option
// rather than hiding the only door someone may have.
let instanceEmailEnabled = $state(true);
// Whether forms ask if AI made what is posted (docs/adr/2026-10-20-a-post-
// says-whether-ai-made-it.md): 'off', 'optional' or 'required'. Defaults to
// the shipped 'optional', so a failed fetch still asks and blocks nothing.
let instanceAiDisclosure = $state('optional');
// Whether a new account needs an invite link (docs/adr/2026-12-04-a-quilt-
// can-take-new-accounts-by-invitation-only.md). About accounts on the quilt,
// never about joining a patch. Defaults false so a failed fetch still offers
// signup; the server refuses it anyway if the quilt is closed.
let instanceInviteOnly = $state(false);
// Whether the quilt reaches out to the owners of its unclaimed patches, by an
// admin's intro or a visitor's link (docs/adr/2026-12-05-anyone-can-tell-the-
// owner.md). Defaults false: a quilt that switched it off must never flash a
// "send them a link" while the payload is in flight.
let instanceOutreachEnabled = $state(false);
// A second, shorter domain the operator points at this quilt for links
// (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md). Empty when there is
// none, and then a patch's link to hand out is its page's own address.
let instanceShortDomain = $state('');
// The one patch this quilt offers a newcomer to join, or null
// (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md). Null
// until the instance answers, so nothing is offered on a guess.
let instanceHomePatch = $state(null);
// Whether the stewards keep a What's new page; the footer links to it only
// then (docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md).
let instanceWhatsNew = $state(false);

// --- Filter state (docs/adr/033) ---
// The filter — tag selection plus the search chip — is standing state that
// narrows every discovery surface. It is set only by explicit acts (chip
// toggles, the search dropdown's "Show matches on the quilt" row), announced
// by the on-surface filter chips wherever it bites, and survives navigation.
// Reload is the only reset: module state, deliberately not persisted.
// The events page is the one surface that also writes it into its URL, so a
// filtered list can be linked (#507, lib/eventsUrl.js); a link that names a
// filter sets it on arrival, and a bare /events leaves it as it stands.

let allTags = $state([]);
// Full vocabulary rows [{id, name, motif, node_count}] — the tag pickers
// and the admin vocabulary page need more than names.
let tagVocabulary = $state([]);
let tagCounts = $state({}); // tag name -> public patch count, from GET /api/v1/tags
// Whether the vocabulary round-trip has resolved. An empty `allTags` means
// two different things before and after it does — "this quilt curates no
// tags" and "we haven't asked yet" — and a surface that branches on the
// vocabulary needs to tell them apart. Discovery mode shipped straight to
// its answer for exactly this reason: it read the pre-load emptiness as a
// quilt with no question to ask.
let tagsLoaded = $state(false);
let selectedTags = $state([]);
let searchQuery = $state('');

// --- Getters ---
export function getInstanceName() { return instanceName; }
export function getInstanceDescription() { return instanceDescription; }
export function getNeighborQuilts() { return neighborQuilts; }
export function getInstanceDomain() { return instanceDomain; }
export function getInstanceFederation() { return instanceFederation; }
export function getEmailEnabled() { return instanceEmailEnabled; }
export function getAiDisclosure() { return instanceAiDisclosure; }
export function getInviteOnly() { return instanceInviteOnly; }
export function getHomePatch() { return instanceHomePatch; }
// Set by Quilt settings after a save, so the admin sees the offer change
// without a reload. `hp` is the public shape or null.
export function setHomePatch(hp) { instanceHomePatch = hp || null; }
export function getOutreachEnabled() { return instanceOutreachEnabled; }
export function getShortDomain() { return instanceShortDomain; }
export function getWhatsNew() { return instanceWhatsNew; }
export function setWhatsNew(on) { instanceWhatsNew = !!on; }
// Called after the admin changes the switch so open forms follow it without
// a reload.
export function setAiDisclosure(mode) { instanceAiDisclosure = mode; }
export function setInviteOnly(on) { instanceInviteOnly = on; }
export function setOutreachEnabled(on) { instanceOutreachEnabled = on; }
export function getInstanceIconUrl() { return instanceIconUrl; }
export function getInstanceModules() { return instanceModules; }
export function getInstanceStats() { return instanceStats; }
export function isInstanceLoaded() { return instanceLoaded; }
export function getSubmissionsEnabled() { return instanceSubmissionsEnabled; }
// Where this quilt keeps time (docs/adr/045): the rung an event's zone
// falls through to when neither it nor its patch names one. Read by the
// event form so a new event defaults to the quilt's clock rather than
// the organizer's laptop.
export function getInstanceTimezone() { return instanceTimezone; }
export function getAllTags() { return allTags; }
export function getTagVocabulary() { return tagVocabulary; }
export function getTagCounts() { return tagCounts; }
export function areTagsLoaded() { return tagsLoaded; }
export function getSelectedTags() { return selectedTags; }

// Tags in usage order (docs/adr/075): the most-worn on this quilt first,
// unworn ones alphabetical after. This is the whole suggestion engine —
// what this quilt wears, identical for every viewer including anonymous
// ones, and verifiable in one click ("nine patches wear this"). Never what
// other people follow, which at community scale is computed from a handful
// of humans and discloses the memberships docs/adr/006 protects.
//
// Raw vocabulary order was never a decision; both discovery mode and the
// filter chips read this instead.
export function getRankedTags() {
  return [...allTags].sort(
    (a, b) => (tagCounts[b] || 0) - (tagCounts[a] || 0) || a.localeCompare(b)
  );
}
export function getSearchQuery() { return searchQuery; }

// --- Setters ---
export function setSelectedTags(tags) { selectedTags = tags; }
export function setSearchQuery(q) { searchQuery = q; }

export function toggleTag(tag) {
  if (selectedTags.includes(tag)) {
    selectedTags = selectedTags.filter(t => t !== tag);
  } else {
    selectedTags = [...selectedTags, tag];
  }
}

export function clearTags() {
  selectedTags = [];
}

// Drops the whole filter at once — the chips' Clear button.
export function resetFilters() {
  selectedTags = [];
  searchQuery = '';
}

// How many chips are active — the collapsed button's badge count. The
// search chip counts as one: it narrows like any tag.
export function getActiveFilterCount() {
  return selectedTags.length + (searchQuery.trim() ? 1 : 0);
}

// --- Order and the in-view lens (docs/adr/074) ---
// Two things the cards list owns. They sit beside the filter because they are
// the same kind of state — standing, session-ephemeral, never in the URL —
// but neither is part of the filter, and clearing the filter leaves both
// alone: touching one lens never changes another (docs/adr/022).

// Order is not narrowing; it decides what comes first, not what is shown.
// Quilt order — the layout engine's own placement order, centre-out — is the
// default. A→Z is for looking a name up rather than finding something, a job
// the search dropdown already does better. Recently added answers "what is
// new here" from `activated_at`, which is when a community arrived rather
// than when a row was written (docs/adr/076).
let listOrder = $state('quilt'); // 'quilt' | 'alpha' | 'recent'

// The in-view lens narrows the list to the patches inside the canvas's
// viewport. The first surface-local lens: it bites on the quilt and the map
// and has no meaning on the events page, so unlike the filter it does not
// travel. Off until someone turns it on — the canvas zoom-fits at rest, so an
// always-on binding would look like it was doing nothing until it suddenly
// wasn't. Deliberately not addressable: quilt space is re-sewn as membership
// changes, so a saved viewport would come to mean different patches.
let inViewOnly = $state(false);

export function getListOrder() { return listOrder; }
export function setListOrder(order) { listOrder = order; }
export function getInViewOnly() { return inViewOnly; }
export function setInViewOnly(on) { inViewOnly = !!on; }
export function toggleInViewOnly() { inViewOnly = !inViewOnly; }

// "Not following yet" (issue #579) hides the patches a signed-in reader
// already follows, belongs to or runs, so the patch list and Discover show
// what they are missing. A lens like the one above and kept the same way:
// off until asked for, session-ephemeral, never in the URL, and no part of
// the filter, so Clear leaves it alone. It is shared by the two surfaces
// that offer it, and each of them ignores it for a signed-out reader and
// wherever it could only empty the page (lib/notFollowing.js).
let notFollowingOnly = $state(false);

export function getNotFollowingOnly() { return notFollowingOnly; }
export function setNotFollowingOnly(on) { notFollowingOnly = !!on; }
export function toggleNotFollowingOnly() { notFollowingOnly = !notFollowingOnly; }

// On a phone the lens is not a chip in the list's header: it sits in the
// filter sheet the funnel button opens, so the header does not fill up as
// lenses are added. The sheet belongs to the shell, which cannot see the
// list, so the list says when the lens is offered there (the List view is
// showing and the lens is available at all). The funnel's badge counts it
// while it is offered and on.
let notFollowingInSheet = $state(false);

export function getNotFollowingInSheet() { return notFollowingInSheet; }
export function offerNotFollowingInSheet(on) { notFollowingInSheet = !!on; }
export function getSheetLensCount() { return notFollowingInSheet && notFollowingOnly ? 1 : 0; }

// --- Chip collapse preference (docs/adr/033) ---
// One shared preference across every chips home (canvas overlay, top of the
// events page): a person is a chips-open or chips-collapsed person, and the
// interface never disagrees with itself about which. Defaults open on
// desktop, closed on mobile. The mobile canvas sheet is exempt — a sheet is
// open-while-using, never a preference.
const CHIPS_KEY = 'patchwork-filter-chips-collapsed';
// null = no stored preference; the default falls back to the viewport width.
let chipsCollapsed = $state(
  localStorage.getItem(CHIPS_KEY) != null
    ? localStorage.getItem(CHIPS_KEY) === '1'
    : null
);

// Viewport width, tracked reactively so the collapse default recomputes on
// resize. Reading window.innerWidth directly inside getChipsCollapsed()
// wouldn't work: it's not a reactive dependency, so a $derived over it would
// freeze at whatever width the component first rendered at (docs/adr/033).
let viewportWidth = $state(typeof window !== 'undefined' ? window.innerWidth : 1024);
if (typeof window !== 'undefined') {
  window.addEventListener('resize', () => { viewportWidth = window.innerWidth; });
}

export function getChipsCollapsed() {
  return chipsCollapsed ?? viewportWidth < 768;
}
export function setChipsCollapsed(collapsed) {
  chipsCollapsed = collapsed;
  localStorage.setItem(CHIPS_KEY, collapsed ? '1' : '0');
}

// --- Whether the cards pane is shown (docs/adr/111) ---
// The list beside a discovery surface is either there or it is not. Shown is
// the width it has always had; hidden gives the whole window to the canvas,
// which is the signature visual and was never something a reader could ask
// to see all of.
//
// One bit, not a width. Intermediate stops were built and thrown out on use
// (see the ADR): a narrower pane is a worse list and a barely better quilt,
// and the want the control answers turned out to be "get out of the way",
// which has no middle.
//
// It sits here beside the chips rather than in the surface because the
// *shell* needs it too: the filter chips clear the pane's right edge, and
// they live in SocialShell, which has no other reason to know the pane
// exists. Until this, 45% was a literal in three places across two files.
//
// An arrangement, not a lens: it persists, the way the collapsed rail and
// the collapsed chips do and the way the filter, the order and the in-view
// lens deliberately do not (docs/adr/022, docs/adr/074).
const PANE_KEY = 'patchwork-cards-pane-hidden';

// The width shown is the width it was before this control existed. Nothing
// about the default moved, and nobody who never presses the button sees a
// change.
const PANE_WIDTH_CSS = '45%';
const PANE_FRACTION = 0.45;

let paneHidden = $state(localStorage.getItem(PANE_KEY) === '1');

export function isPaneHidden() { return paneHidden; }
export function paneWidthCSS(hidden) { return hidden ? '0px' : PANE_WIDTH_CSS; }

// The fraction of the window the pane covers — what the canvases take as
// `insetRight`. Derived from the same bit the CSS width is, so the two can
// never drift.
export function paneFraction(hidden) { return hidden ? 0 : PANE_FRACTION; }

export function setPaneHidden(hidden) {
  paneHidden = !!hidden;
  localStorage.setItem(PANE_KEY, paneHidden ? '1' : '0');
}

export function togglePaneHidden() { setPaneHidden(!paneHidden); }

// --- Loaders ---
export async function loadInstance() {
  if (instanceLoaded) return;
  try {
    const data = await api('instance');
    if (data?.name) {
      instanceName = data.name;
    }
    if (data?.description !== undefined) instanceDescription = data.description;
    setSiteMeta({ name: data?.name, description: data?.description });
    if (data?.modules) instanceModules = data.modules;
    if (data?.submissions_enabled !== undefined) instanceSubmissionsEnabled = data.submissions_enabled;
    if (data?.icon_url) instanceIconUrl = data.icon_url;
    if (data?.stats) instanceStats = data.stats;
    if (data?.branding?.color) {
      document.documentElement.style.setProperty('--color-primary', data.branding.color);
    }
    if (data?.neighbor_quilts) neighborQuilts = data.neighbor_quilts;
    if (data?.domain) instanceDomain = data.domain;
    if (data?.federation !== undefined) instanceFederation = data.federation;
    if (data?.email_enabled !== undefined) instanceEmailEnabled = data.email_enabled;
    if (data?.ai_disclosure) instanceAiDisclosure = data.ai_disclosure;
    if (data?.invite_only !== undefined) instanceInviteOnly = data.invite_only;
    if (data?.outreach_enabled !== undefined) instanceOutreachEnabled = data.outreach_enabled;
    if (typeof data?.short_domain === 'string') instanceShortDomain = data.short_domain;
    instanceHomePatch = data?.home_patch?.slug ? data.home_patch : null;
    if (data?.whats_new !== undefined) instanceWhatsNew = !!data.whats_new;
    if (data?.geography?.timezone) instanceTimezone = data.geography.timezone;
    instanceLoaded = true;
  } catch { /* keep defaults */ }
}

// Called after the admin changes name or icon so open surfaces (scope
// switcher, document title) refresh without a reload. The timestamp param
// busts the icon's short-lived HTTP cache.
export function applyIdentityChange({ name } = {}) {
  if (name) {
    instanceName = name;
    setSiteMeta({ name });
  }
  instanceIconUrl = `/api/v1/instance/icon?t=${Date.now()}`;
}

export async function loadTags() {
  try {
    const data = await api('tags');
    const rows = (data.items || data || []).map(t =>
      typeof t === 'string' ? { name: t } : t
    );
    tagVocabulary = rows;
    allTags = rows.map(t => t.name);
    // Feed the vocabulary's tag → motif mapping to the motif resolver
    // (docs/adr/021: the mapping is data, not frontend code), and keep
    // per-tag public patch counts for usage-ranked surfaces.
    const motifs = {};
    const counts = {};
    for (const t of rows) {
      if (t.motif) motifs[t.name] = t.motif;
      counts[t.name] = t.node_count || 0;
    }
    setTagMotifs(motifs);
    tagCounts = counts;
  } catch { allTags = []; tagVocabulary = []; tagCounts = {}; }
  finally { tagsLoaded = true; }
}
