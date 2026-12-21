import { describe, it, expect, beforeEach } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import {
  isWalkthroughSeen, markWalkthroughSeen, pickTiles, placeCard,
} from '../lib/quiltWalkthrough.svelte.js';

const source = (rel) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');
const rect = (left, top, width, height) =>
  ({ left, top, width, height, right: left + width, bottom: top + height });
const box = rect(0, 0, 400, 800);

describe('quilt walkthrough: shown once', () => {
  beforeEach(() => localStorage.clear());

  it('has not been seen by default, and is once marked', () => {
    expect(isWalkthroughSeen()).toBe(false);
    markWalkthroughSeen();
    expect(isWalkthroughSeen()).toBe(true);
  });
});

describe('quilt walkthrough: which patches it points at', () => {
  it('takes the biggest pair that sits square together', () => {
    // The biggest tile has only a small, offset neighbour; the two beside
    // it line up, and a hole around them holds nothing else.
    const big = rect(20, 20, 200, 200);
    const offset = rect(222, 150, 60, 60);
    const a = rect(20, 300, 150, 150);
    const b = rect(172, 300, 150, 150);
    const picked = pickTiles([big, offset, a, b], box);
    expect(picked.pair).toEqual({ left: 20, top: 300, right: 322, bottom: 450 });
    expect([a, b]).toContain(picked.first);
  });

  it('points first at the bigger of the two', () => {
    const a = rect(50, 100, 100, 100);
    const b = rect(152, 100, 120, 100);
    expect(pickTiles([a, b], box).first).toBe(b);
  });

  it('passes over a tile that runs off the screen', () => {
    const cut = rect(300, 100, 300, 300);
    const a = rect(50, 100, 100, 100);
    const b = rect(152, 100, 90, 90);
    expect(pickTiles([cut, a, b], box).first).toBe(a);
  });

  it('shows nothing when there are not two patches side by side', () => {
    expect(pickTiles([], box)).toBeNull();
    expect(pickTiles([rect(50, 100, 100, 100)], box)).toBeNull();
    expect(pickTiles([rect(50, 100, 100, 100), rect(50, 500, 100, 100)], box)).toBeNull();
  });
});

describe('quilt walkthrough: where the card goes', () => {
  const view = { width: 400, height: 800 };
  const card = { width: 320, height: 150 };

  it('sits under the hole when there is room', () => {
    expect(placeCard(rect(50, 100, 180, 180), card, view).top).toBe(292);
  });

  it('sits over it when there is not', () => {
    expect(placeCard(rect(100, 700, 180, 40), card, view).top).toBe(538);
  });

  it('never leaves the screen', () => {
    const at = placeCard(rect(300, 100, 95, 95), card, view);
    expect(at.left).toBe(68);
    expect(placeCard(rect(0, 0, 400, 800), card, view).top).toBe(638);
  });
});

describe('quilt walkthrough: wiring', () => {
  const comp = source('components/QuiltWalkthrough.svelte');

  it('is mounted in the shell and shows on the quilt only', () => {
    expect(source('components/SocialShell.svelte')).toMatch(/<QuiltWalkthrough\s+\{routeName\}\s*\/>/);
    expect(comp).toContain("routeName === 'home' || routeName === 'homeMy'");
  });

  it('adds nothing to the quilt canvas, which reads no walkthrough', () => {
    expect(source('components/QuiltCanvas.svelte')).not.toMatch(/[Ww]alkthrough/);
  });

  it('can be skipped from every card and by Escape', () => {
    expect(comp).toContain('>Skip</button>');
    expect(comp).toContain("e.key === 'Escape'");
    expect(comp).toContain('<div class="walk" onclick={close}');
  });

  it('can be seen again from the quilt on a phone and on a wide screen', () => {
    expect(source('components/ShellSheets.svelte')).toContain('onclick={showWalkthrough}>How the quilt works</button>');
    expect(source('components/LabelFooter.svelte')).toContain('onclick={showWalkthrough}>How the quilt works</button>');
  });
});
