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

// Turns the picker's rows into link requests once the event is saved: a
// new row is a request (carrying its edit rights, which only this side may
// grant), a dropped row is a removal, and a changed checkbox is a PATCH.
// Each call is its own, so one refusal does not cost the rest; the names
// that failed come back for one toast.
export async function applyCoHosts(id, initialLinks, coHosts) {
  const failed = [];
  const before = new Map(initialLinks.map((l) => [l.node_slug, l]));
  const after = new Set(coHosts.map((r) => r.slug));
  for (const l of initialLinks) {
    if (after.has(l.node_slug)) continue;
    try {
      await api(`events/${id}/links/${l.node_id}`, { method: 'DELETE' });
    } catch (e) {
      failed.push(`${l.node_name}: ${e.data?.error || e.message}`);
    }
  }
  for (const r of coHosts) {
    const prev = before.get(r.slug);
    try {
      if (!prev) {
        await api(`events/${id}/links`, { method: 'POST', body: { target: r.slug, can_edit: r.can_edit } });
      } else if ((prev.can_edit === true) !== r.can_edit) {
        await api(`events/${id}/links/${prev.node_id}`, { method: 'PATCH', body: { can_edit: r.can_edit } });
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
