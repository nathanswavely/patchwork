<script>
  import { api } from '../lib/api.js';
  import { getContext } from 'svelte';
  import { navigate, getQuery } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import Skeleton from '../components/Skeleton.svelte';
  import ClaimChooser from '../components/ClaimChooser.svelte';

  const patch = getContext('patch');
  let node = $derived(patch.value.node);
  let slug = $derived(patch.value.slug);

  // The claim shortcut a sent intro carried
  // (docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md,
  // decision 6). The token vouches for the address the intro went to;
  // the account is whoever signs in and follows the link. This route is
  // auth-gated in App.svelte, and the gate's Log In carries the whole
  // path, query included, so a signed-out visitor comes back here with
  // the token still on the URL. Nothing about that is this page's to do.
  let introToken = $derived(getQuery().get('intro') || '');
  let introClaiming = $state(false);

  async function handleIntroClaim() {
    if (!introToken) return;
    introClaiming = true;
    error = '';
    try {
      const result = await api(`nodes/${slug}/claim`, { method: 'POST', body: { intro_token: introToken } });
      claim = result;
      showToast('Claim approved. Finish setup to activate this patch.', 'success');
      navigate(`/patches/${slug}/setup`);
    } catch (e) {
      error = e.message || 'This intro link did not work';
    } finally {
      introClaiming = false;
    }
  }

  // Server state: the caller's open claim (survives reloads) and which
  // methods this patch supports.
  let loading = $state(true);
  let claim = $state(null);
  let methods = $state({ dns: false, meta_tag: false, did: false, email: false, admin: true });
  let verificationDomain = $state('');

  let claiming = $state(false);
  let withdrawing = $state(false);
  let resending = $state(false);
  let verifying = $state(false);
  let error = $state('');

  // The pill on an open claim. The choosing itself is ClaimChooser's.
  const methodLabels = {
    dns: 'DNS record',
    meta_tag: 'Meta tag',
    did: 'atproto handle',
    email: 'Email',
    admin: 'Admin review',
  };

  $effect(() => {
    if (slug) loadClaimState();
  });

  async function loadClaimState() {
    loading = true;
    error = '';
    try {
      const data = await api(`nodes/${slug}/claims/mine`);
      claim = data.claim;
      methods = data.methods || methods;
      verificationDomain = data.verification_domain || '';
    } catch (e) {
      error = e.message || 'Failed to load claim status';
    } finally {
      loading = false;
    }
  }

  async function handleClaim(body) {
    claiming = true;
    error = '';
    try {
      claim = await api(`nodes/${slug}/claim`, { method: 'POST', body });
      if (body.method === 'admin') {
        showToast('Claim submitted for review', 'success');
      }
    } catch (e) {
      error = e.message || 'Failed to submit claim';
    } finally {
      claiming = false;
    }
  }

  async function handleVerify() {
    if (!claim?.id) return;
    verifying = true;
    error = '';
    try {
      const result = await api(`claims/${claim.id}/verify`, { method: 'POST' });
      if (result.verified) {
        // Verifying no longer activates the patch (docs/adr/039) — it's a
        // single-use, expiring right to enter setup, which is where the
        // patch actually becomes active.
        showToast('Claim verified. Finish setup to activate this patch.', 'success');
        navigate(result.setup_required === false ? `/patches/${slug}` : `/patches/${slug}/setup`);
      } else {
        error = result.error || 'Verification failed. Please try again.';
      }
    } catch (e) {
      error = e.message || 'Verification failed';
    } finally {
      verifying = false;
    }
  }

  function formatExpiry(iso) {
    if (!iso) return '';
    return new Date(iso).toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' });
  }

  async function handleWithdraw() {
    if (!claim?.id) return;
    withdrawing = true;
    error = '';
    try {
      await api(`claims/${claim.id}/withdraw`, { method: 'POST' });
      showToast('Claim withdrawn', 'success');
      claim = null;
    } catch (e) {
      error = e.message || 'Failed to withdraw claim';
    } finally {
      withdrawing = false;
    }
  }

  async function handleResend() {
    if (!claim?.id) return;
    resending = true;
    error = '';
    try {
      await api(`claims/${claim.id}/resend-email`, { method: 'POST' });
      showToast('Verification email sent', 'success');
    } catch (e) {
      error = e.message || 'Failed to resend email';
    } finally {
      resending = false;
    }
  }
</script>

