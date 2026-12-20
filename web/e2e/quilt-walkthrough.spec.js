/**
 * E2E: The quilt walkthrough
 * (docs/adr/2026-12-20-the-quilt-gets-a-walkthrough-and-nothing-else-does.md).
 *
 * Every other spec arrives with it already seen (setup.js `goto`), since
 * while it is up it takes every tap on the quilt. These arrive as a first
 * visit. Read-only: nothing in this file mutates seed data.
 */
import { test, expect } from '@playwright/test';
import { goto } from './setup.js';

const SEEN = 'patchwork_quilt_walkthrough_seen';

async function firstVisit(page, path = '/') {
  await page.addInitScript(() => sessionStorage.setItem('e2e_first_visit', '1'));
  await goto(page, path);
}

const seen = (page) => page.evaluate((k) => localStorage.getItem(k), SEEN);

test('a first visit to the quilt is walked through three cards, once', async ({ page }) => {
  await firstVisit(page);
  const card = page.locator('.walk-card');
  await expect(card).toBeVisible({ timeout: 15000 });
  await expect(card).toContainText("A patch isn't just a place.");
  await card.getByRole('button', { name: 'Next' }).click();
  await expect(card).toContainText('Patches pull closer to each other');
  await card.getByRole('button', { name: 'Next' }).click();
  await expect(card).toContainText('Want a different view?');
  await card.getByRole('button', { name: 'Done' }).click();
  await expect(page.locator('.walk')).toHaveCount(0);
  expect(await seen(page)).toBe('1');

  await page.reload();
  await page.waitForLoadState('networkidle');
  await page.waitForTimeout(2500);
  await expect(page.locator('.walk')).toHaveCount(0);
});

test('the card stays inside the screen on a phone', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 568 });
  await firstVisit(page);
  const card = page.locator('.walk-card');
  for (let i = 0; i < 3; i++) {
    await expect(card).toBeVisible({ timeout: 15000 });
    const box = await card.boundingBox();
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.y).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(320);
    expect(box.y + box.height).toBeLessThanOrEqual(568);
    await card.locator('.walk-next').click();
  }
});

test('Skip, Escape and a tap off the card each close it for good', async ({ page }) => {
  await firstVisit(page);
  await expect(page.locator('.walk-card')).toBeVisible({ timeout: 15000 });
  await page.getByRole('button', { name: 'Skip' }).click();
  await expect(page.locator('.walk')).toHaveCount(0);
  expect(await seen(page)).toBe('1');

  for (const close of [
    () => page.keyboard.press('Escape'),
    () => page.mouse.click(5, 5),
  ]) {
    await page.evaluate((k) => localStorage.removeItem(k), SEEN);
    await page.reload();
    await expect(page.locator('.walk-card')).toBeVisible({ timeout: 15000 });
    await close();
    await expect(page.locator('.walk')).toHaveCount(0);
    expect(await seen(page)).toBe('1');
  }
});

test('it stays off the events list, and "How the quilt works" shows it again', async ({ page }) => {
  await firstVisit(page, '/events');
  await page.waitForTimeout(2500);
  await expect(page.locator('.walk')).toHaveCount(0);

  await goto(page, '/');
  await expect(page.locator('.walk-card')).toBeVisible({ timeout: 15000 });
  await page.getByRole('button', { name: 'Skip' }).click();
  await page.locator('.strip-button', { hasText: 'How the quilt works' }).click();
  await expect(page.locator('.walk-card')).toBeVisible();
});
