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
  import TilePreview from '../components/TilePreview.svelte';
  import BlockDrafter from '../components/BlockDrafter.svelte';
  import Skeleton from '../components/Skeleton.svelte';
  import ErrorState from '../components/ErrorState.svelte';
  import { isPlaceZone } from '../lib/datetime.js';
  import { isNarrow } from '../stores/viewport.svelte.js';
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

  // Where this quilt keeps time (docs/adr/045): the rung an event's zone
  // falls through to when neither the event nor its patch names one. Set
  // here as well as in patchwork.yaml because a wrong zone shows up as
  // every event being hours off, and that fix should not need a redeploy.
  let timezone = $state('');
  let timezoneConfigured = $state('');
  let savingTimezone = $state(false);

  // The question docs/adr/105 makes unavoidable here, the same one
  // docs/adr/101 made unavoidable on a patch: moving this zone changes what
  // every *inheriting* event on every patch says, and the people whose
  // events those are are not in this room. Two answers, both defensible,
  // neither a default.
  let zoneChoice = $state(null);
  let zoneSaving = $state('');

  // `isPlaceZone`, not Intl: Intl resolves EST happily, and EST is not a
  // place — it is an hour wrong from March to November, which is when a
  // choir rehearses (docs/adr/101). The server is the authority and refuses
  // it too; this is so a typo is visible where it was typed.
  function zoneIsKnown(tz) {
    if (!tz) return true; // empty clears the override
    return isPlaceZone(tz);
  }

  async function saveTimezone() {
    const tz = timezone.trim();
    if (!zoneIsKnown(tz)) {
      showToast('That is not a place this quilt can keep time in. Try America/New_York.', 'error');
      return;
    }
    savingTimezone = true;
    try {
      const saved = await api('admin/settings', { method: 'PATCH', body: { timezone: tz } });
      timezone = saved?.timezone || tz || timezoneConfigured;
      showToast(tz ? 'Timezone saved' : 'Timezone reset to the configured default', 'success');
    } catch (e) {
      if (e?.status === 409 && e?.data?.code === 'timezone_events_undecided') {
        zoneChoice = { ...e.data, timezone: tz };
        savingTimezone = false;
        return;
      }
      showToast(e.message || 'Failed to save', 'error');
    }
    savingTimezone = false;
  }

  async function resolveZoneChange(mode) {
    zoneSaving = mode;
    try {
      const saved = await api('admin/settings', {
        method: 'PATCH',
        body: { timezone: zoneChoice.timezone, timezone_events: mode },
      });
      const moved = saved?.timezone_change?.events_moved ?? 0;
      const affected = saved?.timezone_change?.events_affected ?? 0;
      timezone = saved?.timezone || zoneChoice.timezone || timezoneConfigured;
      showToast(
        mode === 'keep_clock'
          ? `Timezone saved. ${moved} event${moved === 1 ? '' : 's'} kept ${moved === 1 ? 'its' : 'their'} listed time.`
          : `Timezone saved. ${affected} event${affected === 1 ? '' : 's'} stayed put and now read in ${zoneChoice.to.replace(/_/g, ' ')}.`,
        'success'
      );
      zoneChoice = null;
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    } finally {
      zoneSaving = '';
    }
  }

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

  // Icon (docs/adr/043): drafted in the block drafter, like a patch tile.
  let iconDraft = $state({ grid: 3, seams: [], colors: {} });
  let iconBundle = $state(['#039BE6', '#F2EEE4']);
  let iconSeed = $state('');
  let savingIcon = $state(false);

  let iconDirty = $derived(JSON.stringify(currentIconDesign()) !== iconSeed);

  function currentIconDesign() {
    return { block: iconDraft, bundle: iconBundle };
  }

  // JSON round-trip, not structuredClone: what comes back from the API is
  // already wrapped in state proxies, which structuredClone refuses.
  function seedIcon(icon) {
    iconDraft = JSON.parse(JSON.stringify({ grid: 3, seams: [], colors: {}, ...(icon?.design?.block || {}) }));
    if (icon?.design?.bundle?.length) iconBundle = [...icon.design.bundle];
    iconSeed = JSON.stringify(currentIconDesign());
  }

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
      timezone = data.timezone || '';
      timezoneConfigured = data.timezone_configured || '';
      seedIcon(data.icon);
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

  // The fabrics the icon draws with. Slot zero is the quilt's own color;
  // the last fabric is the ground, matching what the server renders.
  let iconPalette = $derived.by(() => {
    const b = iconBundle.length ? iconBundle : ['#039BE6', '#F2EEE4'];
    return { primary: b[0], secondary: b[1] || b[0], bg: b[b.length - 1], slots: [...b] };
  });

  const ICON_PREVIEW = 64;
  const STARTER_THUMB = 44;


  function startFrom(starter) {
    iconDraft = JSON.parse(JSON.stringify({ seams: [], colors: {}, ...starter.block }));
  }

  async function saveIcon() {
    savingIcon = true;
    try {
      const res = await api('admin/settings', {
        method: 'PATCH',
        body: { icon_design: currentIconDesign() },
      });
      data = { ...data, icon: res.icon };
      iconSeed = JSON.stringify(currentIconDesign());
      applyIdentityChange();
      showToast('Quilt icon saved', 'success');
    } catch (e) {
      showToast(e.message || 'Failed to save the icon', 'error');
    }
    savingIcon = false;
  }

  async function resetIcon() {
    savingIcon = true;
    try {
      const res = await api('admin/settings', { method: 'PATCH', body: { icon_design: null } });
      data = { ...data, icon: res.icon };
      seedIcon(res.icon);
      applyIdentityChange();
      showToast('Quilt icon reset', 'info');
    } catch (e) {
      showToast(e.message || 'Failed to reset the icon', 'error');
    }
    savingIcon = false;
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
        <p class="section-desc">
          Represents this quilt in the quilt switcher and in other people's Connected Quilts.
          Draft it here, in the same drafter patches use for their tiles.
        </p>

        <div class="icon-current">
          <div class="icon-preview">
            <TilePreview block={iconDraft} palette={iconPalette} size={ICON_PREVIEW} label="Quilt icon preview" />
          </div>
          <div class="icon-meta">
            <span class="icon-kind">
              {#if data.icon.chosen}
                Drafted for this quilt.
              {:else}
                Assigned from the quilt's name. Draft your own below.
              {/if}
            </span>
            <div class="icon-actions">
              <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={saveIcon} disabled={savingIcon || !iconDirty}>
                {savingIcon ? 'Saving…' : 'Save icon'}
              </button>
              {#if data.icon.chosen}
                <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={resetIcon} disabled={savingIcon}>
                  Reset icon
                </button>
              {/if}
            </div>
          </div>
        </div>

        <div class="starter-picker">
          <span class="lt-label">Start from a block</span>
          <div class="starter-grid">
            {#each data.icon_starters as starter (starter.key)}
              <button class="starter-option" onclick={() => startFrom(starter)} title={starter.name}>
                <span class="starter-tile">
                  <TilePreview block={starter.block} palette={iconPalette} size={STARTER_THUMB} label={starter.name} />
                </span>
                <span class="starter-name">{starter.name}</span>
              </button>
            {/each}
          </div>
          <span class="lt-hint">Starting over replaces what's on the canvas. Nothing is saved until you save.</span>
        </div>

        <BlockDrafter bind:draft={iconDraft} bind:bundle={iconBundle} previewLabel="in the switcher" />

        <!-- On a phone "Save icon" above sits a long scroll from the drafter.
             Once there is a change, the same button follows the drafting. -->
        {#if isNarrow() && iconDirty}
          <div class="icon-save-bar">
            <button class="lt-btn lt-btn-primary" onclick={saveIcon} disabled={savingIcon || !iconDirty}>
              {savingIcon ? 'Saving…' : 'Save icon'}
            </button>
          </div>
        {/if}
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
        <label class="lt-label" for="quilt-timezone">Timezone</label>
        <input
          class="lt-field"
          id="quilt-timezone"
          type="text"
          bind:value={timezone}
          disabled={savingTimezone}
          placeholder={timezoneConfigured || 'America/New_York'}
        />
        <p class="section-desc">
          An IANA name, like America/New_York or Europe/Berlin.
          {#if timezoneConfigured}
            Clear it to go back to {timezoneConfigured.replace(/_/g, ' ')} from patchwork.yaml.
          {/if}
          {#if !zoneIsKnown(timezone.trim())}
            <span class="zone-invalid">Not a place this quilt can keep time in.</span>
          {/if}
        </p>
        <button class="lt-btn lt-btn-primary" onclick={saveTimezone} disabled={savingTimezone || !!zoneChoice}>
          {savingTimezone ? 'Saving...' : 'Save timezone'}
        </button>

        <!--
          The consent step (docs/adr/105). A patch that named its own zone is
          not here at all, which is the point: a community that said where it
          keeps time does not have its calendar moved by this box.
        -->
        {#if zoneChoice}
          <div class="zone-choice">
            <p class="zone-choice-lead">
              {zoneChoice.events_affected} event{zoneChoice.events_affected === 1 ? '' : 's'}
              {#if zoneChoice.patches_affected}
                across {zoneChoice.patches_affected} patch{zoneChoice.patches_affected === 1 ? '' : 'es'}
              {/if}
              inherit{zoneChoice.events_affected === 1 ? 's' : ''} this quilt's timezone.
              Moving from {zoneChoice.from.replace(/_/g, ' ')} to {zoneChoice.to.replace(/_/g, ' ')}
              changes what time {zoneChoice.events_affected === 1 ? 'it reads' : 'they read'} as.
            </p>
            <div class="zone-choice-actions">
              <button
                type="button"
                class="lt-btn lt-btn-primary"
                disabled={!!zoneSaving}
                onclick={() => resolveZoneChange('keep_clock')}
              >{zoneSaving === 'keep_clock'
                  ? 'Moving...'
                  : zoneChoice.events_affected === 1
                    ? 'Keep the listed time'
                    : 'Keep the listed times'}</button>
              <button
                type="button"
                class="lt-btn lt-btn-secondary"
                disabled={!!zoneSaving}
                onclick={() => resolveZoneChange('keep_instant')}
              >{zoneSaving === 'keep_instant'
                  ? 'Saving...'
                  : zoneChoice.events_affected === 1
                    ? 'Leave the event where it is'
                    : 'Leave the events where they are'}</button>
              <button
                type="button"
                class="lt-btn lt-btn-secondary"
                disabled={!!zoneSaving}
                onclick={() => (zoneChoice = null)}
              >Cancel</button>
            </div>
            <p class="section-desc zone-choice-hint">
              Keeping listed times moves each event to the new zone, so 7pm stays 7pm.
              Leaving them where they are keeps the exact moment and changes the clock time shown.
              Patches with a timezone of their own, events with one, and events from
              a calendar feed are not touched.
            </p>
          </div>
        {/if}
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
        One patch that new accounts are offered to join, on the welcome screen
        and on an empty My Quilt. It stays an ordinary patch. Joining it gives
        nobody a say over this quilt's settings or its admins.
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
            New accounts are offered {homePatch.name}{homePatch.membership_policy === 'approval_required' ? ', and its admins approve each request' : ''}.
          </p>
        {:else if homePatch}
          <p class="section-desc">
            <span class="zone-invalid">Nobody is being offered it: {HOME_PATCH_REASONS[homePatch.reason] || 'that patch cannot be joined'}.</span>
          </p>
        {:else}
          <p class="section-desc">None set, so nothing is offered.</p>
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
  .zone-choice {
    margin-top: 1rem;
    padding: 0.875rem 1rem;
    border: 1px solid var(--color-border);
    border-radius: 8px;
    background: var(--color-overlay);
  }

  .zone-choice-lead {
    margin: 0 0 0.75rem;
    font-size: 0.9rem;
  }

  .zone-choice-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }

  .zone-choice-hint {
    margin-top: 0.75rem;
  }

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

  .icon-current {
    display: flex;
    align-items: center;
    gap: 1rem;
  }

  .icon-preview {
    border: 2px solid var(--lt-thread, var(--color-border));
    border-radius: 4px;
    flex-shrink: 0;
    overflow: hidden;
  }

  .icon-meta {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.5rem;
  }

  .icon-kind {
    font-size: 0.85rem;
    color: var(--color-text-muted);
  }

  .icon-actions {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  .starter-picker {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .starter-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(84px, 1fr));
    gap: 0.5rem;
  }

  .starter-option {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.3rem;
    padding: 0.6rem 0.25rem;
    background: var(--color-bg);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    cursor: pointer;
    transition: border-color 120ms ease;
  }

  .starter-option:hover {
    border-color: var(--color-primary);
  }

  .starter-tile {
    border-radius: 2px;
    overflow: hidden;
  }

  .starter-name {
    font-size: 0.7rem;
    color: var(--color-text-muted);
    word-break: break-word;
    text-align: center;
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

  .icon-save-bar {
    position: sticky;
    bottom: calc(var(--lt-chrome-bottom) + 0.5rem);
    z-index: 5;
    display: flex;
    justify-content: flex-end;
    margin-top: 0.75rem;
    padding: 0.5rem;
    background: var(--color-glass);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    box-shadow: 0 4px 16px var(--color-shadow);
  }
</style>
