/**
 * One line, in words, for an audit entry whose metadata says more than its
 * action does. Only claims for now: a claim can approve itself by email, DNS,
 * a website tag, a did:web handle or an intro's link, and "node.claim_approved"
 * alone could not tell an admin whether anybody had reviewed it.
 */

export const CLAIM_ACTIONS = [
  'node.claim_requested',
  'node.claim_approved',
  'node.claim_rejected',
  'node.claim_withdrawn',
  'node.owner_assigned',
  'node.claimed',
];

function claimMethod(meta) {
  const at = meta.email_domain ? ` at @${meta.email_domain}` : '';
  const on = meta.verification_domain ? ` on ${meta.verification_domain}` : '';
  switch (meta.method) {
    case 'email': return `Email${at}`;
    case 'intro': return `Intro link to @${meta.email_domain || meta.verification_domain || '?'}`;
    case 'dns': return `DNS record${on}`;
    case 'meta_tag': return `Website tag${on}`;
    case 'did': return `did:web handle${on}`;
    case 'admin': return 'Admin review';
    case 'assigned': return 'Assigned by an admin';
    default: return meta.method || '';
  }
}

const APPROVAL = {
  self_verified: 'verified by the claimant, no review',
  admin_review: 'approved by an admin',
  admin_assigned: 'assigned by an admin',
};

/** @returns {string} a summary, or '' when the entry has nothing to add. */
export function auditSummary(entry) {
  if (!CLAIM_ACTIONS.includes(entry?.action)) return '';
  let meta;
  try {
    meta = JSON.parse(entry.metadata || '{}');
  } catch {
    return '';
  }
  if (!meta || typeof meta !== 'object' || !meta.method) return '';
  const parts = [claimMethod(meta)];
  if (entry.action === 'node.claim_approved' && APPROVAL[meta.approval]) {
    parts.push(APPROVAL[meta.approval]);
  }
  return parts.filter(Boolean).join(' · ');
}

/**
 * The log's actions grouped by area, the part before the first dot, for the
 * filter: [{ area, total, actions: [{ action, count }] }].
 */
export function groupAuditActions(actions) {
  const groups = new Map();
  for (const a of actions) {
    const area = a.action.includes('.') ? a.action.slice(0, a.action.indexOf('.')) : a.action;
    if (!groups.has(area)) groups.set(area, { area, total: 0, actions: [] });
    const g = groups.get(area);
    g.total += a.count;
    g.actions.push(a);
  }
  return [...groups.values()].sort((x, y) => x.area.localeCompare(y.area));
}
