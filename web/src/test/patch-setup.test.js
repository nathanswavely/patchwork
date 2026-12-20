/**
 * docs/adr/039 — unclaimed patches carry no governance; claims complete
 * through setup.
 *
 * There is no Svelte render library in this project (see router.test.js
 * and scope-routing.test.js for the established pattern), so component
 * wiring is asserted against source text alongside functional tests of
 * the pure/router pieces that can run standalone.
 */
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { patchFormSource } from './patchFormSource.js';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

let routerModule;

describe('the /patches/:slug/setup route resolves correctly', () => {
  beforeEach(async () => {
    vi.resetModules();
    delete window.location;
    window.location = new URL('http://localhost/');
    window.location.pathname = '/';
    window.location.search = '';
    window.history.pushState = vi.fn();
    window.history.replaceState = vi.fn();
    routerModule = await import('../stores/router.svelte.js');
  });

  it('matches ahead of the bare patch profile and the claim route', () => {
    routerModule.addRoute('/patches/new', 'patchNew');
    routerModule.addRoute('/patches/:slug/claim', 'claimPatch');
    routerModule.addRoute('/patches/:slug/setup', 'patchSetup');
    routerModule.addRoute('/patches/:slug', 'patchProfile');

    routerModule.navigate('/patches/the-selvage/setup');
    const match = routerModule.matchRoute();
    expect(match.name).toBe('patchSetup');
    expect(match.params.slug).toBe('the-selvage');
  });

  it('leaves the claim route and bare profile alone', () => {
    routerModule.addRoute('/patches/:slug/claim', 'claimPatch');
    routerModule.addRoute('/patches/:slug/setup', 'patchSetup');
    routerModule.addRoute('/patches/:slug', 'patchProfile');

    routerModule.navigate('/patches/the-selvage/claim');
    expect(routerModule.matchRoute().name).toBe('claimPatch');

    routerModule.navigate('/patches/the-selvage');
    expect(routerModule.matchRoute().name).toBe('patchProfile');
  });
});

describe('App wires the setup route and guards it', () => {
  const src = source('App.svelte');

  it('registers the route and imports the page', () => {
    expect(source('lib/appRoutes.js')).toContain("addRoute('/patches/:slug/setup', 'patchSetup')");
    expect(src).toContain("import PatchSetup from './pages/PatchSetup.svelte'");
    expect(src).toMatch(/routeName === 'patchSetup'[\s\S]{0,40}<PatchSetup slug={routeParams\.slug} \/>/);
  });

  it('requires auth, same as the claim page', () => {
    const authRequired = src.match(/let authRequired = \$derived\(([\s\S]*?)\);/);
    expect(authRequired, 'authRequired block not found').toBeTruthy();
    expect(authRequired[1]).toContain('claimPatch');
    expect(authRequired[1]).toContain('patchSetup');
  });

  it('is exempt from the zero-memberships onboarding redirect', () => {
    // Assert the exemption, not the whole literal: the list grows as new
    // routes a fresh account can deliberately reach are added (docs/adr/075
    // added 'discover'), and pinning every member made an unrelated change
    // fail here.
    const exempt = src.match(/if \(!\[([^\]]*)\]\.includes\(routeName\)/);
    expect(exempt, 'onboarding-redirect exempt list not found').toBeTruthy();
    expect(exempt[1]).toContain("'patchSetup'");
  });

  it('gives claimPatch its own workspace tab id, not governance', () => {
    // Folding claimPatch into 'governance' would make PatchShell's
    // unclaimed-governance redirect (below) bounce the claim page itself.
    expect(src).toMatch(/if \(name === 'claimPatch'\) return 'claim';/);
  });
});

describe('PatchShell redirects unclaimed patches off any governance route', () => {
  it('never lets an unclaimed patch render a governance-tagged route', () => {
    const src = source('components/PatchShell.svelte');
    expect(src).toMatch(/isUnclaimed && activeTab === 'governance'/);
    expect(src).toMatch(/navigate\(`\$\{basePath\}\/events`\)/);
  });
});

describe('GovernanceList bounces unclaimed patches instead of showing an empty list', () => {
  it('redirects before loading docs', () => {
    const src = source('pages/GovernanceList.svelte');
    expect(src).toMatch(/if \(slug && isUnclaimed\)[\s\S]*?navigate\(`\/patches\/\$\{slug\}\/events`\)/);
  });
});

