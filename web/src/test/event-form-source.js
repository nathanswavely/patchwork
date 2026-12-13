// EventForm.svelte was split (moves only): its text now lives in the page and
// in the pieces it renders. The source-text tests that used to read the one
// file read all of them, so each assertion still proves the same thing.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

const FILES = [
  'pages/EventForm.svelte',
  'components/EventFormHeading.svelte',
  'components/EventReviewSubmitted.svelte',
  'components/EventHostingPatchField.svelte',
  'components/EventAudienceFields.svelte',
  'components/EventPlaceAndPageFields.svelte',
  'components/EventImageFields.svelte',
  'components/EventRepeatFields.svelte',
  'components/EventTimezoneField.svelte',
  'lib/eventCoHosts.js',
  'lib/eventFormPayload.js',
  'lib/eventFormRules.js',
];

export function eventFormSource() {
  return FILES.map((f) => readFileSync(join(__dirname, '..', f), 'utf8')).join('\n');
}
