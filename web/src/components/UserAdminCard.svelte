<script>
  /**
   * What an instance admin can change about one account, on that person's
   * profile page (docs/adr/2026-12-03-an-account-is-administered-on-its-profile.md).
   *
   * It used to be spread across the cells of the Users table, which made the
   * table scroll sideways and let one person's list of grants stretch a row
   * down the page. An account is a page's worth of controls, so it has one:
   * the Users list links here, and so can a notification or a report.
   *
   * `user` is the admin row (GET admin/users/by-username/{username}), never
   * the public profile, which carries none of this. A change is reported
   * through `onChange` as the fields that changed, and the page holding the
   * row applies them: nothing here reloads.
   */
  import { api } from '../lib/api.js';
  import { withStepUp, stepUpStatus, PasskeyRequiredError } from '../lib/stepUp.js';
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { formatDay } from '../lib/datetime.js';
  import PasskeyNotice from './PasskeyNotice.svelte';
  import ConfirmAction from './ConfirmAction.svelte';
  import TrustScopePicker from './TrustScopePicker.svelte';

  let { user, isSelf = false, onChange = () => {} } = $props();

  // Promoting someone to admin and setting someone's email both need a
  // passkey confirmation. Surfaced on load so an admin without one learns it
  // here, not mid-action.
  let hasPasskey = $state(true);
  $effect(() => {
    stepUpStatus().then((s) => { hasPasskey = s.has_passkey !== false; });
  });

  // ---- Email --------------------------------------------------------------
  let editingEmail = $state(false);
  let emailDraft = $state('');
  let savingEmail = $state(false);

  function startEmailEdit() {
    editingEmail = true;
    emailDraft = user.email || '';
  }

  function cancelEmailEdit() {
    editingEmail = false;
    emailDraft = '';
  }

  // Setting an address points the account at a mailbox, and whoever holds it
  // can magic-link in — so it takes a passkey confirmation the way promotion
  // does (docs/adr/017, docs/adr/072).
  async function saveEmail() {
    const email = emailDraft.trim();
    if (!email) return;
    savingEmail = true;
    try {
      const data = await withStepUp(() => api(`admin/users/${user.id}/email`, {
        method: 'PUT',
        body: { email },
      }));
      // Show the address as stored, not as typed: sign-in matches it exactly,
      // so this is what the person has to enter.
      showToast(`Email set to ${data.email}`, 'success');
      cancelEmailEdit();
      onChange({ email: data.email });
    } catch (e) {
      if (e instanceof PasskeyRequiredError) hasPasskey = false;
      showToast(e.message, 'error');
    } finally {
      savingEmail = false;
    }
  }

  // ---- Role ---------------------------------------------------------------
  // The role picked in the select but not yet confirmed.
  let pendingRole = $state('');

  function handleRoleSelect(newRole) {
    pendingRole = newRole === user.role ? '' : newRole;
  }

  async function setRole() {
    const newRole = pendingRole;
    if (!newRole || user.role === newRole) return;
    try {
      // Promotion to admin needs a fresh passkey confirmation (docs/adr/017)
      // — it hands someone the wipe button. Demotion goes through untouched.
      await withStepUp(() => api(`admin/users/${user.id}`, {
        method: 'PATCH',
        body: { role: newRole },
      }));
      showToast(`Role updated to ${newRole}`, 'success');
      pendingRole = '';
      onChange({ role: newRole });
    } catch (e) {
      if (e instanceof PasskeyRequiredError) hasPasskey = false;
      showToast(e.message, 'error');
    }
  }

  // ---- Trust --------------------------------------------------------------
  // Trusted contributor (docs/adr/026): an explicit instance-level grant
  // that lets someone record events on unclaimed patches without review.
  //
  // One setting with three answers, because that is the question an admin is
  // answering: nowhere, on chosen patches, or on every unclaimed patch. It is
  // stored as two things, a flag on the person and a row per patch, and the
  // card used to show them as two grants. The flag wins while it is set, so
  // a person trusted quilt-wide who also held seven patches read as trusted
  // twice.
  let scope = $derived(user.trusted_contributor ? 'all' : (user.trusted_nodes || []).length > 0 ? 'patches' : 'none');

  // The answer picked in the select but not yet confirmed.
  let pendingScope = $state('');
  // "On chosen patches" picked for someone who holds none: the picker is
  // open and nothing is granted until a patch is.
  let choosingPatches = $state(false);
  let shownScope = $derived(pendingScope || (scope === 'none' && choosingPatches ? 'patches' : scope));
  let listShown = $derived(scope === 'patches' || (scope === 'none' && choosingPatches));

  function handleScopeSelect(next) {
    pendingScope = '';
    if (next === scope) {
      if (scope === 'none') stopChoosingPatches();
      return;
    }
    if (next === 'patches' && scope === 'none') {
      // Nothing changes until a patch is added, so there is nothing to
      // confirm: open the picker.
      choosingPatches = true;
      startTrustPatches();
      return;
    }
    pendingScope = next;
  }

  function stopChoosingPatches() {
    choosingPatches = false;
    cancelTrustPatches();
  }

  async function setTrustedFlag(on) {
    await api(`admin/users/${user.id}`, {
      method: 'PATCH',
      body: { trusted_contributor: on },
    });
    onChange({ trusted_contributor: on });
  }

  async function applyScope() {
    const next = pendingScope;
    if (!next || next === scope) return;
    try {
      if (next === 'all') {
        // The individual grants are kept. They do nothing while the flag is
        // set, and they are the list this person returns to if an admin
        // later narrows them: clearing it would drop them to no trust at
        // all until somebody rebuilt it by hand.
        await setTrustedFlag(true);
        stopChoosingPatches();
        showToast('Trusted on every unclaimed patch', 'success');
      } else if (next === 'patches') {
        // Only reachable from quilt-wide: from nothing it opens the picker.
        await setTrustedFlag(false);
        showToast('Narrowed to chosen patches', 'success');
        if (grants.length === 0) {
          choosingPatches = true;
          startTrustPatches();
        }
      } else {
        await revokeAllTrust();
      }
      pendingScope = '';
    } catch (e) {
      showToast(e.message, 'error');
    }
  }

  // "No" means nowhere: the flag and every individual grant. Each grant is
  // its own request, so one that fails partway leaves the later ones held:
  // the card shows what the server still holds, and the admin can ask again.
  async function revokeAllTrust() {
    if (user.trusted_contributor) await setTrustedFlag(false);
    const held = [...grants];
    let left = held;
    try {
      for (const node of held) {
        await api(`admin/users/${user.id}/trusted-patches/${node.id}`, { method: 'DELETE' });
        left = left.filter((n) => n.id !== node.id);
      }
    } finally {
      if (left.length !== held.length) onChange({ trusted_nodes: left });
    }
    stopChoosingPatches();
    showToast('Trust revoked', 'success');
  }

  // The per-patch grant: the same standing on one unclaimed patch and
  // nothing else
  // (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md).
  let grants = $derived(user.trusted_nodes || []);

  // A person can hold dozens. The first few say what kind of list it is;
  // the rest open on request, so the card stays a card.
  const GRANTS_SHOWN = 6;
  let allGrantsShown = $state(false);
  let shownGrants = $derived(allGrantsShown ? grants : grants.slice(0, GRANTS_SHOWN));

  let addingTrust = $state(false);
  let addTrustSelected = $state([]);
  let savingTrustPatches = $state(false);

  function startTrustPatches() {
    addingTrust = true;
    addTrustSelected = [];
  }

  function cancelTrustPatches() {
    addingTrust = false;
    addTrustSelected = [];
    // Backing out of the picker with nothing granted is back to "No".
    if (grants.length === 0) choosingPatches = false;
  }

  async function saveTrustPatches() {
    if (addTrustSelected.length === 0) {
      showToast('Pick at least one patch.', 'error');
      return;
    }
    savingTrustPatches = true;
    // Each grant is its own request, so one that fails partway leaves the
    // earlier ones granted: the card shows what the server now holds.
    const granted = [];
    try {
      for (const node of addTrustSelected) {
        await api(`admin/users/${user.id}/trusted-patches`, {
          method: 'POST',
          body: { node_id: node.id },
        });
        granted.push(node);
      }
      showToast(
        addTrustSelected.length === 1
          ? `Trusted on ${addTrustSelected[0].name}`
          : `Trusted on ${addTrustSelected.length} patches`,
        'success'
      );
      cancelTrustPatches();
    } catch (e) {
      showToast(e.message, 'error');
    } finally {
      savingTrustPatches = false;
      if (granted.length > 0) {
        const added = granted
          .filter((n) => !grants.some((h) => h.id === n.id))
          .map(({ id, slug, name }) => ({ id, slug, name }));
        onChange({ trusted_nodes: [...grants, ...added] });
      }
    }
  }

  async function revokeTrustedPatch(node) {
    try {
      await api(`admin/users/${user.id}/trusted-patches/${node.id}`, { method: 'DELETE' });
      showToast(`Trust on ${node.name} revoked`, 'success');
      onChange({ trusted_nodes: grants.filter((n) => n.id !== node.id) });
    } catch (e) {
      showToast(e.message, 'error');
    }
  }

  // ---- Account ------------------------------------------------------------
  async function toggleSuspension() {
    try {
      await api(`admin/users/${user.id}`, {
        method: 'PATCH',
        body: { suspended_at: user.suspended_at ? '' : 'now' },
      });
      showToast(user.suspended_at ? 'User unsuspended' : 'User suspended', 'success');
      onChange({ suspended_at: user.suspended_at ? null : new Date().toISOString() });
    } catch (e) {
      showToast(e.message, 'error');
    }
  }
