import { describe, it, expect } from 'vitest';
import { fitLogo, logoPrintHex, logoPrintURL, logoPrintBox, LOGO_ACCEPT } from '../lib/logo.js';

describe('a logo before it is sent', () => {
  it('fits a wide image whole into the square, centred', () => {
    expect(fitLogo(1000, 500)).toEqual({ dx: 0, dy: 64, dw: 256, dh: 128 });
  });
  it('fits a tall image whole into the square, centred', () => {
    expect(fitLogo(300, 1200)).toEqual({ dx: 96, dy: 0, dw: 64, dh: 256 });
  });
  it('has no place for an image with no size', () => {
    expect(fitLogo(0, 10)).toBeNull();
  });
  it('is never an SVG', () => {
    expect(LOGO_ACCEPT).not.toContain('image/svg+xml');
  });
});

describe('the colour a print wears', () => {
  const slots = ['#D90A5A', '#9fc3dc'];
  it('is white or black by name', () => {
    expect(logoPrintHex('white', slots)).toBe('ffffff');
    expect(logoPrintHex('black', slots)).toBe('1b1b1b');
  });
  it('is one of the patch\'s own fabrics by slot', () => {
    expect(logoPrintHex('0', slots)).toBe('d90a5a');
    expect(logoPrintHex('1', slots)).toBe('9fc3dc');
  });
  it('falls back to white for a slot the bundle no longer has', () => {
    expect(logoPrintHex('4', slots)).toBe('ffffff');
    expect(logoPrintHex('1', ['#fff', 'oklch(0.5 0.1 20)'])).toBe('ffffff');
  });
  it('goes in the print\'s address', () => {
    expect(logoPrintURL({ url: '/api/v1/nodes/a/logo?v=abc', print: '1' }, slots))
      .toBe('/api/v1/nodes/a/logo?v=abc&print=9fc3dc');
    expect(logoPrintURL(null, slots)).toBe('');
  });
});

describe('a print on a tile', () => {
  it('takes the middle third', () => {
    expect(logoPrintBox(120, 1, false)).toEqual({ x: 40, y: 40, side: 40 });
  });
  it('moves up to leave room for a name badge', () => {
    expect(logoPrintBox(120, 1, true)).toEqual({ x: 40, y: 28, side: 40 });
  });
  it('is not drawn where it would be under 20 pixels on screen', () => {
    expect(logoPrintBox(57, 1, false)).toBeNull();
    expect(logoPrintBox(57, 2, false)).not.toBeNull();
  });
});
