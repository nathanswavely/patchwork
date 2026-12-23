// SocialHome.svelte was split into the page shell plus its cards panel,
// card corner, empty states, mobile header and list helper. Tests that
// assert on the home surface's source read all of its parts, so an assertion
// still finds its text wherever it now lives.
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const SRC = join(dirname(fileURLToPath(import.meta.url)), '..');

// SocialHomeCardsPanel.svelte is last so tests slicing the last
// `@media (max-width: 768px)` block land on the cards panel's mobile rules.
const FILES = [
  'pages/SocialHome.svelte',
  'lib/socialHomeList.js',
  'components/SocialHomeMobileHeader.svelte',
  'components/SocialHomeCardCorner.svelte',
  'components/SocialHomeEmptyState.svelte',
  'components/SocialHomeCardsPanel.svelte',
];

export function socialHomeSource() {
  return FILES.map((f) => readFileSync(join(SRC, f), 'utf8')).join('\n');
}
