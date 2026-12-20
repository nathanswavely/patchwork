// Small words the governance hub prints (GovernanceOverview).

// The leadership model as a label; an unknown one is shown as stored.
export function leadershipLabel(model) {
  const labels = { maintainer: 'Maintainer', meritocratic: 'Meritocratic', elected: 'Elected Council' };
  return labels[model] || model || 'Not set';
}

// A date as month and year ("Dec 2026"), or '' for none.
export function monthYear(iso) {
  if (!iso) return '';
  return new Date(iso).toLocaleDateString('en-US', { month: 'short', year: 'numeric' });
}
