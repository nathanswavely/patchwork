import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { keyboardIsOpen, takesTyping } from '../lib/keyboard.js';

// On a phone the keyboard covers the page without resizing it, and iOS
// Safari carries a fixed bottom bar up the screen when the page scrolls
// under it. The tab bar hides while somebody is typing.

describe('keyboardIsOpen', () => {
  const phone = { layoutHeight: 760, scale: 1 };

  it('is open when a field has focus and the visible page lost a keyboard of height', () => {
    expect(keyboardIsOpen({ ...phone, visualHeight: 420, editing: true })).toBe(true);
  });

  it('is closed with no field focused, whatever the heights say', () => {
    expect(keyboardIsOpen({ ...phone, visualHeight: 420, editing: false })).toBe(false);
  });

  it('is closed when only the address bar moved', () => {
    expect(keyboardIsOpen({ ...phone, visualHeight: 700, editing: true })).toBe(false);
  });

  it('is closed for a pinch zoom, which shrinks the visual viewport too', () => {
    expect(keyboardIsOpen({ ...phone, visualHeight: 380, scale: 2, editing: true })).toBe(false);
  });
});

describe('takesTyping', () => {
  const el = (tagName, type) => ({ tagName, getAttribute: () => type ?? null });

  it('counts text fields and textareas', () => {
    expect(takesTyping(el('INPUT'))).toBe(true);
    expect(takesTyping(el('INPUT', 'url'))).toBe(true);
    expect(takesTyping(el('TEXTAREA'))).toBe(true);
    expect(takesTyping({ tagName: 'DIV', isContentEditable: true })).toBe(true);
  });

  it('does not count a checkbox, a button or nothing', () => {
    expect(takesTyping(el('INPUT', 'checkbox'))).toBe(false);
    expect(takesTyping(el('BUTTON'))).toBe(false);
    expect(takesTyping(null)).toBe(false);
  });
});

describe('the tab bar', () => {
  const rail = readFileSync(resolve(process.cwd(), 'src/components/ShellRail.svelte'), 'utf8');

  it('watches for the keyboard and hides while it is up', () => {
    expect(rail).toMatch(/watchKeyboard\(\)/);
    expect(rail).toMatch(/html\[data-keyboard='open'\]\) \.sidebar-rail/);
  });
});
