/**
 * The sections of the "Lend a hand" page (PatchHelpDesk.svelte), in the
 * order they are shown as its sub-tabs
 * (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).
 *
 * Each slice of help requests appends its entries here, so the slices never
 * edit the same page:
 *
 *   { id, label, component, forCoordinators }
 *
 * - `id` is the section's path segment: /patches/:slug/lend-a-hand/:id.
 * - `label` is its sub-tab.
 * - `component` is a Svelte component, rendered with
 *   `{ slug, node, volunteering, onVolunteering }`: the page reads
 *   GET nodes/{slug}/help/volunteering once and hands it to every section,
 *   with the function that replaces it after a write.
 * - `forCoordinators` shows it only to a person that read says coordinates
 *   a kind of help in the patch or is its admin (`viewer.coordinates`).
 * - `forVolunteers` shows it only to a member the patch has approved as a
 *   volunteer for something, since only they are put on a request.
 *   Otherwise everyone who can open the page sees it.
 */
import HelpVolunteer from '../components/HelpVolunteer.svelte';
import HelpVolunteers from '../components/HelpVolunteers.svelte';
import HelpRequests from '../components/HelpRequests.svelte';
import HelpYours from '../components/HelpYours.svelte';

/** @type {Array<{id: string, label: string, component: any, forCoordinators: boolean}>} */
export const helpSections = [
  // First, so a person who coordinates lands on who is waiting on them;
  // everybody else has only the one section and lands on that.
  { id: 'requests', label: 'Requests', component: HelpRequests, forCoordinators: true },
  { id: 'volunteers', label: 'Volunteers', component: HelpVolunteers, forCoordinators: true },
  { id: 'yours', label: 'Your help', component: HelpYours, forCoordinators: false, forVolunteers: true },
  { id: 'volunteer', label: 'Sign up', component: HelpVolunteer, forCoordinators: false },
];
