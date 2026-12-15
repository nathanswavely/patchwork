// PatchSettingsMembers.svelte was split into its sections. Tests that assert
// on the page's source read all of its parts, so an assertion still finds its
// text wherever it now lives.
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const SRC = join(dirname(fileURLToPath(import.meta.url)), '..');

const FILES = [
  'pages/PatchSettingsMembers.svelte',
  'components/PatchMembersVisibility.svelte',
  'components/PatchMembersPending.svelte',
  'components/PatchMembersInvites.svelte',
  'components/PatchMembersBanned.svelte',
];

export function patchSettingsMembersSource() {
  return FILES.map((f) => readFileSync(join(SRC, f), 'utf8')).join('\n');
}
