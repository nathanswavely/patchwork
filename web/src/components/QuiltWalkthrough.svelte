<script>
  /**
   * The quilt walkthrough (CONTEXT.md "Quilt walkthrough",
   * docs/adr/2026-12-20-the-quilt-gets-a-walkthrough-and-nothing-else-does.md):
   * three cards over the quilt itself, the first time a browser opens it,
   * each pointing at the thing it describes.
   *
   * It reads where things are from elements already in the page, once per
   * card, and draws one box with a shadow around it. Nothing here runs per
   * frame and the quilt is never asked to redraw. If it cannot find two
   * patches side by side it shows nothing and tries again next visit.
   */
  import { navigate } from '../stores/router.svelte.js';
  import {
    isWalkthroughSeen, markWalkthroughSeen, getWalkthroughReplays, pickTiles, placeCard,
  } from '../lib/quiltWalkthrough.svelte.js';

  let { routeName = 'home' } = $props();

  // The quilt and nothing else: the map and the list are their own routes.
  let onQuilt = $derived(routeName === 'home' || routeName === 'homeMy');

  let step = $state(-1); // -1 is closed
  let holes = $state([]);
  let hasList = $state(false);
  let cardEl = $state(null);
  let cardAt = $state({ left: 0, top: 0 });
  let hole = $derived(step >= 0 ? holes[step] : null);
  let last = $derived(step === holes.length - 1);

  const rectOf = (el) => {
    const r = el.getBoundingClientRect();
    return { left: r.left, top: r.top, right: r.right, bottom: r.bottom, width: r.width, height: r.height };
  };

  // The switch is two different elements: a pill on a phone, a pair of
  // links on a wide screen. Whichever one is on screen.
  function findSwitch() {
    for (const sel of ['.mobile-pill-toggle', '.canvas-view']) {
      const el = document.querySelector(sel);
      if (el && el.getBoundingClientRect().width > 0) return el;
    }
    return null;
  }

  function measure() {
    const pane = document.querySelector('.quilt-pane');
    if (!pane) return null;
    const box = rectOf(pane);
    // The quilt runs under the bar at the top and the controls at the foot.
    box.top = Math.max(box.top, 56);
    box.bottom = Math.min(box.bottom, window.innerHeight - 110);
    box.right = Math.min(box.right, window.innerWidth);
    const picked = pickTiles([...pane.querySelectorAll('g.tile')].map(rectOf), box);
    if (!picked) return null;
    const found = [picked.first, picked.pair];
    const sw = findSwitch();
    if (sw) {
      found.push(rectOf(sw));
      hasList = /List/.test(sw.textContent);
    }
    return found;
  }

  // The tiles pop in over about a second, so look after that and a few
  // times more, then stop. Never a loop that outlives the page.
  let tries = 0;
  let timer = null;
  function start() {
    clearTimeout(timer);
    const found = onQuilt ? measure() : null;
    if (found) {
      holes = found;
      step = 0;
    } else if (onQuilt && tries++ < 6) {
      timer = setTimeout(start, 700);
    }
  }

  // An ask to see it again waits for the quilt, and is answered once.
  let answered = 0;
  $effect(() => {
    const asked = getWalkthroughReplays() > answered;
    if (!onQuilt) { step = -1; return; }
    if (!asked && isWalkthroughSeen()) return;
    answered = getWalkthroughReplays();
    tries = 0;
    timer = setTimeout(start, asked ? 300 : 1400);
    return () => clearTimeout(timer);
  });

  $effect(() => {
    if (!hole || !cardEl) return;
    cardAt = placeCard(hole, rectOf(cardEl), { width: window.innerWidth, height: window.innerHeight });
    cardEl.querySelector('.walk-next')?.focus();
  });

  function close() {
    step = -1;
    markWalkthroughSeen();
  }

  function next() {
    if (last) close(); else step += 1;
  }

  function goAbout(e) {
    e.preventDefault();
    close();
    navigate('/about');
  }

  function onKey(e) {
    if (step >= 0 && e.key === 'Escape') close();
  }

  // A turned phone or a resized window moves everything it points at.
  function onResize() {
    if (step < 0) return;
    const found = measure();
    if (found) holes = found; else close();
  }
