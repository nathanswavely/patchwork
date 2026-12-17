/**
 * The sections of the "Lend a hand" workspace page (PatchHelpDesk.svelte),
 * in the order they are shown as its sub-tabs
 * (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).
 *
 * Each slice of help requests appends exactly one or two entries here and
 * nothing else edits this file, so the slices never edit the same page:
 *
 *   { id, label, component, forCoordinators }
 *
 * - `id` is the section's path segment: /patches/:slug/lend-a-hand/:id.
 * - `label` is its sub-tab.
 * - `component` is a Svelte component, rendered with `{ slug, node }`.
 * - `forCoordinators` shows it only to a person who coordinates a kind of
 *   help in the patch or is its admin. Otherwise every active member or
 *   admin of the patch sees it.
 *
 * While this is empty the page shows nothing and the workspace has no
 * "Lend a hand" tab (workspaceTabs in patchWorkspace.js).
 *
 * @type {Array<{id: string, label: string, component: any, forCoordinators: boolean}>}
 */
export const helpSections = [];
