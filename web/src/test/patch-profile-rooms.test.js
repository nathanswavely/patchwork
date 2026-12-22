/**
 * The patch profile's glimpses of the rooms added since docs/adr/042: the
 * noticeboard and "Lend a hand". One glimpse per room, the heading the
 * door, and what waits on the viewer beside the heading it belongs to.
 *
 * There is no Svelte render library in this project, so the wiring is
 * asserted against the source text; the pages were read in a browser.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const source = (rel) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('the profile glimpses the noticeboard and Lend a hand', () => {
  const profile = source('components/PatchProfileGlimpses.svelte');
  const notices = source('components/PatchGlimpseNotices.svelte');
  const help = source('components/PatchGlimpseHelp.svelte');

  it('mounts both between Events and Members, in one order for every viewer', () => {
    const at = (text) => profile.indexOf(text);
    expect(at('{#if showEvents}')).toBeLessThan(at('<PatchGlimpseNotices'));
    expect(at('<PatchGlimpseNotices')).toBeLessThan(at('<PatchGlimpseHelp'));
    expect(at('<PatchGlimpseHelp')).toBeLessThan(at('<PatchGlimpseMembers'));
    expect(at('<PatchGlimpseMembers')).toBeLessThan(at('{#if showGovernance}'));
  });

  it('asks for a room only on behalf of somebody in it', () => {
    const gate = "let inRoom = $derived(!isUnclaimed && (membershipRole === 'member' || membershipRole === 'admin'));";
    expect(notices).toContain(gate);
    expect(help).toContain(gate);
    expect(notices).toContain('if (slug && active && inRoom) load(slug);');
    expect(help).toContain('if (slug && active && inRoom) load(slug, takesRequests);');
  });

  it('leaves out a notice whose text a block withheld, and offers New notice only to who may post', () => {
    expect(notices).toContain('.filter((n) => !n.hidden_by_block)');
    expect(notices).toContain("action={mayPost ? { label: 'New notice', href: `/patches/${slug}/noticeboard/new` } : null}");
  });

  it('draws no Lend a hand section where there is nothing to say', () => {
    expect(help).toContain('{#if inRoom && volunteering && (takesVolunteers || theirs.length > 0 || toReview > 0)}');
  });

  it('counts the requests a coordinator has not reviewed, and reads a member their own', () => {
    expect(help).toContain('api(`nodes/${asked}/help/requests?state=received&limit=2`)');
    expect(help).toContain('if (asks || data.mine.length > 0) readTheirs(asked);');
    expect(help).toContain("if (toReview > 0) return { label: `${toReview} asking for a hand`, href: `${base}/requests`, waiting: true };");
  });

  it('shows a coordinator who is waiting, and everybody else their own standing', () => {
    expect(help).toContain('if (!data.viewer.coordinates) return;');
    expect(help).toContain("if (waiting > 0) return { label: `${waiting} asking to volunteer`, href: `${base}/volunteers`, waiting: true };");
    expect(help).toContain("if (takesVolunteers && mine.length === 0) return { label: 'Sign up', href: `${base}/volunteer` };");
  });

  it('says beside Members how many are asking to join, to the admins who answer', () => {
    const members = source('components/PatchGlimpseMembers.svelte');
    expect(members).toContain("(membershipRole === 'admin' && !isUnclaimed ? api(`nodes/${slug}/members?status=pending&limit=1`) : Promise.resolve({}))");
    expect(members).toContain('joinAsks = pendingData?.member_count ?? 0;');
    expect(members).toMatch(/\{#if joinAsks > 0\}\s*<a class="section-action waiting"[^>]*>\{joinAsks\} asking to join<\/a>/);
  });

  it('sums what is waiting in one line at the head of the sections, from what the rooms reported', () => {
    expect(profile).toContain('<PatchWaiting {slug} {helpRequests} {helpAsks} {joinAsks} {votesOwed} />');
    expect(profile.indexOf('<PatchWaiting')).toBeLessThan(profile.indexOf('showAbout}'));
    expect(source('components/PatchWaiting.svelte')).toContain('{#if parts.length > 0}');
  });

  it('says beside Governance how many votes the viewer owes', () => {
    expect(profile).toContain('votesOwed = proposalData.awaiting_your_vote ?? 0;');
    expect(profile).toMatch(/\{#if votesOwed > 0\}\s*<a class="section-action waiting"[^>]*>\{votesOwed\} to vote on<\/a>/);
  });
});
