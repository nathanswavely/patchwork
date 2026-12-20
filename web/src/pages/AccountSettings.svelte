<script>
  import { api } from '../lib/api.js';
  import { getUser, checkAuth } from '../stores/auth.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { selectWhen } from '../lib/selectText.js';
  import { navigate, getQuery } from '../stores/router.svelte.js';
  import { ltFold } from '../lib/lt.js';
  import ContactCard from '../components/ContactCard.svelte';
  import DeleteAccountSection from '../components/DeleteAccountSection.svelte';


  let user = $derived(getUser());
  let displayName = $state('');
  // Personal discovery filter (docs/adr/037).
  let hideAmendedLinings = $state(false);
  let hideAmendedSaving = $state(false);
  // Declared AI work (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md,
  // decision 6): each person may hide it from their own discovery. There is
  // no quilt-wide equivalent.
  let hideAiWork = $state(false);
  let hideAiWorkSaving = $state(false);
  let creditAdded = $state(false);
  let creditAddedSaving = $state(false);
  let bio = $state('');
  let links = $state([]);
  let saving = $state(false);
  let saveMessage = $state('');
  let hydrated = false;

  // Landing preference (docs/adr/035): start on the whole quilt (default)
  // or on My Quilt. Saved on toggle — a single switch doesn't need a Save
  // button.
  let startOnMyQuilt = $state(false);
  let landingSaving = $state(false);

  async function setStartOnMyQuilt(value) {
    landingSaving = true;
    try {
      await api('auth/me', { method: 'PATCH', body: { start_on_my_quilt: value } });
      startOnMyQuilt = value;
      await checkAuth();
      showToast(value ? 'Patchwork will open on My Quilt' : 'Patchwork will open on the whole quilt', 'success');
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    }
    landingSaving = false;
  }

  // Steward listing (docs/adr/023): the person's own switch. Appears only
  // when this person is on the Label's stewards list — listed, or invited
  // by an instance admin and not yet accepted.
  let steward = $state(null);
  let stewardBlurb = $state('');
  let stewardSaving = $state(false);

  // A patch's menu sends a reader here for the two switches under
  // Discovery ("Hide patches like this", PatchOverflow), so the page opens
  // on them.
  function showWhenAsked(el) {
    if (getQuery().get('show') === 'discovery') el.scrollIntoView({ block: 'start' });
  }

  $effect(() => {
    api('auth/me')
      .then((me) => {
        hideAmendedLinings = !!me.hide_amended_linings;
        hideAiWork = !!me.hide_ai_work;
        creditAdded = !!me.credit_added_patches;
      })
      .catch(() => {});
  });

  async function saveHideAmended(value) {
    hideAmendedSaving = true;
    try {
      await api('auth/me', { method: 'PATCH', body: { hide_amended_linings: value } });
      hideAmendedLinings = value;
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    } finally {
      hideAmendedSaving = false;
    }
  }

  async function saveCreditAdded(value) {
    creditAddedSaving = true;
    try {
      await api('auth/me', { method: 'PATCH', body: { credit_added_patches: value } });
      creditAdded = value;
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    } finally {
      creditAddedSaving = false;
    }
  }

  async function saveHideAiWork(value) {
    hideAiWorkSaving = true;
    try {
      await api('auth/me', { method: 'PATCH', body: { hide_ai_work: value } });
      hideAiWork = value;
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    } finally {
      hideAiWorkSaving = false;
    }
  }

  $effect(() => {
    api('users/me/steward')
      .then((s) => {
        steward = s;
        stewardBlurb = s.blurb || '';
      })
      .catch(() => { steward = null; });
  });

  async function setStewardListed(listed) {
    stewardSaving = true;
    try {
      await api('users/me/steward', {
        method: 'PATCH',
        body: { listed, blurb: stewardBlurb },
      });
      steward = { ...steward, listed, blurb: stewardBlurb };
      showToast(listed
        ? 'You are listed on the Label'
        : 'You are no longer listed on the Label', 'success');
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    }
    stewardSaving = false;
  }

  async function declineSteward() {
    stewardSaving = true;
    try {
      await api('users/me/steward', { method: 'DELETE' });
      steward = { steward: false };
      showToast('Removed from the stewards list', 'info');
    } catch (e) {
      showToast(e.message || 'Failed to remove', 'error');
    }
    stewardSaving = false;
  }


  $effect(() => {
    if (user && !hydrated) {
      displayName = user.display_name || '';
      bio = user.bio || '';
      links = (user.links || []).map((l) => ({ ...l }));
      startOnMyQuilt = !!user.start_on_my_quilt;
      hydrated = true;
    }
  });


  // The moved-to pointer (docs/adr/090): where this person went, on their
  // own profile and on their AP actor. Independent of any patch — a person
  // can move without their patches, and the other way round.
  let movedTo = $state('');
  let movedSaving = $state(false);
  let movedError = $state('');

  $effect(() => {
    api('auth/me')
      .then((me) => { movedTo = me.moved_to || ''; })
      .catch(() => {});
  });

  async function saveMovedTo() {
    movedSaving = true;
    movedError = '';
    try {
      await api('auth/me', { method: 'PATCH', body: { moved_to: movedTo.trim() } });
      await checkAuth();
      showToast('Saved', 'success');
    } catch (e) {
      movedError = e.message || 'Could not save that link';
    } finally {
      movedSaving = false;
    }
  }

  function addLink() {
    links = [...links, { url: '', label: '' }];
  }

  function removeLink(i) {
    links = links.filter((_, idx) => idx !== i);
  }

  // Personal feed (docs/adr/031): one calendar of everything on My
  // Quilt, subscribed by secret URL. The URL is shown once — only its
  // hash is stored — and regenerating revokes the old one.
  let feedEnabled = $state(false);
  let feedUrl = $state('');
  let feedBusy = $state(false);

  $effect(() => {
    api('users/me/feed-secret')
      .then((s) => { feedEnabled = !!s.enabled; })
      .catch(() => { feedEnabled = false; });
  });

  async function generateFeed() {
    feedBusy = true;
    try {
      const res = await api('users/me/feed-secret', { method: 'POST' });
      feedUrl = res.url;
      feedCopyFailed = null;
      feedEnabled = true;
    } catch (e) {
      showToast(e.message || 'Failed to create feed', 'error');
    }
    feedBusy = false;
  }

  async function disableFeed() {
    feedBusy = true;
    try {
      await api('users/me/feed-secret', { method: 'DELETE' });
      feedEnabled = false;
      feedUrl = '';
      feedCopyFailed = null;
      showToast('Personal feed disabled', 'info');
    } catch (e) {
      showToast(e.message || 'Failed to disable feed', 'error');
    }
    feedBusy = false;
  }

  // Set when the clipboard refuses: the address is then shown whole and
  // selected, to copy by hand (F-031). It is shown only this once, so a
  // clipped one would be lost. A fresh object per failure reselects it.
  let feedCopyFailed = $state(null);

  async function copyFeedUrl() {
    try {
      await navigator.clipboard.writeText(feedUrl);
      feedCopyFailed = null;
      showToast('Copied');
    } catch {
      feedCopyFailed = { value: feedUrl };
      showToast('Copy failed. The address is selected for you to copy.', 'error');
    }
  }

  // Download my data (docs/adr/012, affordance 1): the person's own record,
  // no admin involved. Gated behind the session, so it can't be a plain link
  // — fetch it and hand the browser the blob, the way the admin export does.
  let downloadingData = $state(false);

  async function downloadMyData() {
    downloadingData = true;
    try {
      const res = await fetch('/api/v1/users/me/export', { credentials: 'same-origin' });
      if (!res.ok) {
        const body = await res.json().catch(() => null);
        throw new Error(body?.error || `Download failed (${res.status})`);
      }
      // The server names the file; fall back only if the header is missing.
      const disposition = res.headers.get('Content-Disposition') || '';
      const named = disposition.match(/filename="?([^";]+)"?/);
      const blob = await res.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = named ? named[1] : 'patchwork-my-data.json';
      a.click();
      URL.revokeObjectURL(url);
    } catch (e) {
      showToast(e.message || 'Download failed', 'error');
    }
    downloadingData = false;
  }

  // Member seamrip (docs/adr/012, affordance 2; docs/adr/089): the quilt as
  // this person can already see it, in the import format, so a fork needs
  // nobody's permission. Same shape as the download above — behind the
  // session, so the browser gets a blob rather than a link — and a zip
  // rather than one JSON file, because it is the whole archive.
  let takingSeamrip = $state(false);

  async function takeMemberSeamrip() {
    takingSeamrip = true;
    try {
      const res = await fetch('/api/v1/users/me/seamrip', { credentials: 'same-origin' });
      if (!res.ok) {
        const body = await res.json().catch(() => null);
        throw new Error(body?.error || `Download failed (${res.status})`);
      }
      const disposition = res.headers.get('Content-Disposition') || '';
      const named = disposition.match(/filename="?([^";]+)"?/);
      const blob = await res.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = named ? named[1] : 'patchwork-member-seamrip.zip';
      a.click();
      URL.revokeObjectURL(url);
    } catch (e) {
      showToast(e.message || 'Download failed', 'error');
    }
    takingSeamrip = false;
  }

  async function saveProfile() {
    saving = true;
    saveMessage = '';
    try {
      await api('auth/me', {
        method: 'PATCH',
        body: {
          display_name: displayName.trim(),
          bio: bio.trim(),
          links: links
            .map((l) => ({ url: l.url.trim(), label: l.label.trim() }))
            .filter((l) => l.url),
        },
      });
      await checkAuth();
      hydrated = false;
      saveMessage = 'Saved';
      showToast('Profile saved', 'success');
    } catch (e) {
      saveMessage = e.message || 'Failed to save';
      showToast('Something went wrong. Please try again.', 'error');
    } finally {
      saving = false;
    }
  }
