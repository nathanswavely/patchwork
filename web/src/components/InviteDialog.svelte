<script>
  /**
   * The Invite dialog (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md):
   * the three ways a patch's admin asks somebody in, behind the Invite
   * button on the Members page and in Roles and requests.
   *
   * Someone here is docs/adr/098's invitation by username. By email has the
   * quilt send a fixed message with a link that works once, and is offered
   * only where the quilt can send mail. Share a link is the patch's one
   * invite link. None of the three admits anybody: each asks, and the person
   * joins if they choose to, which every tab says in its own words.
   *
   * It owns its reads and writes and tells the page when something changed
   * (onChanged), so both pages' Invited lists stay true.
   */
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import {
    parseInviteEmails, inviteLinkUrl, inviteLinkNote, MAX_INVITE_EMAILS,
  } from '../lib/invitations.js';
  import Modal from './Modal.svelte';
  import SegmentedControl from './SegmentedControl.svelte';
  import ShareLink from './ShareLink.svelte';

  let {
    open = false,
    onClose = () => {},
    onChanged = () => {},
    slug = '',
    patchName = '',
  } = $props();

  let tab = $state('link');
  let loading = $state(true);
  let loadFailed = $state(false);
  let link = $state(null);
  let emailEnabled = $state(false);

  let tabs = $derived([
    { value: 'person', label: 'Someone here' },
    ...(emailEnabled ? [{ value: 'email', label: 'By email' }] : []),
    { value: 'link', label: 'Share a link' },
  ]);

  $effect(() => {
    if (open && slug) load();
  });

  function take(data) {
    link = data?.link || null;
    emailEnabled = data?.email_enabled === true;
    if (!emailEnabled && tab === 'email') tab = 'link';
  }

  async function load() {
    loading = true;
    loadFailed = false;
    try {
      take(await api(`nodes/${slug}/invites`));
    } catch {
      loadFailed = true;
    } finally {
      loading = false;
    }
  }

  // Someone here.
  let username = $state('');
  let inviting = $state(false);

  async function invitePerson(e) {
    e.preventDefault();
    const name = username.trim();
    if (!name || inviting) return;
    inviting = true;
    try {
      await api(`nodes/${slug}/invitations`, { method: 'POST', body: { username: name } });
      showToast('Invitation sent', 'success');
      username = '';
      onChanged();
    } catch (err) {
      showToast(err.message || 'Could not invite', 'error');
    } finally {
      inviting = false;
    }
  }

  // By email.
  let emailText = $state('');
  let sending = $state(false);
  let addresses = $derived(parseInviteEmails(emailText));
  let tooMany = $derived(addresses.length > MAX_INVITE_EMAILS);

  async function sendEmails(e) {
    e.preventDefault();
    if (addresses.length === 0 || tooMany || sending) return;
    sending = true;
    try {
      take(await api(`nodes/${slug}/invite-emails`, { method: 'POST', body: { emails: addresses } }));
      showToast(addresses.length === 1 ? 'Invitation sent' : 'Invitations sent', 'success');
      emailText = '';
      onChanged();
    } catch (err) {
      showToast(err.message || 'Could not send', 'error');
    } finally {
      sending = false;
    }
  }

  // Share a link.
  let days = $state(7);
  let working = $state(false);
  let confirmingNew = $state(false);
  const lifetimes = [
    { value: 1, label: '1 day' },
    { value: 7, label: '7 days' },
    { value: 30, label: '30 days' },
  ];
  let linkUrl = $derived(inviteLinkUrl(link, window.location.origin));

  async function makeLink() {
    if (working) return;
    working = true;
    try {
      take(await api(`nodes/${slug}/invite-link`, { method: 'PUT', body: { days } }));
      confirmingNew = false;
      onChanged();
    } catch (err) {
      showToast(err.message || 'Could not make the link', 'error');
    } finally {
      working = false;
    }
  }

  async function endLink() {
    if (working) return;
    working = true;
    try {
      take(await api(`nodes/${slug}/invite-link`, { method: 'DELETE' }));
      confirmingNew = false;
      showToast('Link turned off', 'success');
      onChanged();
    } catch (err) {
      showToast(err.message || 'Could not turn the link off', 'error');
    } finally {
      working = false;
    }
  }
</script>

