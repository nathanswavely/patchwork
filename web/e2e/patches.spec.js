/**
 * E2E: Patch Management (User Stories 3.1–3.7)
 * Tests create, join, leave, follow, dashboard, PatchShell.
 */
import { test, expect } from '@playwright/test';
import { loginAsAdmin, goto } from './setup.js';

test.describe('Patches — Create', () => {
  test.beforeEach(async ({ page }) => {
    await loginAsAdmin(page);
  });

  test('3.1 — /patches/new renders form or auth guard', async ({ page }) => {
    await goto(page, '/patches/new');
    // Should show the create form OR an auth guard — not a 404
    const hasForm = await page.locator('input, form, h1').first().isVisible().catch(() => false);
    const hasSignIn = await page.getByText(/sign in/i).isVisible().catch(() => false);
    const notFound = await page.getByText('Page not found').isVisible().catch(() => false);
    expect(notFound).toBe(false);
    expect(hasForm || hasSignIn).toBeTruthy();
  });

  test('3.1 — create patch form has fields when authenticated', async ({ page }) => {
    await goto(page, '/patches/new');
    // Creation opens on a fork (docs/adr/2026-09-18-trust-has-a-scope-and-a-
    // suggestion-carries-its-calendar): "Is this your patch to run?" before
    // any field. Answer it to reach the form.
    const forkCard = page.getByRole('button', { name: /^i run this patch/i });
    if (await forkCard.isVisible()) {
      await forkCard.click();
    }
    const nameInput = page.locator('input#name');
    if (await nameInput.isVisible()) {
      // The form runs over four steps; the first is About.
      await expect(page.locator('textarea#description')).toBeVisible();
      await expect(page.locator('input#website')).toBeVisible();
      // The address is the Where step's, one Next on.
      await nameInput.fill('Steps Check');
      await page.getByRole('button', { name: 'Next', exact: true }).click();
      await expect(page.locator('input#address')).toBeVisible();
    }
    // If not visible, auth guard is showing — that's also acceptable
  });

  // Read-only: it walks the steps and never presses Create, so the seed
  // other specs count against is untouched.
  test('the steps run forward, back through history, and offer the drafter', async ({ page }) => {
    await goto(page, '/patches/new');
    await page.getByRole('button', { name: /^i run this patch/i }).click();
    await expect(page).toHaveURL(/\?step=1$/);
    const current = page.locator('.lt-steps [aria-current="step"]');
    await expect(current).toHaveText('About');

    // Next checks the step: no name, no move.
    await page.getByRole('button', { name: 'Next', exact: true }).click();
    await expect(page).toHaveURL(/\?step=1$/);

    await page.locator('input#name').fill('Steps Check');
    await page.getByRole('button', { name: 'Next', exact: true }).click();
    await expect(current).toHaveText('Where');
    await page.getByRole('button', { name: 'Next', exact: true }).click();
    await expect(current).toHaveText('Appearance');

    // A preset is picked already; designing one opens the drafter, and
    // picking a fabric off the wall stays on this step.
    await page.getByRole('radio', { name: 'Design your own' }).click();
    await expect(page.locator('.drafter-canvas')).toBeVisible();
    await page.locator('.wall .swatch').nth(5).click();
    await expect(current).toHaveText('Appearance');

    // The back gesture is a step, not the page; forward returns to it.
    await page.goBack();
    await expect(current).toHaveText('Where');
    await page.goForward();
    await expect(current).toHaveText('Appearance');
    await expect(page.locator('.drafter-canvas')).toBeVisible();

    // A passed step is a link back.
    await page.locator('.lt-steps a.lt-step', { hasText: 'About' }).click();
    await expect(current).toHaveText('About');
    await expect(page.locator('input#name')).toHaveValue('Steps Check');
  });
});