</script>

<svelte:window onkeydown={onKey} onresize={onResize} />

{#if hole}
  <!-- Takes every tap while it is up, so the quilt cannot be dragged out
       from under the hole. A tap anywhere off the card skips. -->
  <div class="walk" onclick={close} role="presentation">
    <div
      class="walk-hole"
      style="left:{hole.left - 4}px;top:{hole.top - 4}px;width:{hole.right - hole.left + 8}px;height:{hole.bottom - hole.top + 8}px"
    ></div>
    <!-- svelte-ignore a11y_click_events_have_key_events -->
    <div
      class="walk-card"
      role="dialog"
      aria-modal="true"
      aria-labelledby="walk-title"
      tabindex="-1"
      bind:this={cardEl}
      style="left:{cardAt.left}px;top:{cardAt.top}px"
      onclick={(e) => e.stopPropagation()}
    >
      {#if step === 0}
        <h2 id="walk-title">A patch isn't just a place.</h2>
        <p>Solo acts, groups, and businesses each get one. Nobody can pay for a bigger one.</p>
      {:else if step === 1}
        <h2 id="walk-title">It's a quilt, not a map.</h2>
        <p>Patches pull closer to each other when they share people, events, and tags.</p>
      {:else}
        <h2 id="walk-title">Want a different view?</h2>
        {#if hasList}
          <p>Map shows where patches are. List shows all of them.</p>
        {:else}
          <p>Map shows where patches are. The list beside the quilt shows all of them.</p>
        {/if}
      {/if}
      <div class="walk-foot">
        <span class="walk-dots" aria-label="Step {step + 1} of {holes.length}">
          {#each holes as _, i}<i class:on={i === step}></i>{/each}
        </span>
        {#if last}
          <a href="/about" class="walk-quiet" onclick={goAbout}>What is Patchwork?</a>
        {:else}
          <button class="walk-quiet" onclick={close}>Skip</button>
        {/if}
        <button class="lt-btn lt-btn-primary lt-btn-sm walk-next" onclick={next}>
          {#if last}Done{:else}Next{/if}
        </button>
      </div>
    </div>
  </div>
{/if}

<style>
  /* Above the global bar's own menus (200): for three taps this is the
     only thing on screen that answers. */
  .walk {
    position: fixed;
    inset: 0;
    z-index: 300;
  }

  /* The dimming is the hole's shadow, so there is one element to move and
     no mask to cut. */
  .walk-hole {
    position: absolute;
    border-radius: 12px;
    outline: 3px solid var(--color-surface);
    box-shadow: 0 0 0 200vmax rgba(20, 20, 25, 0.6);
    pointer-events: none;
    transition: left 0.25s, top 0.25s, width 0.25s, height 0.25s;
  }

  .walk-card {
    position: absolute;
    width: min(320px, calc(100vw - 24px));
    padding: 16px 18px 14px;
    background: var(--color-surface);
    border-radius: var(--radius);
    box-shadow: 0 8px 30px var(--color-shadow);
  }

  .walk-card h2 {
    margin: 0 0 6px;
    font-size: 1.15rem;
    line-height: 1.25;
  }

  .walk-card p {
    margin: 0;
    font-size: 0.92rem;
    line-height: 1.45;
    color: var(--color-text-muted);
  }

  .walk-foot {
    display: flex;
    align-items: center;
    gap: 14px;
    margin-top: 14px;
  }

  .walk-dots {
    display: flex;
    gap: 6px;
    margin-right: auto;
  }

  .walk-dots i {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--color-border);
  }

  .walk-dots i.on {
    background: var(--color-primary);
  }

  .walk-quiet {
    padding: 0;
    border: none;
    background: none;
    font: inherit;
    font-size: 0.85rem;
    color: var(--color-text-muted);
    text-decoration: none;
    cursor: pointer;
  }

  .walk-quiet:hover {
    color: var(--color-text);
    text-decoration: underline;
  }

  @media (prefers-reduced-motion: reduce) {
    .walk-hole { transition: none; }
  }
</style>
