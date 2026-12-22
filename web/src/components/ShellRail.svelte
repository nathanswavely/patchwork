<script>
  /**
   * The left rail on wide screens and the bottom tab bar on phones: the
   * three places (Patches, Events, Discover), the standing path to About for
   * anonymous visitors, and on a phone Search and Notifications.
   */
  import { navigate } from '../stores/router.svelte.js';
  import { scopedPath } from '../lib/scope.js';
  import { isLoggedIn, isAuthChecked } from '../stores/auth.svelte.js';
  import { getUnread } from '../stores/notifications.svelte.js';
  import { Bell, Compass, Info, MagnifyingGlass, CalendarBlank } from 'phosphor-svelte';
  import QuiltIcon from './QuiltIcon.svelte';
  import { watchKeyboard } from '../lib/keyboard.js';

  // On a phone the bar stands down while the keyboard is up; see the lib.
  $effect(() => watchKeyboard());

  let {
    routeName = 'home',
    quiltScope = 'local',
    isQuiltRoute = false,
    sidebarCollapsed = false,
    mobileSearchOpen = $bindable(false),
  } = $props();

  // Nav items for the sidebar. Patches and Events carry scope: moving
  // between surfaces keeps the quilt you're in (docs/adr/035), so their
  // hrefs are computed from the current scope rather than fixed.
  // Three places. On a phone the bottom bar adds Search beside them, and
  // Notifications signed in or About signed out: five, where it carried
  // six (GitHub issue 582). Dashboard is the person's own page and moved to
  // the user menu at every width.
  const navItems = [
    { id: 'patches', label: 'Patches', surface: 'quilt', icon: QuiltIcon,
      routes: ['home', 'homeMy', 'quilt', 'patchList', 'map', 'mapMy'] },
    { id: 'events', label: 'Events', surface: 'events', icon: CalendarBlank,
      routes: ['eventList', 'eventListMy', 'eventDetail'] },
    // Discovery mode's standing door (docs/adr/075). Its absence was the
    // reason nobody could return to the flow — not forgetfulness.
    { id: 'discover', label: 'Discover', href: '/discover', icon: Compass,
      routes: ['discover'] },
  ];

  function navHref(item) {
    return item.surface ? scopedPath(item.surface, quiltScope) : item.href;
  }

  let activeNavId = $derived.by(() => {
    for (const item of navItems) {
      if (item.routes.includes(routeName)) return item.id;
    }
    if (routeName.startsWith && routeName.includes('patch')) return 'patches';
    return null;
  });

  function handleNav(e, href) {
    e.preventDefault();
    navigate(href);
  }

</script>

