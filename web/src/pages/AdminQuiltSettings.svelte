<script>
  /**
   * Quilt settings (docs/adr/014): the instance's community identity —
   * rename, description, quilt icon — plus data export and the danger
   * zone. Deployment concerns (domain, SMTP, federation) stay in
   * patchwork.yaml and are shown read-only here.
   */
  import { api } from '../lib/api.js';
  import { withStepUp, stepUpStatus, PasskeyRequiredError } from '../lib/stepUp.js';
  import PasskeyNotice from '../components/PasskeyNotice.svelte';
  import { showToast } from '../stores/toast.svelte.js';
  import { applyIdentityChange, setAiDisclosure, setInviteOnly, setHomePatch } from '../stores/quilt.svelte.js';
  import { slugFromPatchAddress, HOME_PATCH_REASONS } from '../lib/homePatch.js';
  import QuiltIconSettings from '../components/QuiltIconSettings.svelte';
  import QuiltTimekeepingSettings from '../components/QuiltTimekeepingSettings.svelte';
  import Skeleton from '../components/Skeleton.svelte';
  import ErrorState from '../components/ErrorState.svelte';
  import SegmentedControl from '../components/SegmentedControl.svelte';

  let loading = $state(true);
  let error = $state('');
  let data = $state(null);

  // Identity form
  let name = $state('');
  let description = $state('');
  // Quilt policy (docs/adr/037): hide amended-lining patches from discovery
  // for everyone. Personal settings can hide more, never reveal what this hides.
  let hideAmendedLinings = $state(false);
  // Whether forms ask if AI made what is posted
  // (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md, decision 1).
  let aiDisclosure = $state('optional');
  let inviteOnly = $state(false);
  let savingInviteOnly = $state(false);
  // The home patch
  // (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md): what
  // the server says is set (null for none), and what is typed in the field.
  let homePatch = $state(null);
  let homePatchInput = $state('');
  let savingHomePatch = $state(false);
  let savingAiDisclosure = $state(false);
  let savingPolicy = $state(false);

  async function savePolicy(value) {
    savingPolicy = true;
    try {
      await api('admin/settings', { method: 'PATCH', body: { hide_amended_linings: value } });
      hideAmendedLinings = value;
      showToast('Policy saved', 'success');
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    }
    savingPolicy = false;
  }
  async function saveAiDisclosure(value) {
    const before = aiDisclosure;
    aiDisclosure = value;
    savingAiDisclosure = true;
    try {
      await api('admin/settings', { method: 'PATCH', body: { ai_disclosure: value } });
      setAiDisclosure(value);
      showToast('Policy saved', 'success');
    } catch (e) {
      aiDisclosure = before;
      showToast(e.message || 'Failed to save', 'error');
    }
    savingAiDisclosure = false;
  }

  // New accounts by invitation only (docs/adr/2026-12-04-a-quilt-can-take-
  // new-accounts-by-invitation-only.md).
  async function saveInviteOnly(value) {
    savingInviteOnly = true;
    try {
      await api('admin/settings', { method: 'PATCH', body: { invite_only: value } });
      inviteOnly = value;
      setInviteOnly(value);
      showToast('Policy saved', 'success');
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    }
    savingInviteOnly = false;
  }

  // The home patch. `address` is a slug or a pasted link to the patch; ''
  // clears it. The server refuses a patch newcomers could not be offered
  // and says why, and that sentence is the toast.
  async function saveHomePatch(address) {
    savingHomePatch = true;
    try {
      const res = await api('admin/settings', { method: 'PATCH', body: { home_patch: slugFromPatchAddress(address) } });
      homePatch = res.home_patch || null;
      homePatchInput = homePatch?.slug || '';
      setHomePatch(homePatch?.offered
        ? { slug: homePatch.slug, name: homePatch.name, membership_policy: homePatch.membership_policy }
        : null);
      showToast(homePatch ? 'Home patch saved' : 'Home patch cleared', 'success');
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    }
    savingHomePatch = false;
  }

  let savingIdentity = $state(false);
  let resetting = $state('');

  // Danger zone
  let confirmName = $state('');
  let wiping = $state(false);
  let wipeArmed = $state(false);

  // Export and wipe both need a fresh passkey confirmation (docs/adr/017).
  // Checked on load so someone without a passkey is told here, rather than
  // finding out at the moment they are trying to get their data out.
  let hasPasskey = $state(true);
  let exporting = $state(false);

  $effect(() => {
    load();
    stepUpStatus().then((s) => { hasPasskey = s.has_passkey !== false; });
  });

  async function load() {
    loading = true;
    error = '';
    try {
      data = await api('admin/settings');
      name = data.name;
      description = data.description;
      hideAmendedLinings = !!data.hide_amended_linings;
      aiDisclosure = data.ai_disclosure || 'optional';
      inviteOnly = !!data.invite_only;
      homePatch = data.home_patch || null;
      homePatchInput = homePatch?.slug || '';
    } catch (e) {
      error = e.message;
    }
    loading = false;
  }

  async function saveIdentity() {
    savingIdentity = true;
    try {
      const res = await api('admin/settings', {
        method: 'PATCH',
        body: { name: name.trim(), description },
      });
      applyIdentity(res);
      showToast('Quilt identity saved', 'success');
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    }
    savingIdentity = false;
  }

  /**
   * Drop one override and let patchwork.yaml speak for that field again
   * (explicit null on the endpoint). Per field, not per form: an admin who
   * wants the deployment's description back rarely wants to lose the name
   * they chose. The fields are only reachable when actually overridden, so
   * there is no "reset" that resets nothing.
   */
  async function resetField(field) {
    resetting = field;
    try {
      const res = await api('admin/settings', { method: 'PATCH', body: { [field]: null } });
      applyIdentity(res);
      showToast(field === 'name' ? 'Quilt name reset to the deployment default' : 'Description reset to the deployment default', 'success');
    } catch (e) {
      showToast(e.message || 'Failed to reset', 'error');
    }
    resetting = '';
  }

  // The server owns what is effective after a write, including which fields
  // still carry an override, so the form re-seeds from the response rather
  // than assuming the value it just sent won.
  function applyIdentity(res) {
    data = {
      ...data,
      name: res.name,
      description: res.description,
      name_overridden: res.name_overridden,
      description_overridden: res.description_overridden,
    };
    name = res.name;
    description = res.description;
    applyIdentityChange({ name: res.name });
  }

  /**
   * The export is gated, so it can't be a plain download link — a navigation
   * would just hit the 403. Fetch it, confirming with a passkey if asked, and
   * hand the browser the blob.
   */
  async function downloadExport() {
    exporting = true;
    try {
      const blob = await withStepUp(async () => {
        const res = await fetch('/api/v1/admin/export', { credentials: 'same-origin' });
        if (!res.ok) {
          const body = await res.json().catch(() => null);
          const err = new Error(body?.error || `Export failed (${res.status})`);
          err.status = res.status;
          err.data = body;
          throw err;
        }
        return res.blob();
      });

      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = 'patchwork-export.zip';
      a.click();
      URL.revokeObjectURL(url);
    } catch (e) {
      if (e instanceof PasskeyRequiredError) hasPasskey = false;
      showToast(e.message || 'Export failed', 'error');
    }
    exporting = false;
  }

  async function wipeQuilt() {
    wiping = true;
    try {
      await withStepUp(() => api('admin/wipe', {
        method: 'POST',
        body: { confirm_name: confirmName },
      }));
      // Everything is gone, including this session. Hard reload to first-run.
      localStorage.clear();
      window.location.href = '/';
    } catch (e) {
      if (e instanceof PasskeyRequiredError) hasPasskey = false;
      showToast(e.message || 'Wipe failed', 'error');
      wiping = false;
      wipeArmed = false;
    }
  }
