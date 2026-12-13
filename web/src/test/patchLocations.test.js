import { describe, it, expect } from 'vitest';
import {
  nodeFromPayload, locationsOf, placedLocationsOf,
  mapPinsOf, locationName, locationsBody,
} from '../lib/patchLocations.js';

describe('patch locations', () => {
  it('rides the list on the node a page keeps', () => {
    const node = nodeFromPayload({ node: { slug: 'a' }, locations: [{ id: '', address: 'Prince St' }] });
    expect(node.slug).toBe('a');
    expect(locationsOf(node)).toHaveLength(1);
  });

  it('answers from the address and marker when a payload has no list', () => {
    expect(locationsOf({ address: ' Prince St ', latitude: 40, longitude: -76 })).toEqual([
      { id: '', label: '', address: 'Prince St', latitude: 40, longitude: -76 },
    ]);
    expect(locationsOf({ address: '', latitude: null, longitude: null })).toEqual([]);
    expect(locationsOf(null)).toEqual([]);
  });

  it('trusts an empty list over the old fields', () => {
    expect(locationsOf({ address: 'Prince St', locations: [] })).toEqual([]);
  });

  it('draws only what has a marker', () => {
    const node = { locations: [
      { id: '', address: 'a', latitude: 40, longitude: -76 },
      { id: 'x', address: 'b', latitude: null, longitude: null },
    ] };
    expect(placedLocationsOf(node)).toHaveLength(1);
  });

  it('names a location by its name, then its address', () => {
    expect(locationName({ label: ' Studio ', address: 'Ice Ave' })).toBe('Studio');
    expect(locationName({ label: '', address: 'Ice Ave' })).toBe('Ice Ave');
  });

  it('sends an id only for a row and never half a marker', () => {
    expect(locationsBody([
      { id: '', label: ' Gallery', address: 'Prince St ', latitude: 40, longitude: -76 },
      { id: 'x', label: '', address: 'Ice Ave', latitude: 40, longitude: null },
    ])).toEqual({ locations: [
      { label: 'Gallery', address: 'Prince St', latitude: 40, longitude: -76 },
      { id: 'x', label: '', address: 'Ice Ave', latitude: null, longitude: null },
    ] });
  });

  it('pins a patch at each placed location under its own id', () => {
    const pins = mapPinsOf([{ id: 'p', name: 'Gallery', locations: [
      { id: '', address: 'a', latitude: 40, longitude: -76 },
      { id: 'x', address: 'b', latitude: null, longitude: null },
      { id: 'y', address: 'c', latitude: 41, longitude: -77 },
    ] }, { id: 'q', latitude: 39, longitude: -75 }]);
    expect(pins.map((p) => [p.id, p.pin_key, p.latitude])).toEqual([
      ['p', 'p:0', 40], ['p', 'p:y', 41], ['q', 'q:0', 39],
    ]);
  });
});
