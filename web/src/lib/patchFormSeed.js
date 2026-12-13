import { MOTIFS } from './patchIcons.js';
import { PALETTE_KEYS, paletteForPatch } from './quiltTheme.js';
import { BLOCKS, getBlockIndex, getRotation } from './quiltBlocks.js';
import { isPlaceZone } from './datetime.js';
import { aiField } from './aiUse.js';

export function seedTile(mode, initial) {
  const blank = { grid: 3, seams: [], colors: {} };
  if (mode !== 'setup' || !initial) {
    return {
      mode: 'preset',
      palette: PALETTE_KEYS[Math.floor(Math.random() * PALETTE_KEYS.length)],
      block: BLOCKS[Math.floor(Math.random() * BLOCKS.length)].key,
      draftBlock: blank,
      bundle: [],
      rotation: [0, 90, 180, 270][Math.floor(Math.random() * 4)],
      icon: '',
    };
  }
  const ap = initial.appearance || null;
  // raw: see PatchSettingsAppearance — a fabric picker shows real fabric,
  // whatever register the viewer reads the quilt in (docs/adr/112).
  const pal = paletteForPatch(initial.id, ap, { raw: true });
  const drafted = !!ap?.block && typeof ap.block === 'object';
  return {
    mode: drafted ? 'draft' : 'preset',
    palette: pal.paletteKey || PALETTE_KEYS[0],
    block: drafted ? BLOCKS[0].key : BLOCKS[getBlockIndex(initial.id, ap)].key,
    draftBlock: drafted ? JSON.parse(JSON.stringify({ ...blank, ...ap.block })) : blank,
    bundle: drafted ? (Array.isArray(ap.bundle) && ap.bundle.length ? [...ap.bundle] : [...pal.slots]) : [],
    rotation: getRotation(initial.id, ap),
    icon: ap?.icon && MOTIFS[ap.icon] ? ap.icon : '',
  };
}

export function detectDeviceZone() {
  try {
    const z = Intl.DateTimeFormat().resolvedOptions().timeZone || '';
    return isPlaceZone(z) ? z : '';
  } catch {
    return '';
  }
}

export function zoneName(tz) {
  return tz.replace(/_/g, ' ');
}

// The body of each request the form sends, written once. `f` is the form's
// fields as they stood at submit.
export function setupPatchBody(f, appearance) {
  const { name, description, address, website, latitude, longitude, placed, visibility, tags, suggestTags, nonprofit, aiDisclosure, aiUse, aiWork } = f;
  return {
    name: name.trim(),
    description: description.trim() || undefined,
    address: address.trim() || undefined,
    website: website.trim() || undefined,
    latitude: placed ? latitude : undefined,
    longitude: placed ? longitude : undefined,
    visibility,
    appearance,
    tags: tags.length > 0 ? tags : undefined,
    suggest_tags: suggestTags.length > 0 ? suggestTags : undefined,
    nonprofit,
    ai_use: aiField(aiDisclosure, aiUse),
    ai_work: aiWork,
  };
}

export function createPatchBody(f, appearance) {
  const { name, description, address, website, latitude, longitude, placed, visibility, tags, suggestTags, nonprofit, aiDisclosure, aiUse, aiWork, membershipPolicy, template, chosenZone } = f;
  return {
    name: name.trim(),
    description: description.trim() || undefined,
    address: address.trim() || undefined,
    website: website.trim() || undefined,
    latitude: placed ? latitude : undefined,
    longitude: placed ? longitude : undefined,
    visibility,
    membership_policy: membershipPolicy,
    template,
    timezone: chosenZone || undefined,
    appearance,
    tags: tags.length > 0 ? tags : undefined,
    suggest_tags: suggestTags.length > 0 ? suggestTags : undefined,
    nonprofit: nonprofit || undefined,
    ai_use: aiField(aiDisclosure, aiUse),
    ai_work: aiWork,
  };
}

export function pointerReleased() {
  return new Promise((resolve) => {
    const done = () => {
      window.removeEventListener('pointerup', done);
      window.removeEventListener('pointercancel', done);
      setTimeout(resolve, 0);
    };
    window.addEventListener('pointerup', done);
    window.addEventListener('pointercancel', done);
  });
}