</script>

<div class="lt-fade-in">
  <div class="page-header">
    <h1>Quilt Settings</h1>
    <p class="lt-muted">How this quilt presents itself, here and on other quilts.</p>
  </div>

  {#if loading}
    <Skeleton lines={6} />
  {:else if error}
    <ErrorState message={error} retry={load} />
  {:else if data}
    <!-- ===== Identity ===== -->
    <section class="section">
      <h2>Identity</h2>
      <div class="settings-card">
        <label class="lt-label">
          <span>Quilt name</span>
          <input class="lt-field" type="text" bind:value={name} maxlength="100" />
          {#if data.name_overridden}
            <span class="lt-hint">
              Set here in the admin panel. Overrides the name in patchwork.yaml.
              <button class="link-btn" onclick={() => resetField('name')} disabled={!!resetting}>
                {resetting === 'name' ? 'Resetting…' : 'Reset to default'}
              </button>
            </span>
          {/if}
        </label>
        <label class="lt-label">
          <span>Description</span>
          <textarea class="lt-field" bind:value={description} rows="3" maxlength="500"></textarea>
          {#if data.description_overridden}
            <span class="lt-hint">
              Set here in the admin panel. Overrides the description in patchwork.yaml.
              <button class="link-btn" onclick={() => resetField('description')} disabled={!!resetting}>
                {resetting === 'description' ? 'Resetting…' : 'Reset to default'}
              </button>
            </span>
          {/if}
        </label>
        <div class="lt-label">
          <span>Domain</span>
          <span class="field-static">{data.domain || '(not set)'}</span>
          <span class="lt-hint">The domain is deployment configuration (patchwork.yaml) and cannot be changed here. Federation identities minted with it are permanent.</span>
        </div>
        <div class="lt-actions field-actions">
          <button class="lt-btn lt-btn-primary" onclick={saveIdentity} disabled={savingIdentity || !name.trim()}>
            {savingIdentity ? 'Saving…' : 'Save Identity'}
          </button>
        </div>
      </div>
    </section>

    <!-- ===== Quilt icon ===== -->
    <section class="section">
      <h2>Quilt Icon</h2>
      <div class="settings-card">
      <QuiltIconSettings
        icon={data.icon}
        starters={data.icon_starters}
        onicon={(icon) => { data = { ...data, icon }; }}
      />
      </div>
    </section>

    <!-- ===== Data export ===== -->
    <section class="section">
      <h2>Timekeeping</h2>
      <p class="section-desc">
        Where this quilt keeps time. An event shows the wall clock of the place
        it happens, so this is what a patch falls back to when it has not named
        a timezone of its own, and what a calendar feed's zoneless times mean
        when it is imported. Everyone reading from elsewhere sees the event's
        own clock, with the zone named next to it.
      </p>
      <div class="settings-card">
      <QuiltTimekeepingSettings initialTimezone={data.timezone || ''} timezoneConfigured={data.timezone_configured || ''} />
      </div>
    </section>

    <section class="section">
      <h2>Accounts</h2>
      <p class="section-desc">
        Who can create an account on this quilt. Each patch still decides who
        can join it.
      </p>
      <label class="lt-check policy-toggle">
        <input
          type="checkbox"
          checked={inviteOnly}
          disabled={savingInviteOnly}
          onchange={(e) => saveInviteOnly(e.target.checked)}
        />
        <span>New accounts by invitation only</span>
      </label>
      {#if inviteOnly}
        <p class="lt-hint ai-disclosure-hint">
          Only someone with an invite link from Users can create an account. Existing accounts sign in as before.
        </p>
      {/if}
    </section>

    <section class="section">
      <h2>Home patch</h2>
      <p class="section-desc">
        Every new account starts out following this patch.
      </p>
      <div class="settings-card">
        <label class="lt-label" for="home-patch">Patch</label>
        <input
          class="lt-field"
          id="home-patch"
          type="text"
          bind:value={homePatchInput}
          disabled={savingHomePatch}
          placeholder="A link to the patch, or its address"
        />
        {#if homePatch?.offered}
          <p class="section-desc">
            New accounts follow {homePatch.name}. Accounts that already exist are not changed.
          </p>
        {:else if homePatch}
          <p class="section-desc">
            <span class="zone-invalid">New accounts are not following it: {HOME_PATCH_REASONS[homePatch.reason] || 'that patch cannot be joined'}.</span>
          </p>
        {:else}
          <p class="section-desc">None set, so a new account follows nothing.</p>
        {/if}
        <div class="lt-actions">
          <button
            type="button"
            class="lt-btn lt-btn-primary"
            disabled={savingHomePatch || !homePatchInput.trim() || homePatchInput.trim() === homePatch?.slug}
            onclick={() => saveHomePatch(homePatchInput)}
          >Save</button>
          {#if homePatch}
            <button
              type="button"
              class="lt-btn lt-btn-secondary"
              disabled={savingHomePatch}
              onclick={() => saveHomePatch('')}
            >Clear</button>
          {/if}
        </div>
      </div>
    </section>

    <section class="section">
      <h2>The Lining</h2>
      <p class="section-desc">
        Every patch starts with the lining and can amend its copy by proposal.
        Amended patches always wear a public badge; this policy also keeps them
        out of the quilt, search, the map, and public feeds for everyone.
        Direct links still work.
      </p>
      <label class="lt-check policy-toggle">
        <input
          type="checkbox"
          checked={hideAmendedLinings}
          disabled={savingPolicy}
          onchange={(e) => savePolicy(e.target.checked)}
        />
        <span>Hide patches that amended the lining</span>
      </label>
    </section>

    <section class="section">
      <h2>AI Labels</h2>
      <p class="section-desc">
        Whether forms ask if AI was used to make a description, image, proposal
        or notice. Only "AI made this" is shown to readers.
      </p>
      <SegmentedControl
        label="Ask about AI use"
        options={[
          { value: 'off', label: 'Off' },
          { value: 'optional', label: 'Optional' },
          { value: 'required', label: 'Required' },
        ]}
        value={aiDisclosure}
        onchange={(v) => { if (!savingAiDisclosure && v !== aiDisclosure) saveAiDisclosure(v); }}
      />
      <p class="lt-hint ai-disclosure-hint">
        {#if aiDisclosure === 'off'}
          The question is not asked anywhere.
        {:else if aiDisclosure === 'required'}
          The question is asked and must be answered before posting.
        {:else}
          The question is asked and may be left unanswered.
        {/if}
      </p>
    </section>

    <section class="section">
      <h2>Data Export (Seamrip)</h2>
      <div class="settings-card">
        <!-- docs/adr/060: ap_followers and ap_id stay behind, so the community
             travels and its audience does not. Kept outside the <p>: the copy
             ledger blanks comments when extracting but matches raw source when
             writing back, so a comment inside a text run makes that string
             permanently unwritable (SlopChop's writeback, make copy-apply). -->
        <p class="section-desc">
          Download this quilt's portable community data as a zip: patches, people, memberships, events, proposals with votes, and governance records. Credentials, sessions, and federation keys deliberately stay behind, as do followers from other sites, since the addresses they follow belong to this quilt rather than to the patches. For a full backup of the deployment itself, back up the server's data directory.
        </p>
        <PasskeyNotice show={!hasPasskey} action="export this quilt's data" />
        <button class="lt-btn lt-btn-primary" onclick={downloadExport} disabled={exporting}>
          {exporting ? 'Preparing…' : 'Download Export'}
        </button>
      </div>
    </section>

    <!-- ===== Danger zone ===== -->
    <section class="section">
      <h2 class="danger-heading">Danger Zone</h2>
      <div class="lt-banner lt-tone-error danger-card">
        <h3>Wipe this quilt</h3>
        <PasskeyNotice show={!hasPasskey} action="wipe this quilt" />
        <p class="danger-warning">
          Erases <strong>all community data</strong>: every patch, person, event,
          proposal, and governance record. The deployment returns to first-run.
          The server, domain, and configuration survive. The community's data
          does not. This cannot be undone. Download an export first.
        </p>
        <label class="lt-label">
          <span>Type the quilt name to confirm: <strong>{data.name}</strong></span>
          <input
            class="lt-field"
            type="text"
            bind:value={confirmName}
            placeholder={data.name}
            autocomplete="off"
            spellcheck="false"
          />
        </label>
        {#if !wipeArmed}
          <button
            class="lt-btn lt-btn-danger"
            disabled={confirmName !== data.name}
            onclick={() => { wipeArmed = true; }}
          >
            Wipe Quilt Data…
          </button>
        {:else}
          <div class="wipe-confirm">
            <span class="danger-warning">Really erase everything? You will be signed out.</span>
            <button class="lt-btn lt-btn-danger" onclick={wipeQuilt} disabled={wiping}>
              {wiping ? 'Wiping…' : 'Yes, erase all community data'}
            </button>
            <button class="lt-btn lt-btn-secondary" onclick={() => { wipeArmed = false; }} disabled={wiping}>
              Cancel
            </button>
          </div>
        {/if}
      </div>
    </section>
  {/if}
</div>

<style>
  .zone-invalid {
    color: var(--color-error);
  }

  .page-header {
    padding: 1.5rem 0 1rem;
  }

  .page-header .lt-muted {
    margin-top: 0.25rem;
    color: var(--color-text-muted);
    font-size: 0.9rem;
  }

  .section {
    margin-bottom: 2rem;
    max-width: var(--pw-measure);
  }

  .section h2 {
    font-size: 1.1rem;
    margin-bottom: 0.75rem;
  }

  .settings-card {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .ai-disclosure-hint {
    margin-top: 0.5rem;
  }

  .policy-toggle {
    font-size: 0.9rem;
  }

  .section-desc {
    font-size: 0.88rem;
    color: var(--color-text-muted);
    line-height: 1.5;
  }

  /* Reset sits inside the hint that explains the override, at the hint's
     weight: it undoes a setting rather than saving one, so it never
     competes with Save Identity. */
  .link-btn {
    padding: 0;
    border: none;
    background: none;
    font: inherit;
    color: var(--color-primary);
    cursor: pointer;
    text-decoration: underline;
  }

  .link-btn:disabled {
    color: var(--color-text-muted);
    cursor: default;
  }

  .field-static {
    font-family: monospace;
    font-size: 0.88rem;
    font-weight: 400;
    color: var(--color-text);
  }

  .field-actions {
    justify-content: flex-end;
  }

  .danger-heading {
    color: var(--color-error);
  }

  .danger-card {
    /* A banner's small type is for a notice; this holds a form. */
    font-size: inherit;
    padding: 1.25rem;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .danger-card h3 {
    font-size: 0.95rem;
  }

  .danger-warning {
    font-size: 0.88rem;
    color: var(--color-text-muted);
    line-height: 1.5;
  }

  .wipe-confirm {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    flex-wrap: wrap;
  }
</style>