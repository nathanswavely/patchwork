<script>
  import { api } from '../lib/api.js';
  import { allPages } from '../lib/pages.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { adminInboxChanged } from '../stores/adminInbox.svelte.js';
  import { navigate } from '../stores/router.svelte.js';
  import Skeleton from '../components/Skeleton.svelte';
  import TagPicker from '../components/TagPicker.svelte';
  import { formatDay as formatDate } from '../lib/datetime.js';
  import { isNarrow } from '../stores/viewport.svelte.js';

  let narrow = $derived(isNarrow());

  // Rejecting takes two steps everywhere: the first opens the note to the
  // suggester beside a second Reject, the way event submissions work. One
  // tap on Reject used to refuse the patch outright.
  let decliningId = $state('');

  // On a phone the tag picker (every tag on the quilt, as chips) stays
  // folded to the chosen tags until the reviewer asks to change them.
  let editingTags = $state({});

  let submissions = $state([]);
  let loading = $state(true);

  $effect(() => { loadSubmissions(); });

  // Trust anchor for self-service claims (docs/adr/030): suggested from the
  // submitter's website, but only applied because the reviewing admin says so.
  let domainInputs = $state({});
  // Tags start as what the submitter picked; the reviewer can correct them
  // before approving, and whatever is here is what the patch gets.
  let tagInputs = $state({});
  // Two second judgements the approval carries, checked by default and read
  // before the click rather than applied silently (docs/adr/2026-09-18-
  // trust-has-a-scope-and-a-suggestion-carries-its-calendar, decisions 3
  // and 6). Approving the listing is the first judgement; letting its
  // suggester keep its calendar unreviewed is the second.
  let grantTrustInputs = $state({});
  let attachFeedInputs = $state({});
  // Whether the place is a nonprofit (#448): starts as the suggester's
  // answer, and the reviewer may correct it the way they correct the tags.
  let nonprofitInputs = $state({});
  // The rejection note is shown to the suggester now, not only written to
  // the audit log (decision 8).
  let noteInputs = $state({});

  function submitterName(sub) {
    return sub.submitter_display_name || sub.submitter_username || 'the suggester';
  }

  async function loadSubmissions() {
    loading = true;
    try {
      // The whole queue: a review page that shows the first twenty leaves
      // the rest unreviewed with nothing to say they exist.
      submissions = await allPages('admin/submissions');
      const inputs = {};
      const tags = {};
      const trust = {};
      const feeds = {};
      const notes = {};
      const nonprofits = {};
      for (const sub of submissions) {
        inputs[sub.id] = sub.suggested_verification_domain || '';
        tags[sub.id] = sub.tags || [];
        trust[sub.id] = true;
        feeds[sub.id] = true;
        notes[sub.id] = '';
        nonprofits[sub.id] = sub.nonprofit === true;
      }
      domainInputs = inputs;
      tagInputs = tags;
      grantTrustInputs = trust;
      attachFeedInputs = feeds;
      noteInputs = notes;
      nonprofitInputs = nonprofits;
    } catch {
      submissions = [];
    } finally {
      loading = false;
    }
  }

  async function handleAction(sub, action) {
    const id = sub.id;
    try {
      const body = { action };
      if (action === 'approve') {
        body.verification_domain = (domainInputs[id] || '').trim();
        body.tags = tagInputs[id] || [];
        body.grant_trust = grantTrustInputs[id] !== false;
        body.attach_feed = Boolean(sub.feed_url) && attachFeedInputs[id] !== false;
        body.nonprofit = nonprofitInputs[id] === true;
      } else {
        body.note = (noteInputs[id] || '').trim();
      }
      await api(`admin/submissions/${id}`, { method: 'PATCH', body });
      adminInboxChanged();
      showToast(action === 'approve' ? 'Submission approved' : 'Submission rejected', 'success');
      await loadSubmissions();
    } catch (e) {
      showToast(e.message || 'Failed', 'error');
    }
  }

