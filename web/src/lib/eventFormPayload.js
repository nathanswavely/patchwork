import { fromZonedInputValue, isPlaceZone } from './datetime.js';
import { aiField, aiAnswerMissing } from './aiUse.js';
import { admissionField } from './admission.js';
import { getAiDisclosure } from '../stores/quilt.svelte.js';

// Whether a typed zone names a place this browser can resolve (see isPlaceZone).
const isValidZone = isPlaceZone;

export function validateEventForm({ title, nodeId, startsAt, endsAt, seriesId, repeatRule, timezone, imported, imageUrl, aiUse, imageAi }) {
  if (!title.trim()) return 'Title is required';
  if (!nodeId) return 'Please select a patch';
  if (!startsAt) return 'Start date/time is required';
  if (seriesId && !repeatRule) return 'Choose how this event repeats, or use Stop repeating on the event page.';
  if (repeatRule && endsAt && endsAt <= startsAt) return 'A repeating event has to end after it starts.';
  if (repeatRule?.until && repeatRule.until < startsAt.slice(0, 10)) return 'The last date cannot be before the first.';
  if (timezone && !isValidZone(timezone))
    return 'Timezone must name a place, like America/New_York. A fixed-offset name like EST is an hour wrong for half the year.';
  if (!imported) {
    const missing = aiAnswerMissing(getAiDisclosure(), aiUse, ...(imageUrl.trim() ? [imageAi] : []));
    if (missing) return missing;
  }
  return '';
}

export function buildEventBody({ title, description, nodeId, location, startsAt, endsAt, timezone, patchTimezone, imageUrl, imageAlt, eventUrl, paidEvent, imported, visibility, aiUse, imageAi }) {
  return {
    title: title.trim(),
    description: description.trim() || undefined,
    node_id: nodeId,
    location: location.trim() || undefined,
    starts_at: fromZonedInputValue(startsAt, timezone),
    ends_at: fromZonedInputValue(endsAt, timezone),
    // Sent only when it differs from what the patch would supply, so an
    // ordinary event stays inheriting rather than freezing a copy.
    timezone: timezone && timezone !== patchTimezone ? timezone : undefined,
    image_url: imageUrl.trim(),
    image_alt: imageAlt.trim(),
    event_url: eventUrl.trim(),
    // Always sent: a key left out of a PATCH is a stored answer kept,
    // and unticking the box is the only way to take "paid" back.
    admission: imported ? undefined : admissionField(paidEvent),
    visibility,
    ai_use: imported ? undefined : aiField(getAiDisclosure(), aiUse),
    // No image, no answer about one: a removed image takes its answer with it.
    image_ai: imported ? undefined : aiField(getAiDisclosure(), imageUrl.trim() ? imageAi : null),
  };
}
