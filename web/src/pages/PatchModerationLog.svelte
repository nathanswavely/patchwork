<script>
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { formatDay } from '../lib/datetime.js';

  // What this patch's admins did to keep order
  // (docs/adr/2026-12-08-a-room-can-read-what-its-admins-did-to-keep-order.md).
  // The room's, like the noticeboard (docs/adr/081): the server answers
  // everyone else with a 404, and this page only says so kindly. Nothing is
  // stored for it; every line is an act another feature already recorded.
  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let membershipRole = $derived(patch.value.membershipRole);
  let inRoom = $derived(membershipRole === 'member' || membershipRole === 'admin');

  let entries = $state([]);
  let nextCursor = $state('');
  let earliest = $state('');
  let loading = $state(true);
  let loadingMore = $state(false);
  let error = $state('');
  // A failed "Older entries" load keeps what is already on the page and says
  // so beside the button, rather than replacing the log with an error.
  let moreError = $state('');

  $effect(() => {
    if (slug && inRoom) load();
    else loading = false;
  });

  async function load(after = '') {
    if (after) {
      loadingMore = true;
      moreError = '';
    } else {
      loading = true;
      error = '';
    }
    try {
      const q = after ? `?after=${encodeURIComponent(after)}` : '';
      const data = await api(`nodes/${slug}/moderation-log${q}`);
      entries = after ? [...entries, ...(data.items || [])] : (data.items || []);
      nextCursor = data.next_cursor || '';
      earliest = data.earliest_at || '';
    } catch (e) {
      if (after) moreError = e.message || 'Could not load older entries';
      else error = e.message || 'Could not load the moderation log';
    } finally {
      loading = false;
      loadingMore = false;
    }
  }

  function who(p) {
    return p?.name || p?.username || 'Somebody';
  }

  // One sentence per entry. Something taken down never says whose it was or
  // what it said, and no line says a report was made: the point of taking a
  // thing down is that the room stops reading it, and a line saying "after a
  // report" points at whoever had been arguing.
  function line(e) {
    // An instance admin with no role here is never named (docs/adr/023);
    // the server sends no name for them, only that one acted.
    const actor = e.by_instance_admin ? 'An instance admin' : e.actor ? who(e.actor) : 'An admin';
    const subject = who(e.subject);
    switch (e.kind) {
      case 'removed':
        return e.proposal ? `The members voted to remove ${subject}.` : `${actor} removed ${subject}.`;
      case 'banned': {
        const until = e.banned_until ? ` until ${formatDay(e.banned_until)}` : '';
        return e.proposal ? `The members voted to ban ${subject}${until}.` : `${actor} banned ${subject}${until}.`;
      }
      case 'ban_lifted':
        return `${actor} lifted ${subject}’s ban.`;
      case 'ban_ended':
        return `${subject}’s ban ran out.`;
      case 'interim_ban':
        return `${actor} banned ${subject} while the members vote on removing them.`;
      case 'interim_ban_lifted':
        return `The vote on removing ${subject} did not carry, so their ban was lifted.`;
      case 'notice_removed':
        return `${actor} took down a notice.`;
      case 'reply_removed':
        return `${actor} took down a reply to a notice.`;
      case 'replies_closed':
        return `${actor} closed replies on a notice.`;
      case 'notice_labelled':
        return `${actor} marked a notice as made with AI.`;
      case 'comment_removed':
        return `${actor} took down a comment on a proposal.`;
      default:
        return '';
    }
  }

  function go(ev, href) {
    ev.preventDefault();
    navigate(href);
  }
</script>

<div class="modlog-page lt-fade-in">
  <div class="modlog-head">
    <h1>Moderation log</h1>
    <p class="lt-muted">
      What this patch’s admins did to keep order, newest first. Read by its admins and members, and nobody else.
      Anything taken down is listed without who wrote it or what it said.
    </p>
  </div>

  {#if !inRoom}
    <p class="lt-muted">The moderation log is for this patch’s members.</p>
  {:else if loading}
    <p class="lt-muted">Loading the moderation log...</p>
  {:else if error}
    <p class="lt-error-text">{error}</p>
  {:else if entries.length === 0}
    <div class="lt-empty">
      <p class="lt-empty-title">Nothing in the log.</p>
      <p class="lt-muted">No admin here has removed or banned anyone, or taken anything down, that this log can show.</p>
    </div>
  {:else}
    <ol class="entries">
      {#each entries as e (e.id)}
        <li class="entry">
          <span class="when lt-muted">{formatDay(e.at)}</span>
          <p class="what">
            {line(e)}
            {#if e.ended}<span class="mark">ended</span>{/if}
          </p>
          {#if e.proposal && (e.kind === 'comment_removed')}
            <a class="link" href="/patches/{slug}/governance/{e.proposal.id}"
              onclick={(ev) => go(ev, `/patches/${slug}/governance/${e.proposal.id}`)}>{e.proposal.title || 'The proposal'}</a>
          {:else if e.proposal}
            <a class="link" href="/patches/{slug}/governance/{e.proposal.id}"
              onclick={(ev) => go(ev, `/patches/${slug}/governance/${e.proposal.id}`)}>The vote: {e.proposal.title || 'the proposal'}</a>
          {:else if e.notice_id}
            <a class="link" href="/patches/{slug}/noticeboard/{e.notice_id}"
              onclick={(ev) => go(ev, `/patches/${slug}/noticeboard/${e.notice_id}`)}>The notice</a>
          {/if}
        </li>
      {/each}
    </ol>
    {#if nextCursor}
      <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={() => load(nextCursor)} disabled={loadingMore}>
        {loadingMore ? 'Loading...' : 'Older entries'}
      </button>
      {#if moreError}<p class="lt-error-text">{moreError}</p>{/if}
    {/if}
  {/if}
  {#if inRoom && !loading && !error && earliest}
    <p class="earliest lt-muted">Earliest entry: {formatDay(earliest)}.</p>
  {/if}
</div>

<style>
  .modlog-page {
    max-width: var(--pw-measure);
    margin: 0 auto;
  }
  .modlog-head { margin-bottom: 1.25rem; }
  .modlog-head h1 { margin-bottom: 0.35rem; }
  .modlog-head p { font-size: 0.88rem; line-height: 1.6; margin: 0; }
  .entries {
    list-style: none;
    padding: 0;
    margin: 0 0 1rem;
  }
  .entry {
    padding: 0.75rem 0;
    border-top: 1px solid var(--color-border);
  }
  .entry:last-child { border-bottom: 1px solid var(--color-border); }
  .when { font-size: 0.78rem; }
  .what { font-size: 0.9rem; margin: 0.15rem 0 0; }
  .mark {
    font-size: 0.72rem;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--color-text-muted);
    margin-left: 0.4rem;
  }
  .link { font-size: 0.83rem; }
  .earliest { font-size: 0.82rem; margin-top: 1rem; }
</style>
