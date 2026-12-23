import { api } from './api.js';
import { showToast } from '../stores/toast.svelte.js';

// The picker's rows as the saved links have them: what an edit starts
// from, and what is left when the audience stops being public.
export function savedCoHosts(initialLinks) {
  return initialLinks.map((l) => ({
    id: l.node_id,
    slug: l.node_slug,
    name: l.node_name || l.node_slug,
    status: l.node_status || '',
    can_edit: l.can_edit === true,
    link: l,
  }));
}

// What the every-date edit of a repeating event starts from: the series'
// own co-hosts, as the owner's side reads them
// (docs/adr/2026-12-22-a-repeating-event-keeps-its-co-hosts.md). A failed
// read starts from none, and the save then asks for nothing it was not
// shown.
export async function seriesCoHostLinks(seriesId) {
  try {
    const res = await api(`event-series/${seriesId}/links`);
    return (res?.links || []).filter((l) => l.viewer_side !== 'linked');
  } catch {
    return [];
  }
}

// Turns the picker's rows into link requests once the event is saved: a
// new row is a request (carrying its edit rights, which only this side may
// grant), a dropped row is a removal, and a changed checkbox is a PATCH.
// Each call is its own, so one refusal does not cost the rest; the names
// that failed come back for one toast.
//
// `kind` is where the links live: 'events' for one event, 'event-series'
// for a repeating event, whose co-hosts are asked once for every date
// (docs/adr/2026-12-22-a-repeating-event-keeps-its-co-hosts.md). The two
// sets of routes take the same bodies.
export async function applyCoHosts(id, initialLinks, coHosts, kind = 'events') {
  const failed = [];
  const before = new Map(initialLinks.map((l) => [l.node_slug, l]));
  const after = new Set(coHosts.map((r) => r.slug));
  for (const l of initialLinks) {
    if (after.has(l.node_slug)) continue;
    try {
      await api(`${kind}/${id}/links/${l.node_id}`, { method: 'DELETE' });
    } catch (e) {
      failed.push(`${l.node_name}: ${e.data?.error || e.message}`);
    }
  }
  for (const r of coHosts) {
    const prev = before.get(r.slug);
    try {
      if (!prev) {
        await api(`${kind}/${id}/links`, { method: 'POST', body: { target: r.slug, can_edit: r.can_edit } });
      } else if ((prev.can_edit === true) !== r.can_edit) {
        await api(`${kind}/${id}/links/${prev.node_id}`, { method: 'PATCH', body: { can_edit: r.can_edit } });
      }
    } catch (e) {
      failed.push(`${r.name}: ${e.data?.error || e.message}`);
    }
  }
  return failed;
}

export function reportCoHostFailures(failed) {
  if (failed.length) showToast(`Saved, but not every co-host change went through. ${failed.join('. ')}`, 'error');
}
