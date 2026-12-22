/**
 * The patches whose events the signed-in person muted in the Events list
 * (docs/adr/2026-12-17-a-reader-can-mute-a-patchs-events-in-the-events-list.md).
 *
 * One list, shared by the patch menu (PatchOverflow) and the Events page,
 * so the two agree without each fetching it. It is read once per account
 * and then kept in step by the two verbs below. The server sends it whole
 * and unpaged on purpose (ListMyMutedPatches): it is one person's own list.
 *
 * The hiding itself is the server's: GET /api/v1/events leaves a muted
 * patch's events out of the whole-quilt list, because that list is paged
 * and a filter here would only ever find its own page.
 */
import { api } from '../lib/api.js';

let items = $state([]);
// The account the list was read for, so a different sign-in reads again.
let loadedFor = $state('');
let pending = null;

/** The muted patches, newest first: [{ node_id, slug, name, muted_at }]. */
export function getMutedPatches() {
  return items;
}

/** Whether this patch's events are muted. */
export function isMutedPatch(nodeId) {
  return !!nodeId && items.some((p) => p.node_id === nodeId);
}

/** Reads the list for this account unless it already has. */
export function loadMutedPatches(userId) {
  if (!userId) {
    items = [];
    loadedFor = '';
    return Promise.resolve();
  }
  if (loadedFor === userId) return Promise.resolve();
  if (pending) return pending;
  pending = api('users/me/muted-patches')
    .then((data) => {
      items = data.items || [];
      loadedFor = userId;
    })
    .catch(() => {})
    .finally(() => {
      pending = null;
    });
  return pending;
}

/** Mutes a patch's events. `node` is { id, slug, name }. */
export async function mutePatch(node) {
  await api(`users/me/muted-patches/${encodeURIComponent(node.id)}`, { method: 'PUT' });
  if (!isMutedPatch(node.id)) {
    items = [
      { node_id: node.id, slug: node.slug, name: node.name, muted_at: new Date().toISOString() },
      ...items,
    ];
  }
}

/** Lifts a mute. */
export async function unmutePatch(nodeId) {
  await api(`users/me/muted-patches/${encodeURIComponent(nodeId)}`, { method: 'DELETE' });
  items = items.filter((p) => p.node_id !== nodeId);
}
