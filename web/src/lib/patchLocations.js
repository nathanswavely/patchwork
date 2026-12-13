// A patch's locations: one list of equals, each a name, an address and an
// optional marker (docs/adr/2026-12-12-no-location-is-the-main-one.md).
// This is the one place the list is read, so that a payload without it (an
// older quilt's patch, a snapshot of a remote one) still answers from the
// address and marker a patch has always carried.
import { hasMapLocation } from './mapLocation.js';

export const MAX_LOCATIONS = 10;
export const MAX_LOCATION_LABEL = 60;
export const MAX_LOCATION_ADDRESS = 200;

// GET /nodes/{slug} sends `locations` beside `node`, not on it. Every page
// that loads a patch keeps the node, so the list rides on it from here.
export function nodeFromPayload(data) {
  const node = data?.node || data;
  if (!node || !Array.isArray(data?.locations)) return node;
  return { ...node, locations: data.locations };
}

export function locationsOf(node) {
  if (!node) return [];
  if (Array.isArray(node.locations)) return node.locations;
  const address = (node.address || '').trim();
  const placed = hasMapLocation(node.latitude, node.longitude);
  if (!address && !placed) return [];
  return [{
    id: '',
    label: '',
    address,
    latitude: placed ? node.latitude : null,
    longitude: placed ? node.longitude : null,
  }];
}

export function isPlaced(location) {
  return hasMapLocation(location?.latitude, location?.longitude);
}

// The locations that have a marker, which is what a map draws.
export function placedLocationsOf(node) {
  return locationsOf(node).filter(isPlaced);
}

// One pin per marker a map draws: the patch itself, standing at that
// location. A pin keeps the patch's id, so whatever is keyed by patch (the
// card, the preview, the in-view lens) answers for every one of its pins,
// and `pin_key` tells two pins of one patch apart.
export function mapPinsOf(nodes) {
  const pins = [];
  for (const node of nodes || []) {
    placedLocationsOf(node).forEach((location, i) => {
      pins.push({
        ...node,
        latitude: location.latitude,
        longitude: location.longitude,
        pin_key: `${node.id}:${location.id || i}`,
      });
    });
  }
  return pins;
}

// What a location is called where there is room for one line: its name,
// or its address when nobody named it.
export function locationName(location) {
  return (location?.label || '').trim() || (location?.address || '').trim();
}

// The list as PUT /nodes/{slug}/locations takes it.
export function locationsBody(list) {
  return {
    locations: list.map((l) => ({
      ...(l.id ? { id: l.id } : {}),
      label: (l.label || '').trim(),
      address: (l.address || '').trim(),
      latitude: isPlaced(l) ? l.latitude : null,
      longitude: isPlaced(l) ? l.longitude : null,
    })),
  };
}
