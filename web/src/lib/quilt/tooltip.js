// Floating patch hover tooltip and click-hold guard for QuiltCanvas.
import { escapeHtml } from '../quiltSupport.js';
import { roleMarkName } from '../quiltMarks.js';

/** Build the escaped HTML for a patch's hover tooltip. */
export function formatTooltipHtml(data, role) {
  const desc = escapeHtml(data.description?.slice(0, 140));
  const tags = (data.tags || []).map(escapeHtml).join(', ');
  // The word the badge's dashed outline stands for (CONTEXT.md "Unclaimed
  // outline") — the chip names the patch's state, not the provenance of what's on it.
  const unclaimedTag = data.is_unclaimed ? '<span class="tip-unclaimed">Unclaimed</span>' : '';
  // The role mark's name, beside the same glyph in the same color (F-030):
  // the star in the corner was read as a guess, and the tip is where a
  // hovering reader is already looking.
  const roleTag = role
    ? `<div class="tip-role"><span class="tip-role-mark" style="color:${role === 'follower' ? '#C02624' : '#D4A843'}" aria-hidden="true">${role === 'follower' ? '♥' : '★'}</span> ${escapeHtml(roleMarkName(role))}</div>`
    : '';
  return `
      <strong>${escapeHtml(data.name)}</strong>
      ${unclaimedTag}
      ${roleTag}
      ${desc ? `<div class="tip-desc">${desc}${(data.description?.length || 0) > 140 ? '\u2026' : ''}</div>` : ''}
      <div class="tip-meta">
        ${tags ? `<span class="tip-tags">${tags}</span>` : ''}
        <span>${data.is_unclaimed ? `${data.follower_count || 0} follower${data.follower_count === 1 ? '' : 's'}` : `${data.member_count || 0} members`} &middot; ${data.event_count || 0} events</span>
      </div>`;
}

/**
 * Manages the body-mounted hover tooltip for QuiltCanvas.
 *
 * A click is answered by the docked profile, and opening it relays out the
 * surface under a cursor that has not moved — at which point Chrome re-enters
 * every element beneath it, tile included, and a tip that came back on that
 * enter sat on top of the answer. So a click holds the tip where the cursor
 * is, and the hold lifts when the pointer itself moves, not when the page
 * moves under it.
 */
export function createTooltipController({ getRole }) {
  let tooltip = null;
  let tipHeldAt = null;

  function mount() {
    if (tooltip) return;
    tooltip = document.createElement('div');
    tooltip.className = 'canvas-tooltip';
    document.body.appendChild(tooltip);
  }

  function destroy() {
    tooltip?.remove();
    tooltip = null;
    tipHeldAt = null;
  }

  function hideTooltip() {
    if (tooltip) tooltip.style.display = 'none';
  }

  function holdTooltip(event) {
    hideTooltip();
    tipHeldAt = { x: event.clientX, y: event.clientY };
  }

  function tipHeld(event) {
    if (!tipHeldAt) return false;
    if (Math.abs(event.clientX - tipHeldAt.x) > 3 || Math.abs(event.clientY - tipHeldAt.y) > 3) {
      tipHeldAt = null;
      return false;
    }
    return true;
  }

  function showTooltip(data, x, y) {
    if (!tooltip) return;
    tooltip.style.display = 'block';
    tooltip.style.left = x + 14 + 'px';
    tooltip.style.top = y - 10 + 'px';
    tooltip.innerHTML = formatTooltipHtml(data, getRole(data.slug));
  }

  function moveTooltip(x, y) {
    if (tooltip && tooltip.style.display === 'block') {
      tooltip.style.left = x + 14 + 'px';
      tooltip.style.top = y - 10 + 'px';
    }
  }

  return {
    mount,
    destroy,
    hideTooltip,
    holdTooltip,
    tipHeld,
    showTooltip,
    moveTooltip,
  };
}
