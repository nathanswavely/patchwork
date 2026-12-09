<script>
  /**
   * You in this patch (GitHub issue 567): one sheet holding everything a
   * person controls about themselves in one patch. The name they go by
   * there, whether the membership is listed, what the patch may tell them,
   * what contact it can read, a title they may hand back, and the way out.
   *
   * It replaced a row of pills in Settings, My Patches, where each pill was
   * a status label and a button at once and its editor unfolded in the
   * middle of a long list. The sheet opens from the patch itself (the
   * standing menu) and from that list, and is the same component in both.
   *
   * The preview at the top is the member list's own row for this person,
   * drawn the way PatchMembers draws it, so what the name field does is
   * shown and not described.
   *
   * Every control writes when it is changed. There is no Save for the sheet
   * as a whole, because each of these is its own switch with its own
   * endpoint and none of them waits on another. The exception is the
   * contact set, which is replaced whole (docs/adr/083) and so keeps its
   * own Save.
   *
   * `membership` is a row of me/nodes and is updated in place, so the list
   * or menu that opened the sheet shows the change without reloading. The
   * exit is the caller's (`onLeave`): leaving, unfollowing and their toasts
   * already exist where the sheet is mounted.
   */
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { getUser } from '../stores/auth.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { CONTACT_KIND_WORD } from '../lib/contactItems.js';
  import Modal from './Modal.svelte';
  import ConfirmAction from './ConfirmAction.svelte';
  import PatchNotificationLevel from './PatchNotificationLevel.svelte';

  let {
    open = false,
    onClose = () => {},
    membership = null,
    onLeave = async () => {},
    onLevelChange = () => {},
    onChanged = () => {},
  } = $props();

  // Whether anything the page behind the sheet may be showing was changed
  // (the name, the listing, a title). Told to the caller once, on close, so
  // a member list under the sheet is not redrawn on every keystroke's save.
  let dirty = $state(false);

  function close() {
    if (dirty) {
      dirty = false;
      onChanged();
    }
    onClose();
  }

  let user = $derived(getUser());
  let m = $derived(membership);
  let patchName = $derived(m?.node_name || m?.node_slug || '');
  // A follower holds no name, listing, contact or title in a patch: those
  // belong to a membership. Theirs is the notification setting and the exit.
  let inRoom = $derived(m?.status === 'active' && (m?.role === 'member' || m?.role === 'admin'));
  let accountName = $derived(user?.display_name || user?.username || '');

  // --- Name here ---
  let nameValue = $state('');
  let nameBusy = $state(false);
  let nameError = $state('');
  let nameSaved = $state(false);

  // --- Listing ---
  // '' until the patch answers: the note then says only what is certain.
  let publicMemberList = $state('');
  let listingBusy = $state(false);
  let listingNote = $derived(
    publicMemberList === 'everyone'
      ? "On your profile and on this patch's public member list."
      : publicMemberList === 'admins'
        ? 'On your profile. This patch publishes only its admins.'
        : publicMemberList === 'nobody'
          ? 'On your profile. This patch does not publish its member list.'
          : 'On your profile.'
  );

  // --- Contact ---
  let myItems = $state([]);
  let cardEmpty = $derived(myItems.length === 0);
  let sharingOpen = $state(false);
  let sharingIds = $state([]);
  let sharingBusy = $state(false);

  // Reset on every open, and when the sheet is pointed at another patch.
  $effect(() => {
    if (!open || !m) return;
    nameValue = m.patch_name || '';
    nameError = '';
    nameSaved = false;
    sharingOpen = false;
    if (inRoom) {
      loadMemberListSetting(m.node_slug);
      loadItems();
    }
  });

  async function loadMemberListSetting(slug) {
    publicMemberList = '';
    try {
      const data = await api(`nodes/${slug}`);
      publicMemberList = (data.node || data).public_member_list || '';
    } catch {
      publicMemberList = '';
    }
  }

  async function loadItems() {
    try {
      const data = await api('users/me/contact-items');
      myItems = data.items || [];
    } catch {
      myItems = [];
    }
  }

  // What the preview shows: the typed name while it is being typed, so the
  // row answers the field before anything is saved.
  let shownName = $derived(nameValue.trim() || accountName);
  let goesByAnother = $derived(!!nameValue.trim());

  // Saved on blur and on Enter. A refusal is said under the field, in the
  // server's words, and the field keeps what was typed so it can be mended.
  async function saveName() {
    if (!m || nameBusy) return;
    const next = nameValue.trim();
    if (next === (m.patch_name || '')) {
      nameError = '';
      return;
    }
    nameBusy = true;
    nameError = '';
    nameSaved = false;
    try {
      const data = await api(`users/me/memberships/${m.node_id}`, {
        method: 'PATCH',
        body: { patch_name: next },
      });
      m.patch_name = data.patch_name || '';
      nameValue = m.patch_name;
      nameSaved = true;
      dirty = true;
    } catch (e) {
      nameError = e.message || 'Could not save the name';
    } finally {
      nameBusy = false;
    }
  }

  function useAccountName() {
    nameValue = '';
    saveName();
  }

  // One switch, both directions: hiding a membership removes it from the
  // profile and from the patch's public member list. Its admins and members
  // still see the person (docs/adr/006).
  async function toggleListed() {
    if (!m || listingBusy) return;
    listingBusy = true;
    try {
      await api(`users/me/memberships/${m.node_id}`, {
        method: 'PATCH',
        body: { visible: !m.visible },
      });
      m.visible = !m.visible;
      dirty = true;
    } catch (e) {
      showToast(e.message || 'Could not change the listing', 'error');
    } finally {
      listingBusy = false;
    }
  }

  async function openSharing() {
    sharingIds = [];
    try {
      const data = await api(`nodes/${m.node_slug}/contact-shares`);
      sharingIds = (data.items || []).filter((it) => it.shared).map((it) => it.id);
      sharingOpen = true;
    } catch (e) {
      showToast(e.message || 'Could not load contact sharing', 'error');
    }
  }

  function toggleSharingId(id) {
    sharingIds = sharingIds.includes(id)
      ? sharingIds.filter((x) => x !== id)
      : [...sharingIds, id];
  }

  // The whole set, replaced: a partial update of a disclosure set is a
  // request to get it half-applied.
  async function saveSharing() {
    sharingBusy = true;
    try {
      await api(`nodes/${m.node_slug}/contact-shares`, {
        method: 'PUT',
        body: { item_ids: sharingIds },
      });
      m.contact_items_shared = sharingIds.length;
      sharingOpen = false;
    } catch (e) {
      showToast(e.message || 'Could not change contact sharing', 'error');
    } finally {
      sharingBusy = false;
    }
  }

  // A title is given by a patch's admins and is the holder's to remove
  // (GitHub issue 551). Nothing here can set one.
  async function removeTitle() {
    try {
      await api(`users/me/memberships/${m.node_id}`, { method: 'PATCH', body: { title: '' } });
      m.title = '';
      // Removing sticks: the patch's admins cannot give another until this
      // person allows it, here, where they removed it.
      m.title_declined = true;
      dirty = true;
    } catch (e) {
      showToast(e.message || 'Could not remove the title', 'error');
    }
  }

  async function allowTitle() {
    try {
      await api(`users/me/memberships/${m.node_id}`, { method: 'PATCH', body: { allow_title: true } });
      m.title_declined = false;
      dirty = true;
    } catch (e) {
      showToast(e.message || 'Could not allow a title', 'error');
    }
  }

  async function leave() {
    dirty = false;
    await onLeave(m);
    onClose();
  }

  function goToProfile(e) {
    e.preventDefault();
    close();
    navigate('/settings');
  }