<Modal {open} {onClose} label="Invite to {patchName || 'this patch'}">
  <div class="invite-dialog">
    <h2 class="invite-title">Invite to {patchName || 'this patch'}</h2>

    {#if loading}
      <p class="lt-muted">Loading...</p>
    {:else if loadFailed}
      <p class="lt-error-text">This didn't load.</p>
      <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={load}>Try again</button>
    {:else}
      <SegmentedControl options={tabs} value={tab} label="How to invite" onchange={(v) => { tab = v; }} />

      {#if tab === 'person'}
        <form class="invite-pane" onsubmit={invitePerson}>
          <label class="invite-label" for="invite-username">Username</label>
          <div class="invite-row">
            <input
              id="invite-username"
              class="lt-field invite-grow"
              type="text"
              placeholder="@username"
              autocomplete="off"
              autocapitalize="none"
              bind:value={username}
              disabled={inviting}
            />
            <button class="lt-btn lt-btn-primary" type="submit" disabled={inviting || !username.trim()}>Invite</button>
          </div>
          <p class="lt-muted invite-note">They're notified and join only if they accept.</p>
        </form>
      {:else if tab === 'email'}
        <form class="invite-pane" onsubmit={sendEmails}>
          <label class="invite-label" for="invite-emails">Email addresses</label>
          <textarea
            id="invite-emails"
            class="lt-field invite-emails"
            rows="4"
            placeholder="One per line"
            autocapitalize="none"
            spellcheck="false"
            bind:value={emailText}
            disabled={sending}
          ></textarea>
          {#if tooMany}
            <p class="lt-error-text invite-note">At most {MAX_INVITE_EMAILS} addresses at a time.</p>
          {/if}
          <p class="lt-muted invite-note">
            Each address gets its own link that works once and lasts 7 days. The message says who invited them and to which patch, and nothing else. They sign in or make an account, then choose whether to join.
          </p>
          <div class="invite-actions">
            <button class="lt-btn lt-btn-primary" type="submit" disabled={sending || addresses.length === 0 || tooMany}>
              {addresses.length > 1 ? `Send ${addresses.length} invitations` : 'Send invitation'}
            </button>
          </div>
        </form>
      {:else}
        <div class="invite-pane">
          {#if link}
            <ShareLink url={linkUrl} {patchName} label="Invite link to {patchName || 'this patch'}" />
            <p class="lt-muted invite-note">
              Anyone with this link can join {patchName || 'this patch'} as a member, without waiting for approval. {inviteLinkNote(link)}
            </p>
            {#if confirmingNew}
              <div class="invite-new">
                <p class="invite-note">A new link turns this one off. Anyone who has the old link will need the new one.</p>
                <SegmentedControl options={lifetimes} value={days} label="How long the new link lasts" onchange={(v) => { days = v; }} />
                <div class="invite-actions">
                  <button type="button" class="lt-btn lt-btn-ghost lt-btn-sm" onclick={() => { confirmingNew = false; }} disabled={working}>Keep this link</button>
                  <button type="button" class="lt-btn lt-btn-primary lt-btn-sm" onclick={makeLink} disabled={working}>Make a new link</button>
                </div>
              </div>
            {:else}
              <div class="invite-actions invite-actions-start">
                <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { confirmingNew = true; }} disabled={working}>Make a new link</button>
                <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={endLink} disabled={working}>Turn link off</button>
              </div>
            {/if}
          {:else}
            <p class="invite-note">
              Make one link to share in a group chat or on a flyer. Anyone who has it can join {patchName || 'this patch'} as a member, without waiting for approval, until it ends or you turn it off.
            </p>
            <span class="invite-label">The link lasts</span>
            <SegmentedControl options={lifetimes} value={days} label="How long the link lasts" onchange={(v) => { days = v; }} />
            <div class="invite-actions">
              <button type="button" class="lt-btn lt-btn-primary" onclick={makeLink} disabled={working}>Make a link</button>
            </div>
          {/if}
        </div>
      {/if}
    {/if}
  </div>
</Modal>

<style>
  /* Its own alignment: a modal declared inside a centred header inherits
     the centring (ShareLink says the same). */
  .invite-dialog {
    text-align: left;
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .invite-title {
    margin: 0;
    font-size: 1.15rem;
    padding-right: 2rem;
  }

  .invite-pane {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }

  .invite-label {
    font-size: 0.85rem;
    font-weight: 600;
  }

  .invite-row {
    display: flex;
    gap: 0.5rem;
    align-items: stretch;
  }

  .invite-grow {
    flex: 1;
    min-width: 0;
  }

  .invite-emails {
    width: 100%;
    resize: vertical;
  }

  .invite-note {
    margin: 0;
    font-size: 0.85rem;
    line-height: 1.5;
  }

  .invite-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    justify-content: flex-end;
  }

  .invite-actions-start {
    justify-content: flex-start;
  }

  .invite-new {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
  }
</style>
