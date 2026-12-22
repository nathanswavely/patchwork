/**
 * The web half of docs/adr/2026-12-06-a-short-domain-is-a-way-in.md: a
 * patch's links drawn as buttons, the editor that orders them, and the
 * link to the patch itself with its QR code. The helpers are run; the
 * components are read as source text, so the page has to be opened in a
 * browser as well.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { httpHref, linkHost, patchShareLink, qrModules, qrPath, moved, QR_QUIET, MAX_LINKS, MAX_LINK_LABEL } from '../lib/links.js';

function shipped(rel) {
  return readFileSync(resolve(__dirname, '..', rel), 'utf8')
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/^[ \t]*\/\/.*$/gm, '');
}

describe('an address that may be an href', () => {
  it('passes http and https through', () => {
    expect(httpHref('https://a.example/x')).toBe('https://a.example/x');
    expect(httpHref(' http://a.example ')).toBe('http://a.example');
  });
  it('gives a bare address https', () => {
    expect(httpHref('theselvage.example')).toBe('https://theselvage.example');
    expect(httpHref('localhost:8080/x')).toBe('https://localhost:8080/x');
  });
  it('refuses every other scheme', () => {
    for (const bad of ['javascript:alert(1)', 'JaVaScRiPt:alert(1)', 'data:text/html,x', 'mailto:a@b.example', 'vbscript:x']) {
      expect(httpHref(bad)).toBe('');
    }
    expect(httpHref('')).toBe('');
    expect(httpHref(null)).toBe('');
  });
  it('names a button with no label by its host', () => {
    expect(linkHost('https://www.theselvage.example/calendar')).toBe('theselvage.example');
    expect(linkHost('theselvage.example')).toBe('theselvage.example');
  });
});

describe('the link to hand out', () => {
  it('is the short one where the quilt has a short domain', () => {
    expect(patchShareLink('the-selvage', 'lncstr.pw', 'https://quilt.example')).toEqual({
      url: 'https://lncstr.pw/the-selvage', text: 'lncstr.pw/the-selvage', short: true,
    });
  });
  it("is the page's own address where it has none", () => {
    expect(patchShareLink('the-selvage', '', 'https://quilt.example')).toEqual({
      url: 'https://quilt.example/patches/the-selvage', text: 'quilt.example/patches/the-selvage', short: false,
    });
  });
});

describe('the QR code', () => {
  it('is a square grid with finder patterns in three corners', async () => {
    const rows = await qrModules('https://lncstr.pw/the-selvage');
    const n = rows.length;
    expect(n).toBeGreaterThanOrEqual(21);
    expect(rows.every((r) => r.length === n)).toBe(true);
    // A finder pattern's outer ring is dark along its whole top edge.
    for (let i = 0; i < 7; i++) {
      expect(rows[0][i]).toBe(true);
      expect(rows[0][n - 1 - i]).toBe(true);
      expect(rows[n - 1][i]).toBe(true);
    }
  });
  it('is drawn inside its quiet zone', () => {
    expect(qrPath([[true, false], [false, true]])).toBe(
      `M${QR_QUIET} ${QR_QUIET}h1v1h-1zM${QR_QUIET + 1} ${QR_QUIET + 1}h1v1h-1z`,
    );
  });
});

describe('reordering', () => {
  it('moves one place and leaves the ends alone', () => {
    const list = ['a', 'b', 'c'];
    expect(moved(list, 0, 1)).toEqual(['b', 'a', 'c']);
    expect(moved(list, 2, -1)).toEqual(['a', 'c', 'b']);
    expect(moved(list, 0, -1)).toBe(list);
    expect(moved(list, 2, 1)).toBe(list);
  });
});

describe('the patch page', () => {
  const glimpses = shipped('components/PatchProfileGlimpses.svelte');
  it('draws the website and the links as buttons, website first', () => {
    expect(glimpses).toContain('class="lt-btn lt-btn-secondary link-button"');
    const list = glimpses.match(/let patchLinks = \$derived\(([\s\S]*?)\n  \);/)[1];
    expect(list.indexOf('node?.website')).toBeLessThan(list.indexOf('node?.links'));
  });
  it('never gives an href an address that did not pass httpHref', () => {
    expect(glimpses).toContain('href: httpHref(node.website)');
    expect(glimpses).toContain('href: httpHref(l.url)');
    expect(glimpses).toContain('.filter((l) => l && l.href)');
    expect(glimpses).not.toContain('href={node.website}');
    expect(glimpses).not.toContain('href={link.url}');
  });
});

describe('Share', () => {
  const overflow = shipped('components/PatchOverflow.svelte');
  const share = shipped('components/ShareLink.svelte');
  const store = shipped('stores/quilt.svelte.js');
  it('is on every patch for every reader', () => {
    expect(overflow).toContain('{#if slug}');
    expect(overflow).toContain('<button class="lt-menu-item" onclick={() => { shareOpen = true; }}>Share</button>');
    expect(overflow).toContain("<ShareLink {slug} patchName={node?.name || ''} />");
  });
  it('reads the short domain from the instance and defaults to none', () => {
    expect(store).toContain("let instanceShortDomain = $state('');");
    expect(store).toContain("if (typeof data?.short_domain === 'string') instanceShortDomain = data.short_domain;");
    expect(share).toContain('patchShareLink(slug, getShortDomain(), window.location.origin)');
  });
  it('draws the code here, black on white, and only when asked', () => {
    expect(share).toContain('{#if showQr}');
    expect(share).toContain('<rect width={qrSize} height={qrSize} fill="#ffffff" />');
    expect(share).toContain('<path d={qrPath(qr)} fill="#000000" />');
    expect(share).not.toMatch(/https?:\/\/[^'"`\s]*qr/i);
  });
});

describe('the link editor', () => {
  const settings = shipped('pages/PatchSettingsInfo.svelte') + '\n' + shipped('components/PatchLinksEditor.svelte');
  it('saves the whole list in its order on every change', () => {
    expect(settings).toContain("await api(`nodes/${slug}`, { method: 'PATCH', body: { links: updatedLinks } });");
    expect(settings).toContain("return saveLinks(next, 'Saved');");
  });
  it('shows each link as the button the page draws, and tapping it opens it', () => {
    expect(settings).toContain('class="lt-btn lt-btn-secondary link-preview"');
    expect(settings).toContain('aria-label="Edit {link.label || linkHost(link.url)}"');
    expect(settings).toContain('onclick={() => startEditLink(i)}');
    expect(settings).toContain('{#if addingLink && editingLink === i}');
  });
  it('removes a link from inside its open form, after a confirm', () => {
    const form = settings.slice(settings.indexOf('{#snippet linkForm()}'), settings.indexOf('{/snippet}'));
    expect(form).toContain('{#if editingLink >= 0}');
    expect(form).toContain('onConfirm={() => removeLink(editingLink)}');
  });
  it('keeps reordering in its own mode, with moves named for a screen reader', () => {
    expect(settings).toContain("{reordering ? 'Done' : 'Reorder'}");
    expect(settings).toContain('{#if links.length > 1 && !addingLink}');
    expect(settings).toContain('aria-label="Move {link.label || linkHost(link.url)} up"');
    expect(settings).toContain('aria-label="Move {link.label || linkHost(link.url)} down"');
    const still = settings.match(/<span class="lt-btn lt-btn-secondary link-preview link-preview-still">/);
    expect(still).not.toBeNull();
  });
  it("stops at the server's limits", () => {
    expect(MAX_LINKS).toBe(20);
    expect(MAX_LINK_LABEL).toBe(60);
    expect(settings).toContain('{:else if !reordering && links.length < MAX_LINKS}');
    expect(settings).toContain('maxlength={MAX_LINK_LABEL}');
  });
  it('offers the link to the patch beside its links', () => {
    // Through ShareLinkSettings, which also holds the address it ends in.
    expect(settings).toContain('<ShareLinkSettings {slug} {node} />');
    expect(shipped('components/ShareLinkSettings.svelte'))
      .toContain("<ShareLink {slug} patchName={node?.name || ''} />");
  });
});

describe('the Share button', () => {
  const button = shipped('components/ShareButton.svelte');
  it('is on a patch cover beside the menu and on an event beside its calendar actions', () => {
    expect(shipped('components/PatchProfileHead.svelte')).toContain('<ShareButton {slug} name={node.name} cover />');
    expect(shipped('pages/EventDetail.svelte')).toContain('<ShareButton url="{window.location.origin}/events/{event.id}" name={event.title} />');
  });
  it('hands a phone the share sheet and everything else the dialog', () => {
    expect(button).toContain("window.matchMedia('(pointer: coarse)').matches");
    expect(button).toContain('await navigator.share({ title: name, url: target });');
    expect(button).toContain("if (err?.name !== 'AbortError') open = true;");
    expect(button).toContain('<ShareLink {slug} {url} patchName={name}');
  });
  it('shares a patch by the same link the menu does', () => {
    expect(button).toContain('patchShareLink(slug, getShortDomain(), window.location.origin).url');
  });
});