</script>

<Modal open={open && !!m} label="You in {patchName}" onClose={close}>
  {#snippet children()}
    <h2 class="you-title">You in {patchName}</h2>

    {#if inRoom}
      <p class="you-label">How others here see you</p>
      <div class="you-preview">
        <span class="you-avatar" aria-hidden="true">{(shownName || '?').slice(0, 1).toUpperCase()}</span>
        <span class="you-preview-main">
          <span class="you-preview-name">
            <strong>{shownName}</strong>
            {#if goesByAnother}
              <span class="lt-muted">@{user?.username}</span>
            {/if}
          </span>
          <span class="you-preview-marks">
            <span class="lt-pill">{m.role}</span>
            {#if m.title}
              <span class="lt-pill you-title-mark">{m.title}</span>
            {/if}
          </span>
        </span>
      </div>
      {#if !m.visible}
        <p class="lt-muted you-note">Hidden from your profile and the public member list. This patch's admins and members still see this.</p>
      {/if}

      <div class="you-block">
        <label class="lt-label" for="you-name-{m.node_id}">Name here</label>
        <input
          class="lt-field"
          id="you-name-{m.node_id}"
          type="text"
          maxlength="50"
          placeholder={accountName}
          bind:value={nameValue}
          disabled={nameBusy}
          aria-describedby="you-name-says-{m.node_id}"
          onblur={saveName}
          onkeydown={(e) => { if (e.key === 'Enter') { e.preventDefault(); saveName(); } }}
          oninput={() => { nameSaved = false; nameError = ''; }}
        />
        <p class="you-note" id="you-name-says-{m.node_id}">
          {#if nameError}
            <span class="lt-error-text">{nameError}</span>
          {:else if nameSaved}
            <span class="lt-success-text">Saved.</span>
          {:else}
            <span class="lt-muted">Only this patch shows it. It still links to your profile. Leave it empty to use your account's name.</span>
          {/if}
        </p>
        {#if m.patch_name}
          <button class="lt-btn lt-btn-link lt-btn-sm" type="button" disabled={nameBusy} onclick={useAccountName}>Use my account's name</button>
        {/if}
      </div>

      <div class="you-row">
        <label class="lt-check">
          <input type="checkbox" checked={m.visible} disabled={listingBusy} onchange={toggleListed} />
          <span>List me publicly as a member</span>
        </label>
        <p class="lt-muted you-note">{listingNote} Its admins and members see you either way.</p>
      </div>
    {/if}

    <div class="you-row">
      <p class="you-heading">Notifications</p>
      <PatchNotificationLevel slug={m.node_slug} patchName={patchName} onchange={(level) => onLevelChange(m, level)} />
    </div>

    {#if inRoom}
      <div class="you-row">
        <div class="you-split">
          <div>
            <p class="you-heading">Contact shared here</p>
            <p class="lt-muted you-note">
              {#if cardEmpty}
                Your contact card is empty. Add to it under
                <a href="/settings" onclick={goToProfile}>Profile</a>.
              {:else if m.contact_items_shared > 0}
                {m.contact_items_shared === 1 ? '1 item' : `${m.contact_items_shared} items`}, read by this patch's admins and members.
              {:else}
                Nothing. This patch cannot reach you.
              {/if}
            </p>
          </div>
          {#if !cardEmpty && !sharingOpen}
            <button class="lt-btn lt-btn-sm" type="button" onclick={openSharing}>Choose</button>
          {/if}
        </div>
        {#if sharingOpen}
          <ul class="you-contact-list">
            {#each myItems as it (it.id)}
              <li>
                <label class="lt-check">
                  <input
                    type="checkbox"
                    checked={sharingIds.includes(it.id)}
                    disabled={sharingBusy}
                    onchange={() => toggleSharingId(it.id)}
                  />
                  <span>
                    <strong>{CONTACT_KIND_WORD[it.kind] || it.kind}</strong>
                    {' '}{it.value}{#if it.label}<span class="lt-muted">{' · '}{it.label}</span>{/if}
                  </span>
                </label>
              </li>
            {/each}
          </ul>
          <p class="lt-muted you-note">Its admins and members see what you tick, including anyone who joins later. Its followers never do.</p>
          <div class="you-actions">
            <button class="lt-btn lt-btn-primary lt-btn-sm" type="button" disabled={sharingBusy} onclick={saveSharing}>Save</button>
            <button class="lt-btn lt-btn-sm" type="button" disabled={sharingBusy} onclick={() => (sharingOpen = false)}>Cancel</button>
          </div>
        {/if}
      </div>

      {#if m.title}
        <div class="you-row you-split">
          <div>
            <p class="you-heading">Title: {m.title}</p>
            <p class="lt-muted you-note">Given by this patch's admins. It is a label and carries no powers.</p>
          </div>
          <ConfirmAction label="Remove" confirmLabel="Remove title" variant="default" onConfirm={removeTitle} />
        </div>
      {:else if m.title_declined}
        <div class="you-row you-split">
          <div>
            <p class="you-heading">No title</p>
            <p class="lt-muted you-note">You removed the title this patch's admins gave you, so they can't give you another.</p>
          </div>
          <button class="lt-btn lt-btn-sm" type="button" onclick={allowTitle}>Allow a title</button>
        </div>
      {/if}
    {/if}

    <div class="you-row you-foot">
      <ConfirmAction
        label={m.role === 'follower' ? 'Unfollow' : 'Leave patch'}
        confirmLabel={m.role === 'follower' ? 'Unfollow' : 'Leave patch'}
        variant={m.role === 'follower' ? 'default' : 'warning'}
        onConfirm={leave}
      />
      <button class="lt-btn lt-btn-primary" type="button" onclick={close}>Done</button>
    </div>
  {/snippet}
</Modal>

<style>
  .you-title {
    font-size: 1.15rem;
    font-weight: 700;
    margin-bottom: 0.9rem;
    padding-right: 1.5rem;
  }

  .you-label {
    font-size: 0.75rem;
    color: var(--color-text-muted);
    margin: 0 0 0.35rem;
  }

  /* The member list's own row, boxed so it reads as a sample of another
     page and not as one more control. */
  .you-preview {
    display: flex;
    align-items: center;
    gap: 0.7rem;
    padding: 0.6rem 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
  }

  .you-avatar {
    flex-shrink: 0;
    width: 2.1rem;
    height: 2.1rem;
    border-radius: 50%;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-weight: 600;
    font-size: 0.9rem;
    background: var(--color-overlay);
    color: var(--color-text);
  }

  .you-preview-main {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    min-width: 0;
  }

  .you-preview-name {
    font-size: 0.92rem;
    overflow-wrap: anywhere;
  }

  .you-preview-marks {
    display: flex;
    flex-wrap: wrap;
    gap: 0.3rem;
  }

  .you-title-mark {
    font-style: italic;
  }

  .you-block {
    margin-top: 1rem;
  }

  .you-block .lt-field {
    width: 100%;
  }

  .you-row {
    margin-top: 0.9rem;
    padding-top: 0.9rem;
    border-top: 1px solid var(--color-border);
  }

  .you-heading {
    font-size: 0.88rem;
    font-weight: 600;
    margin: 0 0 0.35rem;
  }

  .you-note {
    font-size: 0.8rem;
    line-height: 1.5;
    margin: 0.25rem 0 0;
  }

  .you-note a {
    color: var(--color-primary);
  }

  .you-split {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 0.75rem;
  }

  /* A row's action keeps its words on one line; the text beside it wraps. */
  .you-split > :global(button) {
    flex-shrink: 0;
    white-space: nowrap;
  }

  .you-contact-list {
    list-style: none;
    margin: 0.6rem 0 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    font-size: 0.88rem;
  }

  .you-actions {
    display: flex;
    gap: 0.4rem;
    margin-top: 0.6rem;
  }

  /* The way out sits apart from what tunes the relationship, on the far
     side of the row from Done. */
  .you-foot {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
  }
</style>
