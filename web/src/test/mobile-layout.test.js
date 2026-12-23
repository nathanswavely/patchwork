/**
 * The shared mobile fixes from the 2026-09-28 phone audit. Nothing here
 * renders, so these assert the rules that were missing, in the files that
 * were missing them; the reason for each is in the comment beside it.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('the shell owns the gutter', () => {
  it('gives .container-narrow no padding of its own', () => {
    const css = source('app.css');
    const rule = css.match(/\.container-narrow \{[^}]*\}/)?.[0] || '';
    expect(rule).toContain('max-width: 640px');
    expect(rule).not.toMatch(/padding:\s*0 1rem/);
  });
});

describe('a field sizes itself, at every width', () => {
  it('is never wider than its box and shrinks in a row (Liquid Textile)', () => {
    const lt = source('vendor/liquid-textile/foundation.css');
    expect(lt).toMatch(/^\.lt-field \{[^}]*min-width: 0;[^}]*max-width: 100%;/m);
  });

  it('has no phone rule in app.css making every field full width', () => {
    // It was right for a field on its own line and wrong in a row, where a
    // 100% select took the row from its button.
    expect(source('app.css')).not.toMatch(/\.lt-field\s*\{[^}]*width:\s*100%/);
  });
});

describe('a row wraps rather than squeezing its name', () => {
  const cases = [
    // Liquid Textile's .lt-item: the name keeps 14rem (.lt-item-main) and
    // the actions wrap under it, by the row's own width.
    ['components/PatchMembersInvites.svelte', '<li class="lt-item member-row">'],
    ['pages/PatchSettingsMembers.svelte', '<div class="lt-item-main member-info">'],
    ['pages/UserSettingsPatches.svelte', '<div class="lt-item patch-row">'],
    ['pages/UserSettingsPatches.svelte', '<div class="lt-item-main patch-info">'],
    ['pages/EventDetail.svelte', '<h1 class="lt-item-main">{event.title}</h1>'],
    ['pages/SecuritySettings.svelte', '<div class="lt-item-main cred-info">'],
    ['vendor/liquid-textile/foundation.css', '.lt-item-main { flex: 1 1 14rem; min-width: 0; }'],
    // Liquid Textile's .lt-setting: its words take flex 1 1 14rem, and the
    // control wraps under them.
    ['pages/PatchSettingsNoticeboard.svelte', '<div class="lt-setting">'],
    ['pages/PatchNoticeboard.svelte', '.board-hint { flex: 1 1 16rem;'],
  ];
  for (const [file, rule] of cases) {
    it(file, () => {
      expect(source(file).replace(/\r\n/g, '\n')).toContain(rule);
    });
  }

  it('gives the event-source URL field the full width on a phone', () => {
    const src = source('pages/PatchSettingsSources.svelte').replace(/\r\n/g, '\n');
    expect(src).toMatch(/\.add-form input \{\n\s*flex: 1 1 100%;/);
  });
});

// ConfirmAction is Liquid Textile's confirmAction(): its .lt-confirm group
// wraps, and its prompt is read aloud but not shown on a phone.
describe('ConfirmAction fits the row it opens in', () => {
  const src = source('components/ConfirmAction.svelte');
  const lt = source('vendor/liquid-textile/foundation.css');

  it('lets its confirm state wrap', () => {
    expect(src).toContain('use:ltConfirm={{');
    expect(lt).toMatch(/\.lt-confirm \{[^}]*flex-wrap: wrap;/);
  });

  it('keeps the prompt for a screen reader while hiding it on a phone', () => {
    expect(src).toContain("prompt = 'Are you sure?',");
    expect(lt).toMatch(/@media \(max-width: 640px\) \{\s*\.lt-confirm-prompt \{\s*position: absolute;/);
  });
});

describe('a finger gets a finger-sized target', () => {
  const coarse = (file) => {
    const src = source(file);
    const i = src.indexOf('@media (pointer: coarse)');
    return i >= 0 ? src.slice(i) : '';
  };

  // A control Patchwork draws itself takes --lt-target in its own rule:
  // 24px under a mouse, 44px under a finger (step 4b; segments up from 40).
  it('in the shared controls', () => {
    expect(source('components/SegmentedControl.svelte')).toContain('class="lt-segment"');
    expect(source('vendor/liquid-textile/foundation.css')).toMatch(/\.lt-segment \{[^}]*min-height: var\(--lt-target\);/);
    // Modal's close is Liquid Textile's .lt-dialog-close, sized by --lt-target.
    expect(source('components/Modal.svelte')).toContain('class="lt-dialog-close"');
    expect(source('vendor/liquid-textile/foundation.css')).toMatch(/\.lt-dialog-close \{[^}]*width: max\(28px, var\(--lt-target\)\);/);
    // Menu rows are Liquid Textile's .lt-menu-item, sized by --lt-target.
    expect(source('components/GlobalBar.svelte')).toContain('<button class="lt-menu-item" onclick={handleLogout}>');
    expect(source('components/PatchOverflow.svelte')).toContain('<a class="lt-menu-item" href={previewHref}>');
    expect(source('components/PatchRelationship.svelte')).toContain('<button class="lt-menu-item" onclick={handleLeave}');
    expect(source('vendor/liquid-textile/foundation.css')).toMatch(/\.lt-menu-item \{[^}]*min-height: var\(--lt-target\);/);
  });

  // The switch and the tag chips are Liquid Textile's, which sizes them by
  // --lt-target: 44px on a coarse pointer (up from the chips' 36px).
  it('in the controls Liquid Textile draws', () => {
    const lt = source('vendor/liquid-textile/foundation.css');
    expect(lt).toMatch(/@media \(pointer: coarse\) \{\s*:root,\s*\[data-density\] \{\s*--lt-target: 44px;/);
    expect(source('components/ToggleSwitch.svelte')).toContain('class="lt-switch"');
    expect(lt).toMatch(/\.lt-switch::after \{[^}]*inset: calc\(\(22px - max\(22px, var\(--lt-target\)\)\) \/ 2\) -4px;/);
    expect(source('components/TagPicker.svelte')).toContain('class="lt-chip"');
    expect(lt).toMatch(/\.lt-chip \{[^}]*min-height: var\(--lt-target\);/);
  });

  it('for a text-shaped button, without moving the line it sits in', () => {
    // Liquid Textile's .lt-btn-link grows its target to --lt-target (44px on
    // a coarse pointer) with padding the negative margin gives straight back.
    const css = source('vendor/liquid-textile/foundation.css');
    expect(css).toMatch(/\.lt-btn-link \{\s*--lt-link-reach:[^;]*;\s*padding-block: var\(--lt-link-reach\);\s*margin-block: calc\(-1 \* var\(--lt-link-reach\)\);/);
  });
});

describe('admin tables have a phone form', () => {
  it('Users is a directory: a row links to the profile and holds no control', () => {
    const src = source('pages/AdminUsers.svelte');
    // Controls and lists in cells are what made the table scroll sideways
    // and let one person's grants stretch a row down the page. They are on
    // the profile now, in one card.
    for (const gone of ['<select', 'ConfirmAction', 'trusted-patches', 'suspended_at:', 'withStepUp']) {
      expect(src, `AdminUsers still holds ${gone}`).not.toContain(gone);
    }
    expect(src).not.toContain('{#each u.trusted_nodes');
    expect(src).toContain('{@render trustSummary(u)}');
    // The same way in on both: the table's name and the phone's row.
    expect(src.split('href="/users/{u.username}"').length - 1).toBe(2);
    expect(src).toContain('{:else if narrow}');
    expect(src).toContain('<ul class="user-list">');
  });

  it('Users puts the people first and the invite form behind a button', () => {
    const src = source('pages/AdminUsers.svelte');
    const markup = src.slice(src.indexOf('<div class="lt-fade-in">'));
    expect(markup).toContain('Invite someone');
    expect(markup).toContain('<Modal open={inviteOpen} label="Invite someone" onClose={closeInvite}>');
    // The form is in the dialog, not above the list.
    expect(markup.indexOf('class="invite-form"')).toBeGreaterThan(markup.indexOf('<Modal'));
    // The link is shown once: closing the dialog drops it.
    expect(src).toMatch(/function closeInvite\(\) \{[^}]*inviteUrl = '';/);
  });

  it('Users keeps its search across a trip to a profile and back, and out of the URL', () => {
    const src = source('pages/AdminUsers.svelte');
    expect(src).toContain('<script module>');
    expect(src).toContain('let searchInput = $state(rememberedSearch);');
    expect(src).toContain('rememberedSearch = searchInput;');
    // The term is often somebody's email address.
    expect(src).not.toContain('replaceRoute');
  });

  it('the audit log reads as a list on a phone and names a target by the tail of its id', () => {
    const src = source('pages/AdminAuditLog.svelte');
    // Liquid Textile's stacked table: under 40rem each row reads top to
    // bottom, a label beside each value.
    expect(src).toContain('<table class="lt-table lt-table-stack">');
    expect(src).toContain('<td data-label="Details">');
    expect(src).toContain('entry.entity_id.slice(-8)');
    expect(src).not.toContain('entity_id?.substring(0, 8)');
  });
});

describe('pickers a finger can use', () => {
  it('the drafter snaps a tap to the nearest anchor instead of asking for a hit on the dot', () => {
    const src = source('components/BlockDrafter.svelte');
    expect(src).toContain('const SNAP_PX = 24;');
    expect(src).toContain('onclick={canvasClick}');
    // The dots are drawn, not clicked.
    expect(src).not.toContain('onclick={() => clickAnchor(a)}');
    expect(src).toMatch(/\.anchor \{[^}]*pointer-events: none;/);
  });

  it('the drafter says what to do above the canvas, not below the wall', () => {
    const src = source('components/BlockDrafter.svelte');
    expect(src.indexOf('class="lt-muted drafter-hint"')).toBeLessThan(src.indexOf('<div class="drafter-body">'));
  });

  it('the fabric wall and slots are finger-sized, and remove sits apart from add', () => {
    const src = source('components/BundlePicker.svelte');
    const coarse = src.slice(src.indexOf('@media (pointer: coarse)'));
    expect(coarse).toContain('minmax(36px, 1fr)');
    expect(coarse).toContain('width: 40px');
    expect(coarse).toMatch(/\.slot-remove \{\s*margin-left: auto;/);
    expect(src).toContain('{swatchName(bundle[selectedSlot])}');
  });

  it('the map picker leaves one finger to the page on a touch screen', () => {
    expect(source('components/MapLocationPicker.svelte')).toContain('dragging: !coarse');
  });

  it('Save follows the picking on a phone, in Appearance and the quilt icon', () => {
    expect(source('pages/PatchSettingsAppearance.svelte')).toContain('let showSaveBar = $derived(isNarrow() && dirty);');
    expect(source('components/QuiltIconSettings.svelte')).toContain('{#if isNarrow() && iconDirty}');
  });
});

describe('sticky works on a phone', () => {
  it('clips sideways overflow without making body a scroll container', () => {
    // Liquid Textile's base.css, which main.js loads (f7aaf0c's lesson).
    const css = source('vendor/liquid-textile/base.css');
    expect(css).toMatch(/@media \(max-width: 640px\) \{[\s\S]*:where\(html, body\) \{ overflow-x: hidden; overflow-x: clip; \}/);
    expect(source('main.js')).toContain("import './vendor/liquid-textile/base.css';");
  });
});

describe('review cards put the decision within reach', () => {
  it('Submissions: Reject opens the note first, and a phone sees Approve before the options', () => {
    const src = source('pages/AdminSubmissions.svelte');
    expect(src).toContain("onclick={() => { decliningId = sub.id; }}>Reject</button>");
    expect(src).toContain('{#if decliningId === sub.id}');
    expect(src).toMatch(/\.submission-card > \.sub-actions,\s*\.submission-card > \.decline-form \{\s*order: 1;/);
    expect(src).toContain('{#if narrow && !editingTags[sub.id]}');
  });

  it('Reports: Dismiss is its own button and the target is a link', () => {
    const src = source('pages/AdminReports.svelte');
    expect(src).toMatch(/<ConfirmAction\s+label="Dismiss"/);
    expect(src).toContain('href={report.target_link}');
  });

  it('Claims: Reject asks first and the patch is a link', () => {
    const src = source('pages/AdminClaims.svelte');
    expect(src).toMatch(/<ConfirmAction\s+label="Reject"/);
    expect(src).not.toContain("onclick={() => handleAction(claim.id, 'reject')}");
    expect(src).toContain('href="/patches/{claim.node_slug}"');
  });

  it('Event submissions: the event is a link', () => {
    expect(source('pages/AdminEventSubmissions.svelte')).toContain('href="/events/{sub.id}"');
  });
});

describe('copy pass A and C (2026-09-28)', () => {
  it('leaves no em dash in the strings it named', () => {
    const files = [
      'components/StepUpPrompt.svelte', 'lib/webauthn.js', 'pages/AccountSettings.svelte',
      'pages/AdminAggregators.svelte', 'pages/AdminApps.svelte', 'pages/Discover.svelte',
      'components/DiscoverQuestion.svelte', 'components/DiscoverBulletinOffer.svelte',
      'pages/PatchSettingsSources.svelte', 'components/ListingCalendars.svelte', 'pages/SocialHome.svelte',
      'components/SocialHomeCardsPanel.svelte', 'components/SocialHomeCardCorner.svelte', 'components/SocialHomeEmptyState.svelte', 'components/SocialHomeMobileHeader.svelte', 'components/VoteSection.svelte',
      'components/StickyVoteBar.svelte', 'components/TemplatePreviewDrawer.svelte',
    ];
    for (const f of files) {
      // Comments may keep theirs; rendered strings may not.
      const code = source(f).replace(/<!--[\s\S]*?-->/g, '').replace(/\/\*[\s\S]*?\*\//g, '').replace(/^\s*\/\/.*$/gm, '');
      expect(code, f).not.toMatch(/—|\u2014|&mdash;/);
    }
  });

  it('says tap, open or pick where it said click', () => {
    expect(source('components/BlockDrafter.svelte')).toContain('Tap a piece to color it');
    expect(source('components/MapLocationPicker.svelte')).toContain('or tap elsewhere');
    expect(source('components/EmailLinkSent.svelte')).toContain('Open the link to continue.');
  });

  it("names what a report is about in the UI's words", () => {
    expect(source('pages/AdminReports.svelte')).toContain("const ENTITY_LABELS = { node: 'patch', event: 'event', proposal: 'proposal', user: 'person', comment: 'comment' };");
  });

  it("shows the rules editor's explanations only for the choice made", () => {
    const src = source('components/StructuredRulesEditor.svelte');
    expect(src).toContain('{#if subjectRecusal}');
    expect(src).toContain("{#if leadershipVenue === 'elsewhere'}");
    expect(src).toContain("{#if proposalVenue === 'elsewhere'}");
  });

  it('folds rare sections and long explanations on a phone only', () => {
    const account = source('pages/AccountSettings.svelte') + source('components/DeleteAccountSection.svelte');
    // Liquid Textile's fold(): held open from 641px, folded below it.
    expect(account.split('<details class="lt-fold" use:ltFold>').length - 1).toBe(4);
    expect(source('pages/PatchSettingsSources.svelte')).toContain('<details class="lt-fold intro-fold" use:ltFold>');
    expect(source('pages/AdminUsage.svelte')).toContain('<details class="lt-fold counted-fold" use:ltFold>');
    expect(source('vendor/liquid-textile/behaviors.js')).toMatch(/export function fold\(details, \{ above = 641 \}/);
  });

  it('states the time left once on a proposal', () => {
    expect(source('pages/ProposalDetail.svelte')).toContain('showTimeLeft={false}');
  });
});

describe('buttons that stopped folding their own labels', () => {
  it('the proposal vote bar shows only once the vote section has scrolled away', () => {
    const src = source('pages/ProposalDetail.svelte');
    expect(src).toContain('visible={!voteSectionInView}');
    expect(src).toContain('<section class="proposal-section" bind:this={voteSectionEl}>');
  });

  it('the vote bar stacks its tally over three equal buttons on a phone', () => {
    const src = source('components/StickyVoteBar.svelte');
    expect(src).toMatch(/\.sticky-vote-bar \{\s*flex-direction: column-reverse;/);
    expect(src).toMatch(/\.vote-btn \{\s*flex: 1;\s*min-height: 44px;/);
  });

  it('the patch events header keeps its buttons on one line each', () => {
    expect(source('pages/PatchEvents.svelte')).toMatch(/\.header-buttons \.lt-btn \{\s*white-space: nowrap;/);
  });

  it('proposal filters scroll as one row on a phone', () => {
    expect(source('pages/ProposalList.svelte')).toMatch(/\.status-filters \{\s*flex-wrap: nowrap;\s*overflow-x: auto;/);
  });

  it('every charter card puts Propose change first on a phone', () => {
    expect(source('pages/GovernanceList.svelte')).toMatch(/\.doc-actions > \.lt-btn\[href\$='\/propose'\] \{\s*order: -1;/);
  });
});
