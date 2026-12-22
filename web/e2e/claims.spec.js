/**
 * E2E: Claiming an unclaimed patch (docs/adr/030).
 *
 * The regression that motivated the redesign: a user opened a claim, changed
 * their mind, reloaded — and was locked out ("a claim is already open").
 * This spec walks the fixed flow: open claim → reload survives → withdraw →
 * claim another way → submit again.
 *
 * DATA OWNERSHIP: this spec creates its own unclaimed patch (unique name)
 * via the admin API and claims it as `active` — no assertions on seed data.
 * The claim never completes (no ownership transfer), so `active`'s
 * memberships are untouched.
 */
import { test, expect } from '@playwright/test';
import { loginAs, goto } from './setup.js';

// One worker mutates this spec's own patch; run serially within the file.
test.describe.configure({ mode: 'serial' });

let slug = '';

test.describe('Claim flow', () => {
  test('admin creates an unclaimed patch with a verified domain', async ({ page }) => {
    await loginAs(page, 'admin');
    await page.goto('/');
    const unique = `Claim Flow Venue ${Date.now()}`;
    const res = await page.request.post('/api/v1/admin/unclaimed', {
      data: { name: unique, website: 'https://claimflow.example' },
      headers: { 'X-Patchwork-Request': 'true' },
    });
    expect(res.ok()).toBeTruthy();
    const body = await res.json();
    slug = body.slug;
    expect(slug).toBeTruthy();
  });

  // The page opens on one form the system picks (web/src/lib/claimStart.js).
  // This patch has a verified domain and the dev instance has no SMTP, so
  // it opens on asking the quilt admins, with the website methods behind a
  // link and email not offered at all.
  test('claim page opens on asking the admins, website methods behind a link', async ({ page }) => {
    await loginAs(page, 'active');
    await goto(page, `/patches/${slug}/claim`);

    await expect(page.getByLabel('How are you connected?')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Send for review' })).toBeVisible();
    await expect(page.getByLabel(/Your email at/)).toHaveCount(0);
    await expect(page.getByText('DNS record')).toHaveCount(0);

    await page.getByRole('button', { name: 'Run the website? Verify with it.' }).click();
    await expect(page.getByText('DNS record')).toBeVisible();
    await expect(page.getByText('Meta tag')).toBeVisible();
    // No technical method is preselected: nothing is sent until one is picked.
    expect(await page.locator('input[name="claim-technical"]:checked').count()).toBe(0);
    await expect(page.getByRole('button', { name: 'Continue' })).toBeDisabled();
  });

  test('open a meta-tag claim, reload, the claim survives', async ({ page }) => {
    await loginAs(page, 'active');
    await goto(page, `/patches/${slug}/claim`);

    await page.getByRole('button', { name: 'Run the website? Verify with it.' }).click();
    await page.locator('input[name="claim-technical"][value="meta_tag"]').check();
    await page.getByRole('button', { name: 'Continue' }).click();
    await expect(page.getByText('Your claim is open')).toBeVisible();
    await expect(page.getByText('patchwork-verify')).toBeVisible();

    // The original bug: reload forgot the claim and the form 409'd.
    await page.reload();
    await page.waitForLoadState('networkidle');
    await expect(page.getByText('Your claim is open')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Withdraw Claim' })).toBeVisible();
  });

  // The unclaimed state is a header notice that states the fact and carries
  // the act inside it (docs/adr/042); "Claim in progress" used to be a
  // status wearing a button's clothes.
  test('patch profile shows the claim in progress', async ({ page }) => {
    await loginAs(page, 'active');
    await goto(page, `/patches/${slug}`);
    await expect(page.locator('.state-notice')).toContainText('Unclaimed');
    await expect(page.getByRole('link', { name: 'Your claim is in progress' })).toBeVisible();
  });

  test('withdraw, then claim again with a different method', async ({ page }) => {
    await loginAs(page, 'active');
    await goto(page, `/patches/${slug}/claim`);

    await page.getByRole('button', { name: 'Withdraw Claim' }).click();
    // Back to the form the page opens on.
    await expect(page.getByLabel('How are you connected?')).toBeVisible();

    // The user's actual goal: a different kind of claim.
    await page.getByLabel('How are you connected?').fill('I run this venue. Call me.');
    await page.getByRole('button', { name: 'Send for review' }).click();
    await expect(page.getByText('Your claim is open')).toBeVisible();
    await expect(page.getByText(/admin.*review/i).first()).toBeVisible();
  });
});