describe('PatchProfile treats unclaimed governance/lining as absent, not empty', () => {
  const src = ['components/PatchProfileHead.svelte', 'components/PatchProfileGlimpses.svelte', 'components/PatchGlimpseMembers.svelte'].map(source).join('\n');

  // The page became one glimpse per room (docs/adr/042); absence is now
  // expressed by the glimpse's visibility derivation rather than by an
  // {#if} per section, but the rule is unchanged.
  it('never fetches proposals, charters, or members for an unclaimed patch', () => {
    // `wantGovernance` is the glimpses' own gate since docs/adr/094 split
    // the fetches out of the page, and it is `canSeeGovernance`, which
    // leads with !isUnclaimed (asserted below). Both governance fetches
    // pass through it, and members has its own ternary.
    expect(src).toMatch(/wantGovernance \? api\(`nodes\/\$\{slug\}\/proposals/);
    expect(src).toMatch(/wantGovernance \? api\(`nodes\/\$\{slug\}\/governance`\)/);
    expect(src).toMatch(/loadActivity\(gov, lining\)/);
    expect(src).toMatch(/isUnclaimed \? Promise\.resolve\(\{ items: \[\] \}\) : api\(`nodes\/\$\{slug\}\/members/);
  });

  it('gates the governance and members glimpses, and the amended-lining badge, on claim state', () => {
    expect(src).toMatch(/\{#if !isUnclaimed && liningStatus === 'diverged'\}/);
    expect(src).toMatch(/canSeeGovernance = \$derived\(\s*!isUnclaimed/);
    expect(src).toMatch(/showGovernance = \$derived\(\s*canSeeGovernance/);
    expect(src).toMatch(/showMembers = \$derived\(!isUnclaimed/);
  });
});

describe('PatchForm opens ordinary creation on a fork (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar)', () => {
  const src = patchFormSource();

  it('starts unanswered in create mode and pre-answered in setup mode', () => {
    // Answered by entering the steps, so going back from the first step
    // returns to the question.
    expect(src).toMatch(/let readyToCreate = \$derived\(mode === 'setup' \|\| getQuery\(\)\.has\('step'\)\)/);
  });

  it('asks the question before any field, gated on create mode and an unanswered fork', () => {
    expect(src).toMatch(/\{#if mode === 'create' && !readyToCreate\}/);
    expect(src).toContain('<h1>Add a patch</h1>');
    expect(src).toContain('Is this your patch to run?');
  });

  it('shows two equal-weight cards with the decided copy', () => {
    const forkBlock = src.match(/\{#if mode === 'create' && !readyToCreate\}([\s\S]*?)\{:else\}/);
    expect(forkBlock, 'fork block not found').toBeTruthy();
    const [, block] = forkBlock;
    expect(block).toContain('I run this patch');
    expect(block).toContain("You become its admin. Members, events and settings are yours from the start.");
    expect(block).toContain('Someone else runs it');
    expect(block).toContain("It joins the quilt as an unclaimed patch. The people who run it can claim it later, and you can add its events once it's approved.");
    // Both are real buttons, so they're tab-reachable and enter-activatable
    // without any extra keyboard plumbing.
    expect(block.match(/<button type="button" class="fork-card"/g)?.length).toBe(2);
  });

  it('choosing "I run this patch" reveals the form; choosing the other card leaves for /submit', () => {
    expect(src).toMatch(/onclick=\{\(\) => go\(1\)\}/);
    expect(src).toMatch(/onclick=\{\(\) => navigate\('\/submit'\)\}/);
  });

  it('keeps a small step-back link under the revealed form heading, not the old muted sentence', () => {
    expect(src).not.toContain("Creating a patch makes you its admin. Know a group that isn't yours to run?");
    expect(src).toContain('Not yours to run?');
    expect(src).toContain('Suggest it instead');
  });

  it('never shows the fork in setup mode', () => {
    // readyToCreate seeds true for mode==='setup', so the fork's own
    // condition can never be true there — asserted structurally above. This
    // pins the seed itself against a future edit that only touches one side.
    expect(src).toMatch(/mode === 'setup'\)/);
  });
});

describe('PatchForm reuses one component for creation and setup (docs/adr/039)', () => {
  const src = patchFormSource();

  it('accepts setup-mode props and parameterizes the copy', () => {
    expect(src).toMatch(/mode = 'create'/);
    expect(src).toContain('Set up your patch');
    expect(src).toContain('Finish setup');
  });

  it('shows the slug read-only with the setup hint, never an editable field', () => {
    expect(src).toContain("This is the patch's existing address");
    expect(src).toMatch(/<input class="lt-field" id="setup-slug" type="text" value={setupSlug} disabled readonly \/>/);
  });

  it('shows the approval expiry', () => {
    expect(src).toContain('Approval expires');
  });

  it('posts to the claim setup endpoint before patching the node', () => {
    expect(src).toMatch(/api\(`claims\/\$\{claimId\}\/setup`, \{[\s\S]*?method: 'POST'/);
    expect(src).toMatch(/api\(`nodes\/\$\{setupSlug\}`, \{[\s\S]*?method: 'PATCH'/);
  });

  // The membership policy travels with the template, in the setup POST. It
  // ride the PATCH below: membership policy is governance, PATCH /nodes
  // refuses the field outright (allowedFields, nodes.go), and setup is
  // where the rules file is written from it.
  it('sends the membership policy to setup, not to the node PATCH', () => {
    expect(src).toMatch(/body: \{ template, membership_policy: membershipPolicy \}/);
    const patchCall = src.match(/api\(`nodes\/\$\{setupSlug\}`, \{[\s\S]*?\n\s*\}\);/);
    expect(patchCall, 'setup PATCH call not found').toBeTruthy();
    expect(patchCall[0]).not.toContain('membership_policy');
  });

  it('handles the expired (410) and no-longer-claimable (409) responses', () => {
    expect(src).toMatch(/e\.status === 410/);
    expect(src).toMatch(/e\.status === 409/);
    expect(src).toContain('This patch is no longer claimable.');
  });

  it('never shows the create-only submission suggestion in setup mode', () => {
    const setupBranch = src.match(/\{#if mode === 'setup'\}\n\s*<h1>Set up your patch<\/h1>[\s\S]*?\{:else\}([\s\S]*?)\n      \{\/if\}\n/);
    expect(setupBranch, 'heading branch not found').toBeTruthy();
    expect(setupBranch[1]).toContain('Suggest it instead');
    expect(setupBranch[1]).not.toContain('Set up your patch');
  });

  it('does not re-randomize appearance for setup — it seeds from the listing', () => {
    expect(src).toMatch(/mode !== 'setup' \|\| !initial/);
    expect(src).toMatch(/paletteForPatch\(initial\.id, ap, \{ raw: true \}\)/);
  });

  it('seeds setup from the fabric the listing really has, not the viewer register', () => {
    // docs/adr/112: muted colors are a viewer-side register, and a fabric
    // picker must show the fabric that was chosen — a claimant who is
    // reading the quilt in muted would otherwise be seeded from, and then
    // save, colors nobody picked. `raw` is the exemption, and it belongs
    // here as much as in the block drafter.
    expect(src).toMatch(/raw: true/);
  });
});

describe('PatchSetup guards the route on an approved claim', () => {
  const src = source('pages/PatchSetup.svelte');

  it('fetches claims/mine and redirects away without an approved claim', () => {
    expect(src).toContain('claims/mine');
    expect(src).toMatch(/if \(!c \|\| c\.status !== 'approved'\)/);
    expect(src).toMatch(/navigate\(`\/patches\/\$\{slug\}`\)/);
  });

  it('passes claim id and expiry through to PatchForm', () => {
    expect(src).toContain('claimId={claim.id}');
    expect(src).toContain('expiresAt={claim.setup_expires_at}');
    expect(src).toContain('mode="setup"');
  });
});

describe('ClaimPatch surfaces the approved state and routes verify to setup', () => {
  const src = source('pages/ClaimPatch.svelte');

  it('shows an approved claim distinctly from a pending one', () => {
    expect(src).toMatch(/claim && claim\.status === 'approved'/);
    expect(src).toContain('Claim approved');
    expect(src).toMatch(/href="\/patches\/\{slug\}\/setup"/);
  });

  it('shows the approval expiry on the approved card', () => {
    expect(src).toMatch(/claim\.setup_expires_at/);
  });

  it('sends a successful verification to setup, not straight to the profile', () => {
    expect(src).toMatch(/navigate\(result\.setup_required === false \? `\/patches\/\$\{slug\}` : `\/patches\/\$\{slug\}\/setup`\)/);
  });
});