</script>

<section class="lt-card admin-card" aria-labelledby="admin-card-title">
  <div class="admin-card-head">
    <h2 id="admin-card-title">Administration</h2>
    <a
      href="/admin/users"
      class="all-users"
      onclick={(e) => { e.preventDefault(); navigate('/admin/users'); }}
    >All users</a>
  </div>
  <p class="lt-muted admin-card-note">Only instance admins see this.</p>

  <PasskeyNotice show={!hasPasskey} action="promote someone to instance admin or set their email address" />

  <div class="lt-setting">
    {#if editingEmail}
      <form class="email-edit" onsubmit={(e) => { e.preventDefault(); saveEmail(); }}>
        <label class="setting-name" for="admin-email-{user.id}">Email</label>
        <!-- svelte-ignore a11y_autofocus -->
        <input
          id="admin-email-{user.id}"
          class="lt-field"
          type="email"
          autofocus
          bind:value={emailDraft}
          placeholder="name@example.com"
          onkeydown={(e) => { if (e.key === 'Escape') cancelEmailEdit(); }}
        />
        <div class="lt-actions">
          <button type="submit" class="lt-btn lt-btn-primary lt-btn-sm" disabled={savingEmail || !emailDraft.trim()}>
            {savingEmail ? 'Saving...' : 'Save'}
          </button>
          <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={cancelEmailEdit}>
            Cancel
          </button>
        </div>
      </form>
    {:else}
      <div>
        <div class="setting-name">Email</div>
        <div class="setting-value email-address" class:lt-muted={!user.email}>{user.email || 'No email'}</div>
      </div>
      <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={startEmailEdit}>
        {user.email ? 'Change' : 'Set'}
      </button>
    {/if}
  </div>

  <div class="lt-setting">
    <label class="setting-name" for="admin-role-{user.id}">Instance role</label>
    <div class="lt-actions">
      {#if pendingRole}
        <ConfirmAction
          label="Change role"
          confirmLabel="Yes, change role"
            onConfirm={setRole}
        />
      {/if}
      <select
        id="admin-role-{user.id}"
        class="lt-field role-select" data-density="compact"
        value={pendingRole || user.role}
        onchange={(e) => handleRoleSelect(e.target.value)}
      >
        <option value="member">Member</option>
        <option value="admin">Admin</option>
      </select>
    </div>
  </div>

  <div class="lt-setting">
    <div>
      <label class="setting-name" for="admin-trust-{user.id}">Trusted contributor</label>
      <div class="setting-value lt-muted">Adds events on unclaimed patches without review. Trusted on every unclaimed patch, the patches they suggest are also listed without review.</div>
    </div>
    <div class="lt-actions">
      {#if pendingScope === 'all'}
        <ConfirmAction label="Grant" confirmLabel="Yes, grant" onConfirm={applyScope} />
      {:else if pendingScope === 'patches'}
        <ConfirmAction label="Narrow" confirmLabel="Yes, narrow" onConfirm={applyScope} />
      {:else if pendingScope === 'none'}
        <ConfirmAction
          label={scope === 'patches'
            ? (grants.length === 1 ? 'Revoke on 1 patch' : `Revoke on ${grants.length} patches`)
            : 'Revoke'}
          confirmLabel="Yes, revoke"
          onConfirm={applyScope}
        />
      {/if}
      <select
        id="admin-trust-{user.id}"
        class="lt-field trust-select" data-density="compact"
        value={shownScope}
        onchange={(e) => handleScopeSelect(e.target.value)}
      >
        <option value="none">No</option>
        <option value="patches">On chosen patches</option>
        <option value="all">On every unclaimed patch</option>
      </select>
    </div>
    {#if listShown}
      <div class="trust-patches">
        <div class="patch-grants">
          {#each shownGrants as node (node.id)}
            <span class="patch-grant">
              {node.name}
              <button
                type="button"
                class="grant-remove"
                title="Revoke"
                aria-label="Revoke trust on {node.name}"
                onclick={() => revokeTrustedPatch(node)}
              >×</button>
            </span>
          {/each}
          {#if grants.length > GRANTS_SHOWN}
            <button
              type="button"
              class="lt-btn lt-btn-link grants-more"
              aria-expanded={allGrantsShown}
              onclick={() => { allGrantsShown = !allGrantsShown; }}
            >
              {allGrantsShown ? 'Show fewer' : `${grants.length - GRANTS_SHOWN} more`}
            </button>
          {/if}
          {#if !addingTrust}
            <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={startTrustPatches}>
              Add a patch
            </button>
          {/if}
        </div>
        {#if addingTrust}
          <div class="patch-grant-add">
            <TrustScopePicker
              bind:selected={addTrustSelected}
              allowAll={false}
              disabled={savingTrustPatches}
              label="Patches"
            />
            <div class="lt-actions">
              <button
                class="lt-btn lt-btn-primary lt-btn-sm"
                disabled={savingTrustPatches || addTrustSelected.length === 0}
                onclick={saveTrustPatches}
              >{savingTrustPatches ? 'Saving...' : 'Grant'}</button>
              <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={cancelTrustPatches}>Cancel</button>
            </div>
          </div>
        {/if}
      </div>
    {/if}
  </div>

  <div class="lt-setting">
    <div>
      <div class="setting-name">Account</div>
      <div class="setting-value account-state">
        {#if user.suspended_at}
          <span class="lt-pill lt-tone-error">Suspended</span>
        {:else}
          <span class="lt-pill lt-tone-success">Active</span>
        {/if}
        <span class="lt-muted">Joined {formatDay(user.created_at)}</span>
      </div>
    </div>
    <!-- Nobody suspends the account they are signed in with: it would end
         the session that could undo it. -->
    {#if user.suspended_at}
      <ConfirmAction
        label="Unsuspend"
        confirmLabel="Yes, unsuspend"
        variant="warning"
        onConfirm={toggleSuspension}
      />
    {:else if !isSelf}
      <ConfirmAction
        label="Suspend"
        confirmLabel="Yes, suspend"
        variant="danger"
        onConfirm={toggleSuspension}
      />
    {/if}
  </div>
</section>

<style>
  /* The rest of the profile is centered; this is a form and reads from the
     left. */
  .admin-card {
    text-align: left;
    margin-bottom: 1.5rem;
  }

  .admin-card-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 1rem;
  }

  .admin-card-head h2 {
    margin: 0;
    font-size: 1rem;
  }

  .all-users {
    font-size: 0.85rem;
  }

  .admin-card-note {
    margin: 0.15rem 0 0.5rem;
    font-size: 0.82rem;
  }

  .setting-name {
    display: block;
    font-size: 0.8rem;
    font-weight: 500;
    color: var(--color-text-muted);
  }

  .setting-value {
    margin-top: 0.15rem;
    font-size: 0.92rem;
  }

  .email-address {
    overflow-wrap: anywhere;
  }

  /* The open email field takes the whole row. */
  .email-edit {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    width: 100%;
  }

  .role-select,
  .trust-select {
    width: auto;
  }

  /* The chosen patches sit under the row, across the card. */
  .trust-patches {
    flex: 1 1 100%;
    min-width: 0;
  }

  .account-state {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }

  .patch-grants {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.3rem;
  }

  .patch-grant {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    padding: 0.15rem 0.45rem;
    border: 1px solid var(--color-border);
    border-radius: 999px;
    font-size: 0.78rem;
    white-space: nowrap;
  }

  .grant-remove {
    border: none;
    background: none;
    padding: 0;
    color: inherit;
    cursor: pointer;
    font-size: 0.85rem;
    line-height: 1;
    opacity: 0.75;
  }

  .grant-remove:hover {
    opacity: 1;
  }

  .grants-more {
    font-size: 0.78rem;
  }

  .patch-grant-add {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    margin-top: 0.5rem;
  }

  @media (pointer: coarse) {
    .patch-grant {
      padding: 0.3rem 0.3rem 0.3rem 0.6rem;
      font-size: 0.8rem;
    }

    .grant-remove {
      min-width: 32px;
      min-height: 32px;
      margin: -0.3rem 0;
    }
  }
</style>
