/**
 * "Propose this" on a notice carries an id and nothing else.
 *
 * A notice is members-only and a proposal follows the patch's governance
 * record setting, so the words must never ride in an address, and the form
 * stores no link back. No Svelte render library here, so this reads source.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('NoticeDetail: Propose this', () => {
  const src = source('pages/NoticeDetail.svelte');

  it('passes only the notice id in the query string', () => {
    expect(src).toMatch(/governance\/new\?from_notice=\$\{encodeURIComponent\(noticeId\)\}/);
    expect(src).not.toMatch(/from_notice=[^`'"]*(notice\.title|notice\.body)/);
    expect(src).not.toMatch(/governance\/new\?[^`'"]*(title|body)=/);
  });

  it('is offered by the proposal form\'s own rule, and not on a notice hidden by a block', () => {
    expect(src).toMatch(/canPropose = \$derived\(membershipRole === 'member' \|\| membershipRole === 'admin'\)/);
    // And only to the notice's author: the server's may_edit is author-only.
    const shown = src.indexOf('{#if canPropose && mayEdit}');
    expect(shown).toBeGreaterThan(src.indexOf('{:else}\n    <article class="notice">'));
  });
});

describe('ProposalForm: started from a notice', () => {
  const src = source('pages/ProposalForm.svelte');

  const lib = source('lib/proposalPrefill.js');

  it('fetches the notice by id and checks it belongs to this patch', () => {
    expect(src).toMatch(/getQuery\(\)\.get\('from_notice'\)/);
    expect(lib).toMatch(/api\(`notices\/\$\{encodeURIComponent\(asked\)\}`\)/);
    expect(lib).toMatch(/data\.node_slug !== slug/);
  });

  it('prefills only from the viewer\'s own notice', () => {
    expect(lib).toMatch(/if \(data\.may_edit !== true\) return null;/);
  });

  it('never reads a title or body from the query string', () => {
    expect(src).not.toMatch(/getQuery\(\)\.get\('(title|body)'\)/);
  });

  it('prefills only an untouched form, and sends no link to the proposals API', () => {
    expect(src).toMatch(/if \(title\.trim\(\) \|\| body\.trim\(\)\) return;/);
    const payload = src.slice(src.indexOf('const payload = {'), src.indexOf('nodes/${slug}/proposals`, {'));
    expect(payload).not.toMatch(/notice/i);
  });

  it('says what a notice and a proposal do not share, while the prefill is in effect', () => {
    expect(src).toContain('Started from a notice. The notice stays on the noticeboard for members; a proposal may be readable more widely.');
  });

  it('asks what happens next in the description', () => {
    expect(src).toContain('placeholder="What you are proposing, why, and what happens if it passes. Use **bold**, *italic*, and - lists."');
  });
});

describe('ProposalList: feed link', () => {
  const src = source('pages/ProposalList.svelte');
  it('is decided from the patch itself, never from what the list says the viewer may read', () => {
    expect(src).toMatch(/patch\.value\.node\?\.public_governance_record === 'everyone'/);
    expect(src).toMatch(/patch\.value\.node\?\.visibility === 'public'/);
    expect(src).toMatch(/patch\.value\.node\?\.status === 'active'/);
    expect(src).not.toMatch(/recordPublic/);
    expect(src).not.toMatch(/data\.public_governance_record/);
  });
  it('links the full address with its own words', () => {
    expect(src).toContain('{location.origin}/api/v1/nodes/{slug}/proposals.rss');
    expect(src).toContain('Proposals feed (RSS)');
  });
});

describe('ProposalForm: a hidden notice quotes nothing', () => {
  it('skips a notice hidden by a block and follows the id, not the first read', () => {
    const src = source('pages/ProposalForm.svelte');
    expect(source('lib/proposalPrefill.js')).toMatch(/data\.notice\.hidden_by_block/);
    expect(src).toMatch(/let noticeId = \$derived\(getQuery\(\)/);
  });
});

describe('Patch settings: the record setting names the feed', () => {
  it('says opening the record also opens a feed that cannot be recalled', () => {
    const src = source('components/PatchMembersVisibility.svelte');
    expect(src).toContain('follow the proposals in a feed; copies others have already fetched stay with them if you close it later');
  });
});