<!-- ===== SIDEBAR: nav, collapsible ===== -->
<nav class="sidebar-rail" class:quilt-mode={isQuiltRoute} class:collapsed={sidebarCollapsed}>
  <div class="rail-center">
    {#each navItems as item (item.id)}
      {@const Icon = item.icon}
      <a
        href={navHref(item)}
        class="rail-item"
        class:active={activeNavId === item.id}
        onclick={(e) => handleNav(e, navHref(item))}
        title={item.label}
      >
        <span class="rail-icon"><Icon size={22} weight="duotone" /></span>
        <span class="rail-label">{item.label}</span>
      </a>
    {/each}
    {#if isAuthChecked() && !isLoggedIn()}
      <!-- The standing path to the About page for anonymous visitors —
           it survives the intro card's dismissal, and the sidebar has
           the room the global bar doesn't (docs/adr/040). -->
      <a
        href="/about"
        class="rail-item"
        class:active={routeName === 'about'}
        onclick={(e) => handleNav(e, '/about')}
        title="What is Patchwork?"
      >
        <span class="rail-icon"><Info size={22} weight="duotone" /></span>
        <span class="rail-label">What is Patchwork?</span>
      </a>
    {/if}
    <!-- Mobile only: search swaps the top bar for a search takeover.
         The filter announces itself on the surfaces it narrows (the
         canvas FAB, the events page chips), not here (docs/adr/033). -->
    <button
      class="rail-item rail-search"
      class:active={mobileSearchOpen}
      onclick={() => { mobileSearchOpen = !mobileSearchOpen; }}
      title="Search"
    >
      <span class="rail-icon">
        <MagnifyingGlass size={22} weight="duotone" />
      </span>
      <span class="rail-label">Search</span>
    </button>
    {#if isLoggedIn()}
      <!-- Mobile only: the bar's bell moves onto the shelf, and
           notifications are a page rather than an overlay. -->
      <a
        href="/notifications"
        class="rail-item rail-notif"
        class:active={routeName === 'notifications'}
        onclick={(e) => handleNav(e, '/notifications')}
        title="Notifications"
      >
        <span class="rail-icon">
          <Bell size={22} weight="duotone" />
          {#if getUnread() > 0}
            <span class="lt-count lt-count-corner lt-tone-error rail-badge">{getUnread() > 99 ? '99+' : getUnread()}</span>
          {/if}
        </span>
        <span class="rail-label">Notifications</span>
      </a>
    {/if}
  </div>
</nav>

<style>
  /* ================================================================
     SIDEBAR — nav items, collapsible
     ================================================================ */
  .sidebar-rail {
    position: fixed;
    top: 56px;
    left: 0;
    bottom: 0;
    width: 200px;
    z-index: 55;
    display: flex;
    flex-direction: column;
    padding: 12px 8px;
    background: var(--color-surface);
    border-right: 1px solid var(--color-border);
    transition: width 150ms ease;
  }

  .sidebar-rail.collapsed {
    width: 56px;
  }

  /* Over the quilt, collapsed: no panel, items float as chips.
     Expanded over the quilt: the same chip backdrop widened into a *card*
     with a border on all four sides — one recipe for the bar chips, the
     rail chips, and this panel, so the floating chrome reads as one
     family — a little denser here (78% vs 65%), because the panel covers
     enough canvas that the chips' alpha let tile labels ghost up behind
     its own. (--color-glass is 0.92 alpha, which is a wall, not glass; it
     left the panel as the last opaque band once the bar stopped painting.)
     The quilt/map routes have no shell
     borders — the bar paints nothing — so a full-height drawer has
     nothing to butt against and reads as a stray panel. Inset from the left
     and sized to hug its items (bottom: auto), it reads as chrome floating
     over the canvas, like the view pill. Top stays at 56px so the items sit
     at the same height they do collapsed — toggling must not shift them
     vertically. The left inset is 8px, not a round 12: that is the bar's
     own left padding, so the card's edge lines up under the sidebar toggle
     that opened it instead of sitting a few pixels to its right. */
  .sidebar-rail.quilt-mode {
    top: 56px;
    left: 8px;
    bottom: auto;
    background: color-mix(in srgb, var(--color-bg) 78%, transparent);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    box-shadow: 0 2px 12px var(--color-shadow);
  }

  /* Collapsed over the quilt the panel dissolves, but the geometry stays
     the hugged card's (left inset, bottom: auto) — NOT full height. The
     hover peek below must only change width; if hovering also moved or
     shrank the box, the cursor could land outside the new bounds, ending
     :hover and snapping the box back under the cursor — an open/close
     flicker loop. Height-hugging also keeps the quilt clickable below
     the chips.

     Collapsed there is no card edge, so the chip is the edge: it drops the
     left padding and sits at 8px, the same column as the sidebar toggle
     above it. Width hugs one chip (42px) plus the right padding. */
  .sidebar-rail.quilt-mode.collapsed {
    top: 56px;
    left: 8px;
    bottom: auto;
    width: 50px;
    padding-left: 0;
    background: transparent;
    backdrop-filter: none;
    -webkit-backdrop-filter: none;
    border: none;
    border-radius: 0;
    box-shadow: none;
  }

  .rail-center {
    display: flex;
    flex-direction: column;
    gap: 4px;
    flex: 1;
  }

  .rail-label {
    white-space: nowrap;
    font-size: 0.85rem;
    font-weight: 500;
    padding-right: 4px;
  }

  .sidebar-rail.collapsed .rail-label {
    display: none;
  }

  /* Peek: hovering the collapsed rail overlays the expanded panel without
     shifting the layout — main keeps its collapsed margin, so this floats. */
  .sidebar-rail.collapsed:hover {
    width: 200px;
    box-shadow: 4px 0 24px var(--color-shadow);
  }

  .sidebar-rail.collapsed:hover .rail-label {
    display: inline;
  }

  /* Over the quilt the peek brings the panel with it, and the
     individual chip backdrops give way to the panel's — same recipe, so
     the handoff is invisible except for the widening. Width is the ONLY
     geometry hover may change (see the collapsed rule above). */
  .sidebar-rail.quilt-mode.collapsed:hover {
    padding-left: 8px; /* the card is back, and its items keep off its edge */
    background: color-mix(in srgb, var(--color-bg) 78%, transparent);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    box-shadow: 0 2px 12px var(--color-shadow);
  }

  .sidebar-rail.quilt-mode.collapsed:hover .rail-item {
    background: none;
    backdrop-filter: none;
    -webkit-backdrop-filter: none;
    align-self: stretch;
  }

  .sidebar-rail.quilt-mode.collapsed:hover .rail-item:hover {
    background: var(--color-overlay);
  }

  .sidebar-rail.quilt-mode.collapsed:hover .rail-item.active {
    background: color-mix(in srgb, var(--color-primary) 12%, transparent);
  }

  .rail-item {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 10px;
    border: none;
    background: none;
    border-radius: var(--radius);
    color: var(--color-text-muted);
    cursor: pointer;
    text-decoration: none;
    transition: background 150ms ease, color 150ms ease;
    min-height: 44px;
  }

  /* Collapsed over the quilt, the chips need their own backdrop */
  .sidebar-rail.quilt-mode.collapsed .rail-item {
    background: color-mix(in srgb, var(--color-bg) 65%, transparent);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    align-self: flex-start;
  }

  .rail-item:hover {
    background: var(--color-overlay);
    color: var(--color-text);
    text-decoration: none;
  }

  .sidebar-rail.quilt-mode.collapsed .rail-item:hover {
    background: color-mix(in srgb, var(--color-bg) 80%, transparent);
  }

  .rail-item.active {
    color: var(--color-primary);
    background: color-mix(in srgb, var(--color-primary) 12%, transparent);
  }

  .sidebar-rail.quilt-mode.collapsed .rail-item.active {
    background: color-mix(in srgb, var(--color-primary) 15%, color-mix(in srgb, var(--color-bg) 65%, transparent));
  }

  .rail-icon {
    display: flex;
    flex-shrink: 0;
    position: relative;
  }

  /* Notifications live in the global bar on desktop and search lives in
     the bar's search slot; both shelf items are mobile-only (see the
     media query). */
  .rail-notif,
  .rail-search {
    display: none;
  }

  .rail-item.rail-search {
    font-family: inherit;
  }

  .rail-badge {
    top: -4px;
    right: -8px;
  }

  @media (max-width: 768px) {
    /* Full-width bottom bar. The extra selectors outrank the desktop
       "collapsed over the quilt is fully transparent" rule — on mobile the
       bar always keeps its glass. */
    .sidebar-rail,
    .sidebar-rail.quilt-mode,
    .sidebar-rail.quilt-mode.collapsed,
    .sidebar-rail.quilt-mode.collapsed:hover {
      top: auto;
      bottom: 0;
      left: 0;
      right: 0;
      width: auto !important;
      flex-direction: row;
      padding: 6px 8px calc(6px + env(safe-area-inset-bottom, 0px));
      /* The rail is a bottom tab bar at this width, and it OVERLAYS the
         page — so its height is not left to its contents. It is exactly
         what app.css's --lt-chrome-bottom reserves at the foot of every surface,
         safe area and border included (border-box), which is what makes
         that token a fact rather than a guess about this bar. */
      height: var(--lt-chrome-bottom);
      box-sizing: border-box;
      background: var(--color-glass);
      backdrop-filter: blur(16px);
      -webkit-backdrop-filter: blur(16px);
      border: none;
      border-top: 1px solid var(--color-border);
      border-radius: 0;
      box-shadow: none;
    }

    /* iOS Safari carries a fixed bottom bar up the screen when the page
       scrolls under an open keyboard, so the bar is not drawn while
       somebody is typing (lib/keyboard.js). */
    :global(html[data-keyboard='open']) .sidebar-rail {
      display: none;
    }

    .rail-center {
      flex-direction: row;
      flex: 1;
      justify-content: space-around;
      gap: 0;
    }

    .rail-notif,
    .rail-search {
      display: flex;
    }

    .rail-label {
      display: none !important;
    }

    .rail-item {
      padding: 8px 12px;
      min-height: unset;
      background: none !important;
      backdrop-filter: none !important;
      -webkit-backdrop-filter: none !important;
      border-radius: 999px;
    }

    .rail-item:hover {
      background: var(--color-overlay) !important;
    }

    .rail-item.active {
      background: color-mix(in srgb, var(--color-primary) 15%, transparent) !important;
    }
  }
</style>
