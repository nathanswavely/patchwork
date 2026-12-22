// GovernanceOverview.svelte was split into the overview plus its council and
// successor sections. Tests that assert on the hub's source read all of its
// parts, so an assertion still finds its text wherever it now lives.
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const SRC = join(dirname(fileURLToPath(import.meta.url)), '..');

const FILES = [
  'components/GovernanceOverview.svelte',
  'components/GovernanceCouncil.svelte',
  'components/GovernanceSuccessor.svelte',
];

export function governanceOverviewSource() {
  return FILES.map((f) => readFileSync(join(SRC, f), 'utf8')).join('\n');
}
