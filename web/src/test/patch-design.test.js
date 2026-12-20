import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function shipped(path) {
  return readFileSync(resolve(__dirname, path), 'utf8')
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/^[ \t]*\/\/.*$/gm, '');
}

const head = shipped('../components/PatchProfileHead.svelte');
const overflow = shipped('../components/PatchOverflow.svelte');
const design = shipped('../components/PatchDesign.svelte');

// A patch's whole design can be opened from its profile's head: the cover
// shows the block as a band under a scrim and a name, never whole.

describe('the whole design opens from the profile head', () => {
  it('has an entry in the overflow, which every layout carries', () => {
    expect(overflow).toContain('>View design</button>');
    expect(head).toContain('onViewDesign={() => { designOpen = true; }}');
  });

  it('opens from the cover, except on the sheet', () => {
    // At rest a tap on the sheet that is not on a link or a button pulls
    // it up (DockedProfile's restTap). A button over the cover would take
    // that tap from the largest thing on the sheet.
    expect(head).toMatch(/\{#if layout !== 'sheet'\}\s*<button\s+type="button"\s+class="cover-open"/);
    expect(head).toMatch(/\.profile-head:not\(\.sheet\) \.cover-text \{\s*pointer-events: none;/);
  });

  it('one dialog, owned by the head, for both ways in', () => {
    expect(head.match(/<PatchDesign /g)).toHaveLength(1);
    expect(overflow).not.toContain('PatchDesign');
  });

  it('draws the tile the quilt draws, and offers the appearance room only to admins', () => {
    expect(design).toContain('<PatchTile patch={node}');
    expect(design).toMatch(/\{#if isAdmin && slug\}[\s\S]*Change appearance/);
  });
});