</script>

<div class="lt-fade-in">
  <h1>Patch Submissions</h1>
  <p class="lt-muted" style="margin-bottom: 1.5rem;">Patches people have suggested.</p>

  {#if loading}
    <Skeleton lines={4} height="1rem" />
  {:else if submissions.length === 0}
    <p class="lt-muted">No pending submissions.</p>
  {:else}
    <div class="submission-list">
      {#each submissions as sub (sub.id)}
        <div class="submission-card lt-card">
          <div class="sub-header">
            <h3>{sub.name}</h3>
            <span class="lt-muted">{formatDate(sub.created_at)}</span>
          </div>
          {#if sub.description}
            <p class="sub-desc">{sub.description}</p>
          {/if}
          {#if sub.website}
            <p class="sub-website"><a href={sub.website} target="_blank" rel="noopener">{sub.website}</a></p>
          {/if}
          {#if sub.feed_url}
            <p class="sub-feed">
              <a href={sub.feed_url} target="_blank" rel="noopener">{sub.feed_url}</a>
              <span class="lt-muted">{sub.feed_upcoming_count} {sub.feed_upcoming_count === 1 ? 'upcoming event' : 'upcoming events'} found when it was suggested</span>
            </p>
          {/if}
          <div class="sub-tags">
            <span class="lt-label">Tags</span>
            {#if narrow && !editingTags[sub.id]}
              <div class="tag-summary">
                {#each tagInputs[sub.id] || [] as name (name)}
                  <span class="lt-pill">{name}</span>
                {/each}
                <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { editingTags[sub.id] = true; }}>Edit</button>
              </div>
            {:else}
              <TagPicker bind:selected={tagInputs[sub.id]} />
            {/if}
            <span class="lt-hint">The submitter's picks.</span>
            {#if sub.missing_tags}
              <p class="sub-missing-tags">
                <span class="lt-label">Couldn't find</span>
                <span>{sub.missing_tags}</span>
              </p>
              <span class="lt-hint">In the submitter's words. Add a tag above if the quilt should have it.</span>
            {/if}
          </div>
          <div class="sub-nonprofit">
            <label class="lt-check">
              <input type="checkbox" bind:checked={nonprofitInputs[sub.id]} />
              Nonprofit organisation
            </label>
            <span class="lt-hint">{sub.nonprofit ? 'The submitter says it is one.' : "The submitter didn't say it is one."}</span>
          </div>
          <div class="sub-meta lt-muted">
            Submitted by {sub.submitter_display_name || sub.submitter_username || 'unknown'}
            {#if sub.submitter_trusted}
              <span>{' · '}A trusted contributor.</span>
            {/if}
            {#if sub.submitter_added_count > 0 && sub.submitter_username}
              <span>{' · '}<a href="/users/{sub.submitter_username}" onclick={(e) => { e.preventDefault(); navigate(`/users/${sub.submitter_username}`); }}>{sub.submitter_added_count === 1 ? '1 patch they added is on the quilt' : `${sub.submitter_added_count} patches they added are on the quilt`}</a></span>
            {/if}
          </div>
          <div class="sub-domain">
            <label class="lt-label" for="vd-{sub.id}">Verified domain for claims</label>
            <input
              class="lt-field"
              id="vd-{sub.id}"
              type="text"
              placeholder="none (admin review only)"
              bind:value={domainInputs[sub.id]}
            />
            <span class="lt-hint">Owners prove control of this domain to claim the patch. Leave empty if you can't vouch for it.</span>
          </div>
          <div class="sub-grants">
            <label class="lt-check grant-line">
              <input type="checkbox" bind:checked={grantTrustInputs[sub.id]} />
              Let {submitterName(sub)} add events here without review until it is claimed
            </label>
            <p class="lt-hint grant-hint">A per-patch trusted-contributor grant. Revocable from Users.</p>
            {#if sub.feed_url}
              <label class="lt-check grant-line">
                <input type="checkbox" bind:checked={attachFeedInputs[sub.id]} />
                Attach the events feed
              </label>
            {/if}
          </div>
          {#if decliningId === sub.id}
            <div class="decline-form">
              <div class="sub-note">
                <label class="lt-label" for="note-{sub.id}">Note to the suggester (optional)</label>
                <textarea
                  class="lt-field"
                  id="note-{sub.id}"
                  rows="2"
                  placeholder="Why this one isn't joining the quilt"
                  bind:value={noteInputs[sub.id]}
                ></textarea>
                <span class="lt-hint">Sent with a rejection. Approvals don't carry it.</span>
              </div>
              <div class="sub-actions">
                <button class="lt-btn lt-btn-danger lt-btn-sm" onclick={() => handleAction(sub, 'reject')}>Reject</button>
                <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => { decliningId = ''; }}>Cancel</button>
              </div>
            </div>
          {:else}
            <div class="sub-actions">
              <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={() => handleAction(sub, 'approve')}>Approve</button>
              <button class="lt-btn lt-btn-danger lt-btn-sm" onclick={() => { decliningId = sub.id; }}>Reject</button>
            </div>
          {/if}
        </div>
      {/each}
    </div>
  {/if}
</div>

<style>
  h1 {
    font-size: 1.2rem;
    margin-bottom: 0.25rem;
  }

  .submission-list {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .sub-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 0.35rem;
  }

  .sub-header h3 {
    font-size: 1rem;
  }

  .sub-desc {
    font-size: 0.88rem;
    color: var(--color-text-muted);
    margin-bottom: 0.5rem;
  }

  .sub-website {
    font-size: 0.82rem;
    margin-bottom: 0.5rem;
  }

  .sub-tags,
  .sub-nonprofit {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    margin-bottom: 0.5rem;
  }

  .sub-meta {
    font-size: 0.78rem;
    margin-bottom: 0.5rem;
  }

  .sub-domain {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    margin-bottom: 0.65rem;
  }

  .sub-domain input {
    max-width: 320px;
  }

  .sub-feed {
    font-size: 0.82rem;
    margin-bottom: 0.5rem;
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
    align-items: baseline;
  }

  .sub-missing-tags {
    margin: 0.25rem 0 0;
    font-size: 0.85rem;
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
    align-items: baseline;
  }

  .sub-feed .lt-muted {
    font-size: 0.72rem;
  }

  .sub-grants {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    margin-bottom: 0.65rem;
  }

  .grant-line {
    font-size: 0.82rem;
  }

  .grant-line input[type="checkbox"] {
    width: 1rem;
    height: 1rem;
  }

  .grant-hint {
    margin: 0 0 0.15rem 1.5rem;
  }

  .sub-note {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    margin-bottom: 0.65rem;
  }

  .sub-note textarea {
    max-width: 420px;
    font-size: 0.85rem;
  }

  .sub-actions {
    display: flex;
    gap: 0.5rem;
  }

  .sub-actions {
    flex-wrap: wrap;
  }

  .decline-form .sub-note textarea {
    max-width: none;
  }

  .tag-summary {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.35rem;
  }

  /* A phone: the decision comes right after what is being decided. Each
     option below it already holds a complete answer (trust and the feed
     default on, the domain pre-filled), so Approve alone is a whole
     decision; adjusting is further down for the cards that need it. */
  @media (max-width: 640px) {
    .submission-card {
      display: flex;
      flex-direction: column;
    }

    .submission-card > .sub-actions,
    .submission-card > .decline-form {
      order: 1;
      margin-bottom: 0.75rem;
    }

    .submission-card > .sub-tags,
    .submission-card > .sub-nonprofit,
    .submission-card > .sub-domain,
    .submission-card > .sub-grants {
      order: 2;
    }
  }
</style>
