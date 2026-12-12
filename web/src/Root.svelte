<script>
  /**
   * The app, or the one page a suspended account signs in to
   * (docs/adr/2026-12-12-a-suspended-account-signs-in-to-one-page.md).
   *
   * App checks the session as it always has. When the answer is a suspended
   * account, the whole app gives way to the suspension page, except the
   * privacy policy and terms, which that page links to. The server refuses
   * the session everywhere else anyway; this is so the person reads why
   * instead of a screen of errors.
   */
  import App from './App.svelte';
  import ThresholdShell from './components/ThresholdShell.svelte';
  import Suspended from './pages/Suspended.svelte';
  import { isSuspended } from './stores/auth.svelte.js';
  import { getPath } from './stores/router.svelte.js';

  let onLegalPage = $derived(getPath() === '/privacy' || getPath() === '/terms');
</script>

{#if isSuspended() && !onLegalPage}
  <ThresholdShell>
    {#snippet children()}
      <Suspended />
    {/snippet}
  </ThresholdShell>
{:else}
  <App />
{/if}
