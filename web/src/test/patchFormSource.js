// PatchForm.svelte was split into its steps and a helper module. Tests that
// assert on the form's source read all of its parts, so an assertion still
// finds its text wherever it now lives.
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const parts = [
  'pages/PatchForm.svelte',
  'components/PatchFormAbout.svelte',
  'components/PatchFormGovernance.svelte',
  'lib/patchFormSeed.js',
];

export function patchFormSource() {
  return parts.map((p) => readFileSync(resolve(process.cwd(), 'src', p), 'utf8')).join('\n');
}