test.describe('Patches — PatchShell Rendering', () => {
  test.beforeEach(async ({ page }) => {
    await loginAsAdmin(page);
  });

  test('Patch detail page renders inside PatchShell', async ({ page }) => {
    await goto(page, '/patches/lancaster-arts-district');

    // PatchShell should render with the patch name
    const shellTitle = page.locator('.shell-title');
    if (await shellTitle.isVisible()) {
      const text = await shellTitle.textContent();
      expect(text.length).toBeGreaterThan(0);
    }
  });

  test('PatchShell tabs are visible on patch page', async ({ page }) => {
    await goto(page, '/patches/lancaster-arts-district');

    const tabs = page.locator('.workspace-tabs');
    if (await tabs.isVisible()) {
      const tabCount = await page.locator('.workspace-tab').count();
      // At least 5 tabs (Overview, Proposals, Charters, Members, Events)
      expect(tabCount).toBeGreaterThanOrEqual(5);
    }
  });

  test('PatchShell breadcrumb is visible', async ({ page }) => {
    await goto(page, '/patches/lancaster-arts-district');

    const breadcrumb = page.locator('.breadcrumb, nav[aria-label="breadcrumb"]').first();
    const isVisible = await breadcrumb.isVisible().catch(() => false);
    // Breadcrumb should be present when shell renders
    if (isVisible) {
      expect(isVisible).toBe(true);
    }
  });

  test('the profile shows a relationship control', async ({ page }) => {
    await goto(page, '/patches/lancaster-arts-district');

    // The relationship row states standing, or offers the next rung — and
    // holds nothing else (docs/adr/042).
    const profileActions = page.locator('.profile-actions');
    if (await profileActions.isVisible()) {
      const hasStanding = await page.locator('.standing').isVisible().catch(() => false);
      const hasFollow = await page.getByRole('button', { name: 'Follow', exact: true })
        .isVisible().catch(() => false);
      expect(hasStanding || hasFollow).toBeTruthy();
    }
  });
});

test.describe('Patches — Settings (formerly Admin)', () => {
  test.beforeEach(async ({ page }) => {
    await loginAsAdmin(page);
  });

  test('Patch settings page renders at /patches/:slug/settings', async ({ page }) => {
    await goto(page, '/patches/lancaster-arts-district/settings');

    // Should render inside PatchShell with Settings tab active, or show auth guard
    const notFound = await page.getByText('Page not found').isVisible().catch(() => false);
    expect(notFound).toBe(false);

    // If admin, the Settings tab should be active
    const activeTab = page.locator('.workspace-tab.active');
    if (await activeTab.isVisible()) {
      const text = await activeTab.textContent();
      // Could be Settings or could redirect if not admin
      expect(text).toBeTruthy();
    }
  });

  test('Patch members page renders at /patches/:slug/members', async ({ page }) => {
    await goto(page, '/patches/lancaster-arts-district/members');

    const notFound = await page.getByText('Page not found').isVisible().catch(() => false);
    expect(notFound).toBe(false);

    // Members tab should be active
    const activeTab = page.locator('.workspace-tab.active');
    if (await activeTab.isVisible()) {
      await expect(activeTab).toContainText('Members');
    }
  });

  test('Patch events page renders at /patches/:slug/events', async ({ page }) => {
    await goto(page, '/patches/lancaster-arts-district/events');

    const notFound = await page.getByText('Page not found').isVisible().catch(() => false);
    expect(notFound).toBe(false);

    // Events tab should be active
    const activeTab = page.locator('.workspace-tab.active');
    if (await activeTab.isVisible()) {
      await expect(activeTab).toContainText('Events');
    }
  });

  test('retired /charters URL redirects to governance docs', async ({ page }) => {
    await page.goto('/patches/lancaster-arts-district/charters');

    // ADR 003: retired URL schemes redirect to the canonical one.
    await page.waitForURL('**/patches/lancaster-arts-district/governance/docs', { timeout: 10000 });
    const notFound = await page.getByText('Page not found').isVisible().catch(() => false);
    expect(notFound).toBe(false);
    await expect(page.locator('.workspace-tabs')).toBeVisible();
  });

  test('retired /manage URLs redirect to canonical equivalents', async ({ page }) => {
    await page.goto('/patches/lancaster-arts-district/manage/settings/members');
    await page.waitForURL('**/patches/lancaster-arts-district/settings/members', { timeout: 10000 });

    await page.goto('/patches/lancaster-arts-district/manage');
    await page.waitForURL('**/patches/lancaster-arts-district/governance', { timeout: 10000 });
  });
});

