import { describe, it, expect } from 'vitest';
import { fitLogo, LOGO_ACCEPT } from '../lib/logo.js';
import { isValidDraft, maxLogoSpan, placeLogoSquare, logoSquareBox } from '../lib/draftGeometry.js';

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

describe('a logo square in a drafted block', () => {
  it('spans at most half the grid, so never more than a quarter of the block', () => {
    expect(maxLogoSpan(1)).toBe(0);
    expect(maxLogoSpan(4)).toBe(2);
    expect(isValidDraft({ grid: 4, logo: { col: 2, row: 0, span: 2 } })).toBe(true);
    expect(isValidDraft({ grid: 3, logo: { col: 0, row: 0, span: 2 } })).toBe(false);
    expect(isValidDraft({ grid: 1, logo: { col: 0, row: 0, span: 1 } })).toBe(false);
  });
  it('stays on the grid', () => {
    expect(isValidDraft({ grid: 4, logo: { col: 3, row: 0, span: 2 } })).toBe(false);
    expect(placeLogoSquare(4, 3, 3, 2)).toEqual({ col: 2, row: 2, span: 2 });
    expect(placeLogoSquare(6, 0, 5, 9)).toEqual({ col: 0, row: 3, span: 3 });
  });
  it('has no place on a one-cell block', () => {
    expect(placeLogoSquare(1, 0, 0, 1)).toBeNull();
  });
  it('is placed as a share of the block', () => {
    expect(logoSquareBox({ grid: 4, logo: { col: 2, row: 1, span: 2 } })).toEqual({ x: 0.5, y: 0.25, side: 0.5 });
    expect(logoSquareBox({ grid: 4 })).toBeNull();
  });
});
