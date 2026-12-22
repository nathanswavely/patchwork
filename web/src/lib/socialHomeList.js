import { textMatches } from './textMatch.js';

export function remoteHost(source) {
  return source.replace(/^https?:\/\//, '');
}

// Remote follows join the cards list from their stored snapshots,
// marked by source; the canvas refreshes those snapshots on
// successful live fetches.
export function remoteFollowToPatch(f) {
  return {
    id: f.node_ap_id,
    slug: f.node_slug,
    name: f.node_name || f.node_slug,
    description: f.snapshot?.description || '',
    tags: f.snapshot?.tags || [],
    icon: f.snapshot?.icon || '',
    appearance: f.snapshot?.appearance || null,
    member_count: f.snapshot?.member_count || 0,
    event_count: f.snapshot?.event_count || 0,
    is_unclaimed: !!f.snapshot?.is_unclaimed,
    // Carried so a followed remote patch still reaches the map, which
    // now reads this same list rather than loading its own.
    latitude: f.snapshot?.latitude ?? null,
    longitude: f.snapshot?.longitude ?? null,
    _source: f.quilt_url,
  };
}

// Narrowed by the filter (docs/adr/022): tags OR together, the search chip
// matches name or description.
export function filterPatches(list, tags, query) {
  let out = list;
  if (tags.length > 0) {
    out = out.filter((p) => (p.tags || []).some((t) => tags.includes(t)));
  }
  if (query.trim()) {
    out = out.filter((p) =>
      textMatches(p.name, query) || textMatches(p.description, query)
    );
  }
  return out;
}
