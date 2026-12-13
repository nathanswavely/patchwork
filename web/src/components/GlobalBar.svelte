<script>
  /**
   * The one global bar (see docs/adr/005). Persists on every screen:
   * a leading slot (scope switcher in discovery, context crumb in
   * workspaces/admin), a contextual search slot, and the bell + user menu —
   * which never move. Consumers provide `leading` and `search` snippets;
   * everything to the right is owned here.
   *
   * Seam ownership: the bar carries its own bottom border (`bordered`) only
   * in discovery's ordinary page views, where it would otherwise bleed
   * surface-on-surface into the content. Over the quilt/map canvas
   * it paints nothing at all (`glass`) — no fill, no seam, and each control
   * carries its own chip — and in workspace/admin takeovers the
   * tab row directly below the bar is the seam — those shells pass neither
   * prop. `glass` and `bordered` are mutually exclusive by contract.
   */
  import { navigate, getPath } from '../stores/router.svelte.js';
  import { isHandheld } from '../stores/viewport.svelte.js';
  import { isLoggedIn, isAdmin as isGlobalAdmin, getUser, logout } from '../stores/auth.svelte.js';
  import { getInviteOnly } from '../stores/quilt.svelte.js';
  import { Sliders, X, SquaresFour, GearSix, PlusSquare, CalendarPlus, Info, Tag, ShieldCheck, SignOut } from 'phosphor-svelte';
  import DisplayMenu from './DisplayMenu.svelte';
  import NotificationBell from './NotificationBell.svelte';
  import NotificationDropdown from './NotificationDropdown.svelte';

  // shelfBell: the discovery shell shows notifications on its mobile bottom
  // shelf, so the bar's bell hides under 768px there. Workspace/admin shells
  // have no shelf and keep the bar bell on every size.
  // There is no "+" in the bar. Most people read and few write, and nobody
  // adds an event every day (GitHub issue 582), so adding is two rows of the
  // user menu and the bar's width goes to the name in the leading slot. That
  // also retired `patchContext`, whose one job was hiding the "+" on a phone
  // inside a patch workspace.
  let { glass = false, bordered = false, shelfBell = false, leading, search } = $props();

  let userMenuOpen = $state(false);
  let displayMenuOpen = $state(false);

  // The bell's dropdown. A desktop opens it under the bell; a phone goes
  // to the notifications page instead, as it always has.
  let notifMenuOpen = $state(false);

  function handleBellOpen() {
    if (isHandheld()) {
      navigate('/notifications');
      return;
    }
    notifMenuOpen = !notifMenuOpen;
  }

  function closeNotifMenu({ refocus = false } = {}) {
    notifMenuOpen = false;
    if (refocus) document.querySelector('.notif-menu-container .bell-btn')?.focus();
  }

  // Close menus on navigation
  let path = $derived(getPath());
  $effect(() => {
    void path;
    userMenuOpen = false;
    displayMenuOpen = false;
    notifMenuOpen = false;
  });

  function handleNav(e, href) {
    e.preventDefault();
    navigate(href);
  }

  async function handleLogout() {
    userMenuOpen = false;
    await logout();
    navigate('/');
  }

  function handleWindowClick(e) {
    if (userMenuOpen && !e.target.closest('.user-menu-container')) {
      userMenuOpen = false;
    }
    if (notifMenuOpen && !e.target.closest('.notif-menu-container')) {
      notifMenuOpen = false;
    }
  }

  function handleWindowKeydown(e) {
    if (e.key === 'Escape' && notifMenuOpen) closeNotifMenu({ refocus: true });
    if (e.key === 'Escape' && userMenuOpen) userMenuOpen = false;
  }

  // On a phone the user menu is a screen of its own, like search: the same
  // rows, the whole height to stand in, and a close button where search
  // keeps its back arrow. A desktop keeps the dropdown under the avatar.
  let userScreen = $derived(userMenuOpen && isHandheld());
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKeydown} />

