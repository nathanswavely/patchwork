/**
 * E2E: a repeating event, from the form to the calendar and back
 * (docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md).
 *
 * The frontend suite reads source text, so nothing else proves that the
 * "Repeats" control makes dates, that the page says how the event
 * repeats, or that the three edits (one date, this date and later, every
 * date) each reach the dates they say they reach.
 *
 * DATA OWNERSHIP (see setup.js): creates its own fresh patch and posts
 * only to it. No assertions on seed data.
 */
import { test, expect } from '@playwright/test';
import { loginAs, goto } from './setup.js';

test.describe.configure({ mode: 'serial' });

const HEADERS = { 'X-Patchwork-Request': 'true' };

let slug = '';
let patchName = '';
let firstEventId = '';

// Noon, a week out: far from midnight in any zone the suite runs in, so
// the weekday the form reads is the weekday the server keys the date by.
function startValue() {
  const d = new Date(Date.now() + 7 * 24 * 3600 * 1000);
  const pad = (n) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T12:00`;
}

async function dates(page) {
  const res = await page.request.get(`/api/v1/events?node_slug=${slug}&limit=100`);
  expect(res.ok()).toBeTruthy();
  const body = await res.json();
  return body.items.filter((e) => e.title.startsWith('Open Rehearsal'));
}

test.describe('Repeating events', () => {
  test('a patch admin makes an event repeat weekly', async ({ page }) => {
    await loginAs(page, 'admin');
    await page.goto('/');
    patchName = `Repeating Test Patch ${Date.now()}`;
    const res = await page.request.post('/api/v1/nodes', {
      data: { name: patchName, visibility: 'public', membership_policy: 'open' },
      headers: HEADERS,
    });
    expect(res.ok()).toBeTruthy();
    const body = await res.json();
    slug = body.slug || body.node?.slug;

    await goto(page, '/events/new');
    const field = page.locator('#node');
    await field.click();
    await field.fill(patchName);
    await page.locator('.finder-item', { hasText: patchName }).click();
    await page.locator('#title').fill('Open Rehearsal');
    await page.locator('#starts-at').fill(startValue());
    await page.locator('#event-repeat').selectOption('weekly');
    await page.getByRole('button', { name: 'Create Event' }).click();

    // Not /events/new, which the same pattern would match before the save lands.
    await page.waitForURL(/\/events\/(?!new$)[^/]+$/, { timeout: 5000 });
    firstEventId = page.url().split('/').pop();
    await expect(page.locator('h1', { hasText: 'Open Rehearsal' })).toBeVisible();
    await expect(page.getByText(/Repeats every week/)).toBeVisible();

    // Ninety days of a weekly event, starting a week out, is 12 dates.
    const made = await dates(page);
    expect(made.length).toBeGreaterThanOrEqual(11);
    expect(made.length).toBeLessThanOrEqual(13);
  });

  test('editing one date changes that date only', async ({ page }) => {
    await loginAs(page, 'admin');
    const all = await dates(page);
    const second = all[1];
    await goto(page, `/events/${second.id}/edit`);
    await expect(page.getByText('This is one date of a repeating event.')).toBeVisible();
    await page.locator('#title').fill('Open Rehearsal (church hall)');
    await page.getByRole('button', { name: 'Save Changes' }).click();
    await page.waitForURL(new RegExp(`/events/${second.id}$`), { timeout: 5000 });

    const after = await dates(page);
    expect(after.filter((e) => e.title === 'Open Rehearsal (church hall)')).toHaveLength(1);
    expect(after).toHaveLength(all.length);
    // The date left the rule, so its page no longer offers the rule's edits.
    await expect(page.getByText('Edit every date')).toHaveCount(0);
  });

  test('editing this date and later ones leaves the earlier ones alone', async ({ page }) => {
    await loginAs(page, 'admin');
    const all = await dates(page);
    const pivot = all[5];
    await goto(page, `/events/${pivot.id}/edit?all=from`);
    await expect(page.locator('h1', { hasText: 'Edit this date and later ones' })).toBeVisible();
    await page.locator('#location').fill('The new hall');
    await page.getByRole('button', { name: 'Save This and Later Dates' }).click();
    await page.waitForURL(/\/events\/[^/]+$/, { timeout: 5000 });

    const after = await dates(page);
    expect(after).toHaveLength(all.length);
    for (const e of after) {
      const moved = e.starts_at >= pivot.starts_at;
      expect(e.location || '', `${e.starts_at} location`).toBe(moved ? 'The new hall' : '');
    }
    // Same events, not new ones: every address survived.
    expect(after.map((e) => e.id).sort()).toEqual(all.map((e) => e.id).sort());
  });

  test('editing every date warns before changing the days, and stopping removes what is left', async ({ page }) => {
    await loginAs(page, 'admin');
    await goto(page, `/events/${firstEventId}/edit?all=1`);
    await expect(page.locator('h1', { hasText: 'Edit every date' })).toBeVisible();
    await expect(page.getByText('This changes which days the event falls on.')).toHaveCount(0);
    await page.locator('#event-repeat-interval').selectOption('2');
    await expect(page.getByText('This changes which days the event falls on.')).toBeVisible();
    await page.locator('#event-repeat-interval').selectOption('1');
    await expect(page.getByText('This changes which days the event falls on.')).toHaveCount(0);

    await goto(page, `/events/${firstEventId}`);
    await page.getByRole('button', { name: 'Stop repeating' }).click();
    await page.getByRole('button', { name: 'Yes, remove the upcoming dates' }).click();
    await expect(page.getByText(/Stopped repeating/)).toBeVisible();

    // The first rule's upcoming dates are gone. The hand-edited date and
    // the later rule's dates are not this rule's to remove.
    const left = await dates(page);
    expect(left.some((e) => e.title === 'Open Rehearsal (church hall)')).toBeTruthy();
    expect(left.every((e) => e.title !== 'Open Rehearsal' || e.location === 'The new hall')).toBeTruthy();
  });
});