</script>

<div class="lt-fade-in">
  {#if user}
    <section class="lt-section">
      <h2>Profile</h2>
      <p class="lt-muted profile-hint">
        Your <a href="/users/{user.username}" onclick={(e) => { e.preventDefault(); navigate(`/users/${user.username}`); }}>public profile</a>
        shows your name, bio, links, and the memberships you keep visible.
      </p>
      <form onsubmit={(e) => { e.preventDefault(); saveProfile(); }}>
        <div class="field">
          <label class="lt-label" for="username-display">Username</label>
          <input class="lt-field" id="username-display" type="text" value={user.username} disabled />
          <small class="lt-hint">Username cannot be changed.</small>
        </div>
        <div class="field">
          <label class="lt-label" for="display-name">Display Name</label>
          <input class="lt-field" id="display-name" type="text" bind:value={displayName} disabled={saving} />
        </div>
        <div class="field">
          <label class="lt-label" for="bio">Bio</label>
          <textarea class="lt-field" id="bio" rows="3" bind:value={bio} disabled={saving}></textarea>
        </div>
        <div class="field">
          <span class="lt-label">Links</span>
          {#each links as link, i}
            <div class="link-row">
              <input type="text" placeholder="Label" bind:value={link.label} disabled={saving} class="lt-field link-label" />
              <input type="url" placeholder="https://…" bind:value={link.url} disabled={saving} class="lt-field link-url" />
              <button type="button" class="lt-btn lt-btn-sm link-remove" onclick={() => removeLink(i)} title="Remove link">✕</button>
            </div>
          {/each}
          <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm add-link" onclick={addLink} disabled={saving}>
            Add link
          </button>
        </div>
        <div class="lt-actions field-actions">
          <button type="submit" class="lt-btn lt-btn-primary" disabled={saving}>
            {saving ? 'Saving...' : 'Save'}
          </button>
          {#if saveMessage}
            <span class={saveMessage === 'Saved' ? 'lt-success-text' : 'lt-error-text'}>
              {saveMessage}
            </span>
          {/if}
        </div>
      </form>
    </section>

    <!-- On a phone the four rare sections (moving, the two exports, deleting
         the account) fold to their headings (ltFold). Open, their
         explanations ran the page past four screens for things done once,
         if ever. -->
    <section class="lt-section">
      <details class="lt-fold" use:ltFold>
        <summary><h2>I have moved</h2></summary>
      <p class="lt-muted profile-hint">
        Point your profile at wherever you are now. Your page here keeps
        working and says where you went. This is only about you, not about
        the patches you belong to. Clear the field to undo it.
      </p>
      <form onsubmit={(e) => { e.preventDefault(); saveMovedTo(); }}>
        <div class="field">
          <label class="lt-label" for="moved-to">New address</label>
          <input
            class="lt-field"
            id="moved-to"
            type="url"
            bind:value={movedTo}
            disabled={movedSaving}
            placeholder="https://their-quilt.example.com/users/you"
          />
          {#if movedError}<small class="lt-error-text">{movedError}</small>{/if}
        </div>
        <div class="lt-actions field-actions">
          <button type="submit" class="lt-btn lt-btn-primary" disabled={movedSaving}>
            {movedSaving ? 'Saving...' : 'Save'}
          </button>
        </div>
      </form>
      </details>
    </section>

    <ContactCard />

    <section class="lt-section">
      <h2>When you open Patchwork</h2>
      <p class="lt-muted profile-hint">
        Patchwork opens on My Quilt. Switch this off to start on the whole quilt.
      </p>
      <label class="lt-check toggle-row">
        <input
          type="checkbox"
          checked={startOnMyQuilt}
          disabled={landingSaving}
          onchange={(e) => setStartOnMyQuilt(e.currentTarget.checked)}
        />
        <span>Start on My Quilt</span>
      </label>
    </section>

    <section class="lt-section discovery" use:showWhenAsked>
      <h2>Discovery</h2>
      <label class="lt-check toggle-row">
        <input
          type="checkbox"
          checked={hideAmendedLinings}
          disabled={hideAmendedSaving}
          onchange={(e) => saveHideAmended(e.target.checked)}
        />
        <span>Hide patches that amended the lining</span>
      </label>
      <p class="lt-muted profile-hint">
        Keeps patches that changed the shared community standards out of your
        quilt, search, map, and event feed. Direct links still work.
      </p>
      <label class="lt-check toggle-row">
        <input
          type="checkbox"
          checked={hideAiWork}
          disabled={hideAiWorkSaving}
          onchange={(e) => saveHideAiWork(e.target.checked)}
        />
        <span>Hide patches whose work relies on AI</span>
      </label>
      <p class="lt-muted profile-hint">
        Keeps patches whose admins say their work relies heavily on AI out of
        your quilt, search, map, and event feed. My Quilt still shows patches
        you follow. Direct links still work.
      </p>
    </section>

    <section class="lt-section">
      <h2>Credit</h2>
      <label class="lt-check toggle-row">
        <input
          type="checkbox"
          checked={creditAdded}
          disabled={creditAddedSaving}
          onchange={(e) => saveCreditAdded(e.target.checked)}
        />
        <span>Show my name on patches I add</span>
      </label>
      <p class="lt-muted profile-hint">
        Off unless you turn it on. When it is on, an unclaimed patch you added
        says "Submitted by" with your name, and your profile lists the patches you
        brought to the quilt. It never shows a count.
      </p>
    </section>

    <section class="lt-section">
      <h2>Personal feed</h2>
      <p class="lt-muted profile-hint">
        A calendar feed of every event on your My Quilt, for your calendar
        app. The address is a secret. Anyone who has it can read your feed.
      </p>
      {#if feedUrl}
        <div class="feed-url-row">
          <code class="feed-url" class:whole={feedCopyFailed} use:selectWhen={feedCopyFailed}>{feedUrl}</code>
          <button class="lt-btn lt-btn-secondary" onclick={copyFeedUrl}>Copy</button>
        </div>
        <p class="lt-muted profile-hint">
          Copy it now. This address won't be shown again, and regenerating
          replaces it.
        </p>
      {/if}
      <div class="lt-actions field-actions">
        {#if feedEnabled}
          <button class="lt-btn lt-btn-secondary" onclick={generateFeed} disabled={feedBusy}>
            Regenerate address
          </button>
          <button class="lt-btn lt-btn-secondary" onclick={disableFeed} disabled={feedBusy}>
            Disable
          </button>
        {:else}
          <button class="lt-btn lt-btn-primary" onclick={generateFeed} disabled={feedBusy}>
            Create feed
          </button>
        {/if}
      </div>
    </section>

    <section class="lt-section">
      <!-- Two downloads three inches apart, one saving a person and one
           saving the community, and the headings said neither: "if I'd
           taken the obvious-sounding one, the one called 'Download my
           data', I'd have walked away thinking I had the press's records
           and I'd have had a file with one person in it." So each heading
           now says whose data it is, and each paragraph ends by naming the
           other one (F-103). The fold around it is the phone pass's. -->
      <details class="lt-fold" use:ltFold>
        <summary><h2>Your own data</h2></summary>
      <p class="lt-muted profile-hint">
        One file with everything this quilt holds about you: your profile and
        contact card, every membership including the ones you keep hidden, the
        proposals, votes, comments, notices and events you wrote, and your
        settings. Nothing anyone else wrote, and no sign-in secrets, so it is
        safe to keep, and it will not let anyone into your account.
      </p>
      <p class="lt-muted profile-hint">
        This is about you and nobody else. For your community's own
        records, take a copy of the quilt below.
      </p>
      <div class="lt-actions field-actions">
        <button class="lt-btn lt-btn-secondary" onclick={downloadMyData} disabled={downloadingData}>
          {downloadingData ? 'Preparing...' : 'Download my data'}
        </button>
      </div>
      </details>
    </section>

    <section class="lt-section">
      <!-- "Member seamrip" as a heading did none of the work, sitting
           directly above Danger Zone: "I sat there for a good half-minute
           working out whether 'Member seamrip' meant 'rip out this member',
           as in remove me. That paragraph is doing all the work; the label
           is doing none." Plain words first, the product's own word beside
           them so somebody told to "take a seamrip" still finds it. The
           fold around it is the phone pass's. -->
      <details class="lt-fold" use:ltFold>
        <summary><h2>A copy of this quilt (seamrip)</h2></summary>
      <p class="lt-muted profile-hint">
        A copy of this quilt as you can see it, in the format a new Patchwork
        reads. It is here so a community can start again elsewhere without
        waiting for an admin. It holds every public patch on this quilt and
        the private ones you belong to, with their events, charters, member
        lists, and proposals with their votes and discussion: the same things
        those patches' pages show you. It does not hold email addresses,
        contact cards, or noticeboards. Other people travel as a name and a
        picture, so the new quilt invites everyone back and each person sets
        their own visibility there.
      </p>
      <p class="lt-muted profile-hint">
        Nothing here removes you or changes this quilt. Any Patchwork can
        read the file, so it goes to whoever sets the new one up.
      </p>
      <div class="lt-actions field-actions">
        <button class="lt-btn lt-btn-secondary" onclick={takeMemberSeamrip} disabled={takingSeamrip}>
          {takingSeamrip ? 'Preparing...' : 'Take a copy'}
        </button>
      </div>
      </details>
    </section>

    {#if steward?.steward}
      <section class="lt-section">
        <h2>Steward listing</h2>
        {#if steward.listed}
          <p class="lt-muted profile-hint">
            You're named on this quilt's <a href="/label" onclick={(e) => { e.preventDefault(); navigate('/label'); }}>Label</a>
            as one of its stewards. That listing belongs to you, and you can
            unlist yourself any time.
          </p>
        {:else}
          <p class="lt-muted profile-hint">
            An instance admin wants to name you on this quilt's
            <a href="/label" onclick={(e) => { e.preventDefault(); navigate('/label'); }}>Label</a>
            as a steward. Nothing appears until you accept, and you can
            take it back later.
          </p>
        {/if}
        <div class="field">
          <label class="lt-label" for="steward-blurb">What you look after (in your own words)</label>
          <input class="lt-field" id="steward-blurb" type="text" maxlength="200"
            placeholder="keeps the lights on and pays the bill"
            bind:value={stewardBlurb} disabled={stewardSaving} />
        </div>
        <div class="lt-actions field-actions">
          {#if steward.listed}
            <button class="lt-btn lt-btn-primary" onclick={() => setStewardListed(true)} disabled={stewardSaving}>
              Save
            </button>
            <button class="lt-btn lt-btn-secondary" onclick={() => setStewardListed(false)} disabled={stewardSaving}>
              Unlist me
            </button>
          {:else}
            <button class="lt-btn lt-btn-primary" onclick={() => setStewardListed(true)} disabled={stewardSaving}>
              Accept and list me
            </button>
            <button class="lt-btn lt-btn-secondary" onclick={declineSteward} disabled={stewardSaving}>
              Decline
            </button>
          {/if}
        </div>
      </section>
    {/if}

    <DeleteAccountSection {user} />
  {/if}
</div>

<style>
  h2 {
    font-size: 1.1rem;
    margin-bottom: 0.5rem;
  }

  .profile-hint {
    font-size: 0.85rem;
    margin-bottom: 1rem;
  }

  .toggle-row {
    gap: 0.6rem;
    font-size: 0.9rem;
    font-weight: 500;
    margin-bottom: 0.35rem;
  }

  .feed-url-row {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    margin-bottom: 0.5rem;
    min-width: 0;
  }

  .feed-url {
    font-size: 0.75rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: 1;
    min-width: 0;
  }

  /* After a refused copy: the whole address, wrapped, for selecting by hand. */
  .feed-url.whole {
    white-space: normal;
    overflow-wrap: anywhere;
    user-select: all;
  }

  form {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }

  .link-row {
    display: flex;
    gap: 0.4rem;
    align-items: center;
  }

  .link-label {
    flex: 0 0 30%;
  }

  .link-url {
    flex: 1;
  }

  .link-remove {
    flex-shrink: 0;
    border: 1px solid var(--color-border);
    background: var(--color-surface);
    color: var(--color-text-muted);
  }

  .add-link {
    align-self: flex-start;
    margin-top: 0.25rem;
  }

  .toggle-row input {
    width: 1.05rem;
    height: 1.05rem;
    accent-color: var(--color-primary);
    cursor: pointer;
  }


  /* Reached from a patch's menu: clear of the sticky header. */
  .discovery {
    scroll-margin-top: 5rem;
  }
</style>