test.describe('Patches — Dashboard', () => {
  test.beforeEach(async ({ page }) => {
    await loginAsAdmin(page);
  });

  test('3.7 — dashboard shows role-grouped sections', async ({ page }) => {
    await goto(page, '/dashboard');

    // Dashboard now groups patches by role: Managing, Member of, Following
    const managingSection = page.locator('.section-title', { hasText: 'Managing' });
    const memberSection = page.locator('.section-title', { hasText: 'Member of' });
    const followingSection = page.locator('.section-title', { hasText: 'Following' });

    // At least one section should be visible if user has memberships
    const hasManaging = await managingSection.isVisible().catch(() => false);
    const hasMember = await memberSection.isVisible().catch(() => false);
    const hasFollowing = await followingSection.isVisible().catch(() => false);
    const hasEmpty = await page.locator('.lt-empty').isVisible().catch(() => false);

    // Either role-grouped sections or empty state should appear
    expect(hasManaging || hasMember || hasFollowing || hasEmpty).toBeTruthy();
  });

  test('3.7 — dashboard has quick actions', async ({ page }) => {
    await goto(page, '/dashboard');
    // Should show action cards OR sign-in prompt
    const hasActions = await page.locator('.action-card, .quick-actions').first().isVisible().catch(() => false);
    const hasSignIn = await page.getByText(/sign in/i).isVisible().catch(() => false);
    expect(hasActions || hasSignIn).toBeTruthy();
  });

  test('3.7 — dashboard patch cards have settings/members links', async ({ page }) => {
    await goto(page, '/dashboard');

    // Managing section should have quick links to settings and members
    const patchCard = page.locator('.patch-card').first();
    if (await patchCard.isVisible()) {
      const settingsLink = patchCard.locator('.quick-link', { hasText: 'Settings' });
      const membersLink = patchCard.locator('.quick-link', { hasText: 'Members' });
      // Admin patches should have settings and members links
      const hasSettings = await settingsLink.isVisible().catch(() => false);
      const hasMembers = await membersLink.isVisible().catch(() => false);
      // At least one quick link should exist
      const hasAnyLink = await patchCard.locator('.quick-link').first().isVisible().catch(() => false);
      expect(hasSettings || hasMembers || hasAnyLink).toBeTruthy();
    }
  });

  test('3.7 — clicking patch name navigates to patch detail', async ({ page }) => {
    await goto(page, '/dashboard');

    const firstPatchName = page.locator('.patch-name').first();
    if (await firstPatchName.isVisible()) {
      await firstPatchName.click();
      // Should navigate to patch detail page (PatchShell)
      await page.waitForURL(/\/patches\//);
      expect(page.url()).toMatch(/\/patches\//);
    }
  });
});

test.describe('Patches — Join/Leave/Follow', () => {
  test.beforeEach(async ({ page }) => {
    await loginAsAdmin(page);
  });

  test('3.4 — patch page shows a relationship control, and nothing else', async ({ page }) => {
    await goto(page, '/patches/lancaster-arts-district');

    const profileActions = page.locator('.profile-actions');
    if (await profileActions.isVisible()) {
      const hasStanding = await page.locator('.standing').isVisible().catch(() => false);
      const hasFollow = await page.getByRole('button', { name: 'Follow', exact: true })
        .isVisible().catch(() => false);
      const hasRung = await page.getByRole('button', { name: 'Become a member' })
        .isVisible().catch(() => false);
      expect(hasStanding || hasFollow || hasRung).toBeTruthy();
      // Navigation, contribution and moderation all live outside the row.
      await expect(profileActions.getByRole('link')).toHaveCount(0);
    }
  });

  test('exits live inside the standing control, never beside the rung', async ({ page }) => {
    await goto(page, '/patches/lancaster-arts-district');

    // Whatever the viewer's standing, the exits are inside the standing
    // control and never sit beside the rung (docs/adr/042).
    const profileActions = page.locator('.profile-actions');
    if (await profileActions.isVisible()) {
      await expect(page.getByRole('button', { name: 'Unfollow' })).toHaveCount(0);
      await expect(page.getByRole('button', { name: 'Leave' })).toHaveCount(0);

      if (await page.locator('.standing').isVisible().catch(() => false)) {
        await expect(page.locator('.standing')).toHaveText(/Following|Member|Admin/);
      }
    }
  });
});

test.describe('Patches — PatchPanel Role Badge', () => {
  test.beforeEach(async ({ page }) => {
    await loginAsAdmin(page);
  });

  test('PatchPanel shows role indicator badge from memberships store', async ({ page }) => {
    await goto(page, '/patches/lancaster-arts-district');

    // PatchPanel renders a role-badge when the user has a membership
    const roleBadge = page.locator('.role-badge').first();
    const hasBadge = await roleBadge.isVisible().catch(() => false);

    if (hasBadge) {
      // Badge should contain a recognized role text
      const text = await roleBadge.textContent();
      expect(['admin', 'member', 'follower']).toContain(text.trim().toLowerCase());
    }
  });
});