<!-- The bar's blur makes it the containing block for anything fixed inside
     it, so it drops the blur while the menu's screen is up. -->
<header class="top-bar" class:quilt-mode={glass} class:bordered class:screen-open={userScreen}>
  {#if leading}
    {@render leading()}
  {/if}

  {#if search}
    {@render search()}
  {/if}

  <div class="bar-right">
    {#if isLoggedIn()}
      <div class="notif-menu-container">
        <div class="bar-bell" class:shelf-bell={shelfBell}>
          <NotificationBell onOpen={handleBellOpen} expanded={isHandheld() ? undefined : notifMenuOpen} controls="notif-dropdown" />
        </div>
        {#if notifMenuOpen}
          <NotificationDropdown id="notif-dropdown" onClose={closeNotifMenu} />
        {/if}
      </div>
      <div class="user-menu-container">
        <button
          class="bar-avatar-btn"
          onclick={() => { userMenuOpen = !userMenuOpen; }}
          title={getUser()?.display_name || getUser()?.username}
        >
          <div class="lt-avatar bar-avatar">
            {#if getUser()?.avatar_url}
              <img src={getUser().avatar_url} alt="" />
            {:else}
              {(getUser()?.display_name || getUser()?.username || '?')[0].toUpperCase()}
            {/if}
          </div>
        </button>
        {#if userMenuOpen}
          <div class="lt-popover user-dropdown" class:user-screen={userScreen}>
            {#if userScreen}
              <button type="button" class="user-screen-close" onclick={() => { userMenuOpen = false; }} aria-label="Close" title="Close">
                <X size={22} />
              </button>
              <a class="user-screen-who" href="/users/{getUser()?.username}" onclick={(e) => { handleNav(e, `/users/${getUser()?.username}`); userMenuOpen = false; }}>
                <div class="lt-avatar user-screen-avatar">
                  {#if getUser()?.avatar_url}
                    <img src={getUser().avatar_url} alt="" />
                  {:else}
                    {(getUser()?.display_name || getUser()?.username || '?')[0].toUpperCase()}
                  {/if}
                </div>
                <span class="user-screen-text">
                  <span class="user-dropdown-name">{getUser()?.display_name || getUser()?.username}</span>
                  <span class="user-screen-handle">@{getUser()?.username}{#if isGlobalAdmin()}{' · '}<span class="user-dropdown-role">Instance admin</span>{/if}</span>
                  <span class="user-screen-profile">View profile</span>
                </span>
              </a>
            {:else}
              <div class="user-dropdown-name">
                {getUser()?.display_name || getUser()?.username}
                {#if isGlobalAdmin()}
                  <span class="user-dropdown-role">Instance admin</span>
                {/if}
              </div>
              <a class="lt-menu-item" href="/users/{getUser()?.username}" onclick={(e) => { handleNav(e, `/users/${getUser()?.username}`); userMenuOpen = false; }}>Your profile</a>
            {/if}
            <!-- The personal page lives here at every width, and for someone
                 in no patch too: it left the rail so the phone's bottom bar
                 could carry four items (GitHub issue 582). -->
            <a class="lt-menu-item" href="/dashboard" onclick={(e) => { handleNav(e, '/dashboard'); userMenuOpen = false; }}><SquaresFour class="menu-ic" size={20} />Dashboard</a>
            <a class="lt-menu-item" href="/settings" onclick={(e) => { handleNav(e, '/settings'); userMenuOpen = false; }}><GearSix class="menu-ic" size={20} />Settings</a>
            <div class="lt-menu-divider"></div>
            <!-- What the bar's "+" offered. Two rows and no submenu: one tap
                 after the menu opens, and each row says what it adds. -->
            <a class="lt-menu-item" href="/patches/new" onclick={(e) => { handleNav(e, '/patches/new'); userMenuOpen = false; }}><PlusSquare class="menu-ic" size={20} />Add a patch</a>
            <a class="lt-menu-item" href="/events/new" onclick={(e) => { handleNav(e, '/events/new'); userMenuOpen = false; }}><CalendarPlus class="menu-ic" size={20} />Add an event</a>
            <div class="lt-menu-divider"></div>
            <!-- About sits above the Label: a signed-in newcomer looked here
                 for "what is this" and "The Label" did not read as the
                 answer (GitHub issue 576). -->
            <a class="lt-menu-item" href="/about" onclick={(e) => { handleNav(e, '/about'); userMenuOpen = false; }}><Info class="menu-ic" size={20} />About</a>
            <a class="lt-menu-item" href="/label" onclick={(e) => { handleNav(e, '/label'); userMenuOpen = false; }}><Tag class="menu-ic" size={20} />The Label</a>
            {#if isGlobalAdmin()}
              <a class="lt-menu-item" href="/admin" onclick={(e) => { handleNav(e, '/admin'); userMenuOpen = false; }}><ShieldCheck class="menu-ic" size={20} />Admin</a>
            {/if}
            <div class="lt-menu-divider"></div>
            <DisplayMenu />
            <div class="lt-menu-divider"></div>
            <button class="lt-menu-item" onclick={handleLogout}><SignOut class="menu-ic" size={20} />Log Out</button>
          </div>
        {/if}
      </div>
    {:else}
      <!-- Anonymous: auth entries only — "What is Patchwork?" lives in the
           sidebar, where there's room (docs/adr/040). /login leads with
           "Join {instanceName}" (signup-primary), so a single "Log In" link
           disagreed with its own destination. Sign Up is primary and
           matches /login's default panel; Log In is secondary and opens
           /login straight to the sign-in panel via ?mode=signin. Under
           640px only Sign Up remains: /login's sign-in toggle is one tap
           in, the unified-auth-page pattern. -->
      <div class="display-menu-container">
        <button
          class="bar-display-btn"
          class:open={displayMenuOpen}
          onclick={() => { displayMenuOpen = !displayMenuOpen; }}
          aria-label="Display"
          aria-haspopup="menu"
          aria-expanded={displayMenuOpen}
        >
          <Sliders size={18} />
        </button>
        {#if displayMenuOpen}
          <div class="lt-popover user-dropdown display-dropdown">
            <DisplayMenu />
          </div>
        {/if}
      </div>
      <!-- A quilt that takes new accounts by invitation only has no signup
           to offer (docs/adr/2026-12-04-a-quilt-can-take-new-accounts-by-
           invitation-only.md), so Log In takes Sign Up's place and stays
           at every width. -->
      {#if getInviteOnly()}
        <a href="/login?mode=signin" class="lt-btn lt-btn-primary bar-signup" onclick={(e) => handleNav(e, '/login?mode=signin')}>Log In</a>
      {:else}
        <a href="/login?mode=signin" class="bar-login" onclick={(e) => handleNav(e, '/login?mode=signin')}>Log In</a>
        <a href="/login" class="lt-btn lt-btn-primary bar-signup" onclick={(e) => handleNav(e, '/login')}>Sign Up</a>
      {/if}
    {/if}
  </div>
</header>

<style>
  .top-bar {
    position: fixed;
    top: 0;
    left: 0;
    right: 0;
    height: 56px;
    z-index: 60;
    display: flex;
    align-items: center;
    gap: 16px;
    padding: 0 16px 0 8px;
    background: var(--color-surface);
  }

  /* Discovery page views: the bar owns its bottom seam (box-sizing is
     border-box globally, so the 56px height is unchanged). Takeover shells
     never set this — their tab row carries the seam. */
  .top-bar.bordered {
    border-bottom: 1px solid var(--color-border);
  }

  /* Over the quilt/map: no bar at all — the canvas runs to the top of the
     window and the controls float on it. Glass was still a band: at 0.92
     alpha it read as an opaque strip laid over the tiles, and the seam it
     drew across the canvas was the jank. The controls carry their own
     surfaces (the search pill, the avatar), so the bar
     itself has nothing left to paint. Specificity keeps this winning over
     the mobile `.top-bar` background below. */
  .top-bar.quilt-mode {
    background: transparent;
    backdrop-filter: none;
    -webkit-backdrop-filter: none;
  }

  /* With nothing behind them, the bare controls (bell, Log In) would
     sit straight on the tiles, and a quilt is the worst possible backdrop
     for muted text — saturated, light, and different under every control.
     So each carries its own chip: the same backdrop the collapsed rail's
     chips use, which makes the two floating clusters read as one family
     rather than as a bar that lost its paint. The avatar, the Sign Up
     button and the search pill already own surfaces and are left alone. */
  .top-bar.quilt-mode .bar-login,
  .top-bar.quilt-mode .bar-bell {
    background: color-mix(in srgb, var(--color-bg) 65%, transparent);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    border-radius: var(--radius);
  }

  .top-bar.quilt-mode .bar-login:hover {
    background: color-mix(in srgb, var(--color-bg) 80%, transparent);
  }

  /* Mobile: breathe a little, and let the content read through the bar.
     Mixed from the page's own colour, not the surface: with no border
     under it, a surface-tinted bar at rest was a second off-white meeting
     the page at a soft edge, which read as a mistake. In the page's colour
     it is seamless until something scrolls under it, and the blur is what
     separates them then. */
  @media (max-width: 768px) {
    .top-bar {
      gap: 12px;
      padding: 0 16px 0 12px;
      background: color-mix(in srgb, var(--color-bg) 72%, transparent);
      backdrop-filter: blur(14px);
      -webkit-backdrop-filter: blur(14px);
    }

    /* Bell lives on the bottom shelf when the shell provides one. Keep it
       mounted — it owns the unread-count polling the shelf badge reads. */
    .bar-bell.shelf-bell {
      display: none;
    }
  }

  /* --- Right cluster --- */
  .bar-right {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-left: auto;
    flex-shrink: 0;
  }

  .bar-bell :global(.bell-btn) {
    color: var(--color-text-muted);
  }

  .bar-avatar-btn {
    border: none;
    background: none;
    padding: 4px;
    border-radius: 50%;
    cursor: pointer;
  }

  .bar-avatar-btn:hover {
    background: var(--color-overlay);
  }

  .bar-avatar {
    --lt-avatar-size: 30px;
  }

  .bar-login {
    font-size: 0.9rem;
    font-weight: 600;
    color: var(--color-primary);
    padding: 8px 14px;
    border-radius: var(--radius);
  }

  .bar-login:hover {
    background: var(--color-overlay);
    text-decoration: none;
  }

  .bar-signup {
    flex-shrink: 0;
    font-size: 0.85rem;
  }

  /* Narrow: one auth entry. Sign Up stays (it's the primary ask of an
     anonymous visitor); /login's own sign-in toggle covers returning
     users, so the bar never overflows. */
  @media (max-width: 640px) {
    .bar-login {
      display: none;
    }
  }

  /* A phone: the quilt's name has first call on the row (GitHub issue
     571), so the bar's own margins and the Sign Up button give up a few
     pixels each. The button keeps its 44px-tall tap target. */
  @media (max-width: 480px) {
    .top-bar {
      gap: 8px;
      padding: 0 12px 0 8px;
    }

    .bar-right {
      gap: 4px;
    }

    .bar-signup {
      padding-left: 12px;
      padding-right: 12px;
    }
  }

  .user-menu-container {
    position: relative;
  }

  .display-menu-container {
    position: relative;
  }

  /* Signed out, this occupies the slot the avatar holds once you join, so
     the Display control does not move when somebody signs up (docs/adr/112).
     It also closes a gap that predates muted colors: an anonymous reader had
     no theme control at all, and got whatever their OS asked for. */
  .bar-display-btn {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 32px;
    height: 32px;
    border-radius: var(--radius);
    border: 1px solid transparent;
    background: transparent;
    color: var(--color-text-muted);
    cursor: pointer;
  }

  .bar-display-btn:hover,
  .bar-display-btn.open {
    border-color: var(--color-border);
    color: var(--color-text);
  }

  .display-dropdown {
    min-width: 232px;
    padding: 0;
  }

  .user-dropdown {
    position: absolute;
    top: calc(100% + 6px);
    right: 0;
    min-width: 180px;
    z-index: 200;
    /* The menu holds the personal page, adding, About and the display
       choices now, so on a short screen it scrolls inside itself rather
       than running off the foot. */
    max-height: calc(100dvh - 68px);
    overflow-x: hidden;
    overflow-y: auto;
    padding: 4px;
  }

  .user-dropdown-name {
    padding: 0.5rem 0.75rem;
    font-size: 0.8rem;
    font-weight: 600;
    color: var(--color-text-muted);
    border-bottom: 1px solid var(--color-border);
    margin-bottom: 4px;
  }

  /* The instance-admin role, stated once here rather than as a chip in the
     bar — it describes the person, not the context they're in. */
  .user-dropdown-role {
    display: block;
    margin-top: 2px;
    font-size: 0.72rem;
    font-weight: 500;
    color: var(--color-accent);
  }

  .notif-menu-container {
    position: relative;
  }

  /* The rows' icons are drawn only on the phone's screen; the dropdown
     stays the plain list it has been. */
  .user-dropdown :global(.menu-ic) {
    display: none;
  }

  /* --- The user menu as a screen (phones) ---
     The whole screen, above the bar and the shelf, as the search takeover
     is (SocialShell's .mobile-search-bar). Same rows, larger, with the
     identity at the head standing in for "Your profile". */
  .top-bar.screen-open {
    backdrop-filter: none;
    -webkit-backdrop-filter: none;
  }

  .user-dropdown.user-screen {
    position: fixed;
    inset: 0;
    height: 100dvh;
    max-height: none;
    min-width: 0;
    z-index: 70;
    padding: 8px 0 calc(16px + env(safe-area-inset-bottom));
    border: none;
    border-radius: 0;
    box-shadow: none;
    background: var(--color-surface);
  }

  .user-screen-close {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 44px;
    height: 40px;
    /* Top right, over the avatar that opened it: one spot opens and closes. */
    margin: 0 8px 0 auto;
    border: none;
    background: none;
    color: var(--color-text);
    cursor: pointer;
  }

  .user-screen-who {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 4px 20px 12px;
    color: var(--color-text);
  }

  .user-screen-who:hover {
    text-decoration: none;
  }

  .user-screen-avatar {
    --lt-avatar-size: 48px;
    font-size: 1.2rem;
  }

  .user-screen-text {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }

  .user-screen .user-dropdown-name {
    padding: 0;
    margin: 0;
    border: none;
    font-size: 1.05rem;
    color: var(--color-text);
  }

  .user-screen-handle {
    font-size: 0.85rem;
    color: var(--color-text-muted);
  }

  .user-screen .user-dropdown-role {
    display: inline;
    font-size: 0.75rem;
  }

  .user-screen-profile {
    font-size: 0.85rem;
    color: var(--color-primary);
  }

  .user-screen .lt-menu-item {
    justify-content: flex-start;
    gap: 14px;
    min-height: 48px;
    padding: 0 20px;
    border-radius: 0;
    font-size: 1rem;
  }

  .user-screen :global(.menu-ic) {
    display: block;
    flex-shrink: 0;
    color: var(--color-text-muted);
  }

  .user-screen .lt-menu-divider {
    margin: 6px 20px;
  }

  .user-screen :global(.display-menu) {
    padding: 8px 20px;
    gap: 10px;
  }

  /* Label and choices on one line, as a settings row reads on a phone. */
  .user-screen :global(.display-row) {
    flex-direction: row;
    align-items: center;
    justify-content: space-between;
  }
</style>