<div class="claim-page lt-fade-in">
  <h1>Claim {node?.name || 'this patch'}</h1>
  <p class="lt-muted">Show this is yours.</p>

  {#if loading}
    <Skeleton lines={4} height="1rem" />

  {:else if introToken && !claim}
    <div class="lt-card verify-card">
      <div class="verify-header">
        <h2>Claim with your intro link</h2>
      </div>
      <p>This link came in an email to {node?.name || 'this patch'}'s address. Following it stands in for proving that address, so there is nothing else to verify: the page becomes yours to set up.</p>
      {#if error}
        <p class="lt-error-text">{error}</p>
      {/if}
      <div class="lt-actions form-actions" style="margin-top: 1rem;">
        <button class="lt-btn lt-btn-primary" onclick={handleIntroClaim} disabled={introClaiming}>
          {introClaiming ? 'Claiming…' : 'Claim this patch'}
        </button>
        <button class="lt-btn lt-btn-secondary" onclick={() => navigate(`/patches/${slug}/claim`)}>Claim another way</button>
      </div>
    </div>

  {:else if claim && claim.status === 'approved'}
    <!-- Approved: a single-use, expiring right to enter setup — not yet an
         active patch, and no "awaiting setup" state visible to anyone
         else (docs/adr/039). -->
    <div class="lt-card verify-card approved-card">
      <div class="verify-header">
        <h2>Claim approved</h2>
      </div>
      <p>Complete the setup process to activate the patch. It will read as unclaimed until done.</p>
      {#if claim.setup_expires_at}
        <p class="lt-muted">Approval expires {formatExpiry(claim.setup_expires_at)}.</p>
      {/if}
      <div class="lt-actions form-actions" style="margin-top: 1rem;">
        <a
          href="/patches/{slug}/setup"
          class="lt-btn lt-btn-primary"
          onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/setup`); }}
        >Set up your patch</a>
      </div>
    </div>

  {:else if claim}
    <!-- An open claim: its instructions, actions, and a real way out. -->
    <div class="lt-card verify-card">
      <div class="verify-header">
        <h2>Your claim is open</h2>
        <span class="lt-pill">{methodLabels[claim.method] || claim.method}</span>
      </div>

      {#if claim.method === 'dns'}
        <p>Add a <strong>TXT record</strong> on <strong>{verificationDomain}</strong>:</p>
        <code class="verify-code">{claim.record_value}</code>
        <p class="lt-muted">DNS changes can take a few minutes to propagate.</p>

      {:else if claim.method === 'meta_tag'}
        <p>Add this tag to the <code>&lt;head&gt;</code> of <strong>https://{verificationDomain}</strong>:</p>
        <code class="verify-code">&lt;meta name="patchwork-verify" content="{claim.meta_content}"&gt;</code>

      {:else if claim.method === 'did'}
        <!-- docs/adr/062: both directions are required, so the instructions
             have to name both. Only did:web is accepted — it is served from
             the same domain the claim is already anchored on. -->
        <p>Point the atproto handle <strong>{verificationDomain}</strong> at a <strong>did:web</strong> identity. Add a <strong>TXT record</strong> on <strong>_atproto.{verificationDomain}</strong>:</p>
        <code class="verify-code">did=did:web:{verificationDomain}</code>
        <p>Then make sure that DID document lists the handle back:</p>
        <code class="verify-code">"alsoKnownAs": ["at://{verificationDomain}"]</code>
        <p class="lt-muted">A did:plc handle won't work here. Only did:web is accepted, because its document lives on your own domain rather than in a registry someone else runs.</p>

      {:else if claim.method === 'email'}
        <p>We sent a verification link to <strong>{claim.email}</strong>. Open it to finish claiming. The link expires 24 hours after it's sent.</p>

      {:else if claim.method === 'admin'}
        <p>Your claim is with the quilt admins for review. You'll be notified when it's resolved.</p>
      {/if}

      <div class="lt-actions form-actions" style="margin-top: 1rem;">
        {#if claim.method === 'dns' || claim.method === 'meta_tag' || claim.method === 'did'}
          <button class="lt-btn lt-btn-primary" onclick={handleVerify} disabled={verifying}>
            {verifying ? 'Checking...' : 'Verify Now'}
          </button>
        {:else if claim.method === 'email'}
          <button class="lt-btn lt-btn-primary" onclick={handleResend} disabled={resending}>
            {resending ? 'Sending...' : 'Resend Email'}
          </button>
        {/if}
        <button class="lt-btn lt-btn-secondary" onclick={handleWithdraw} disabled={withdrawing}>
          {withdrawing ? 'Withdrawing...' : 'Withdraw Claim'}
        </button>
      </div>
      <p class="lt-muted withdraw-hint">Withdrawing lets you start over with a different method.</p>

      {#if error}
        <p class="lt-error-text" style="margin-top: 0.75rem;">{error}</p>
      {/if}
    </div>

  {:else}
    <ClaimChooser {methods} {verificationDomain} {claiming} {error} onsubmit={handleClaim} />
  {/if}
</div>

<style>
  .claim-page {
    max-width: var(--pw-measure-narrow);
  }

  h1 {
    font-size: 1.4rem;
    margin-bottom: 0.25rem;
  }

  h1 + .lt-muted {
    margin-bottom: 1.5rem;
    font-size: 0.88rem;
  }

  .verify-card {
    margin-top: 1rem;
  }

  .verify-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
    margin-bottom: 0.75rem;
  }

  .verify-card h2 {
    font-size: 1.1rem;
  }

  .withdraw-hint {
    font-size: 0.78rem;
    margin-top: 0.5rem;
  }

  .verify-code {
    display: block;
    padding: 0.75rem 1rem;
    background: var(--color-bg);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    font-size: 0.82rem;
    margin: 0.5rem 0;
    word-break: break-all;
    font-family: monospace;
  }
</style>
