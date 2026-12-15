<script>
  import PersonName from './PersonName.svelte';
  import { api } from '../lib/api.js';
  import { formatDay } from '../lib/datetime.js';
  import { navigate } from '../stores/router.svelte.js';

  let {
    slug,
    overview,
    rules,
    election,
    canPropose,
    isPatchAdmin,
    markDecided,
    onReload,
  } = $props();

  let seats = $derived(overview?.seats || []);
  let vacantSeats = $derived(seats.filter((s) => s.vacant));
  let nextContestOpens = $derived(overview?.next_contest_opens || '');
  let contestDue = $derived.by(() => {
    if (!nextContestOpens) return false;
    const parts = /^(\d{4})-(\d{2})-(\d{2})$/.exec(nextContestOpens);
    const opens = parts
      ? new Date(Number(parts[1]), Number(parts[2]) - 1, Number(parts[3]))
      : new Date(nextContestOpens);
    return opens <= new Date();
  });

  // Whether this patch runs the inactivity sweep at all. A patch with the
  // rule switched off must not be told about a mechanism that would take a
  // seat away, and one that runs it must not be told a term end is the only
  // clock on the page (F-115).
  let inactivityDays = $derived(Number(rules?.inactivity_days) || 0);

  // One sentence per chair, about that chair. This page used to carry three
  // general facts side by side — what an elected patch is, how a vacancy is
  // filled, when the next seat comes up — all true, all about different
  // chairs at different times, and a member looking at two empty seats could
  // not tell which one applied to them. The server picks the route per seat
  // (`fill`); this puts it into words.
  function seatLine(seat) {
    if (seat.fill === 'contest_open') {
      return seat.vacant
        ? 'In the election running now. Whoever the members approve takes it.'
        : `Held until ${formatDay(seat.term_ends_at)}, and in the election running now.`;
    }
    if (seat.fill === 'nomination') {
      // A member may put themselves forward as well as be put forward
      // (F-042). Between contests the only door used to be an admin
      // remembering you.
      const how = 'Filled by nomination: a member stands, or an admin puts one forward, and the members ratify it. That can happen today.';
      // And the chair's own term, because whoever is nominated inherits it
      // rather than starting a fresh one (docs/adr/051), and because it is
      // the date an admin just set on this row.
      return seat.term_ends_at
        ? `${how} Whoever takes it serves out the term, to ${formatDay(seat.term_ends_at)}.`
        : how;
    }
    // Vacant, with nobody left to put a name forward (docs/adr/108). The
    // nomination sentence below describes a person this patch does not have,
    // and a member read it on a council with no admins at all: "don't tell me
    // a vacant seat is filled by a nomination an admin raises. We have no
    // admins."
    if (seat.fill === 'contest_fills') {
      const how = 'Vacant, and this patch has no admins to put a name forward.';
      return seat.contest_due
        ? `${how} The election that fills it is due now, and any member may stand.`
        : `${how} The election that fills it opens ${formatDay(seat.contest_opens)}, and any member may stand.`;
    }
    if (seat.fill === 'contest_scheduled') {
      return seat.contest_due
        ? `Term ended ${formatDay(seat.term_ends_at)}. The election for it is due now, and the holder serves until a successor is elected.`
        : `Term ends ${formatDay(seat.term_ends_at)}. Contested at the election that opens ${formatDay(seat.contest_opens)}.`;
    }
    if (seat.term_ends_at) {
      return `Term ends ${formatDay(seat.term_ends_at)}. No election is scheduled.`;
    }
    return 'No term end, so nothing brings this seat up for election.';
  }

  // What the reader can do about this council today — including, when it is
  // the honest answer, nothing until a date.
  let councilAction = $derived.by(() => {
    if (election?.phase === 'nominating') {
      return canPropose
        ? 'Nominations are open. You can stand, or put another member forward.'
        : 'Nominations are open. Members of this patch can stand for a seat.';
    }
    if (election?.phase === 'voting') {
      return 'The ballot is open. The members are choosing between the candidates.';
    }
    if (vacantSeats.length > 0) {
      // With nobody in the role, "ask an admin to nominate you" names a
      // person who does not exist here (docs/adr/108). The contest is the
      // way back — and each vacant chair's own row already says exactly
      // that, with that chair's date, because `fill` is 'contest_fills'
      // precisely when this patch has no admins.
      //
      // Saying it again here was the same fact in two shapes, one of them
      // addressing a single empty chair as "these seats". The founder of a
      // one-seat collective read the pair three times: "It reads like two
      // people wrote the page and neither deleted the other's sentence."
      // The rows win, because a sentence about one chair can name its date
      // and this one cannot.
      if (vacantSeats.every((s) => s.fill === 'contest_fills')) return '';
      if (isPatchAdmin) {
        return 'You can nominate someone for a vacant seat. Members ratify it, and the appointee will serve out that seat’s term.';
      }
      // A follower is not eligible to stand or be nominated — either way
      // the candidate must be an active member — so offering them the
      // door would send them at one the server closes.
      return canPropose
        ? 'You can stand for a vacant seat. The members ratify it, and you serve out that seat\u2019s term.'
        : 'A vacant seat is filled by nomination, and only this patch\u2019s members can be nominated for one.';
    }
    if (!nextContestOpens) {
      return 'Every seat is held and no election is scheduled. Nothing changes on this council until a seat is added or a term end is set.';
    }
    return contestDue
      ? 'Every seat is held and the next election is due now. It opens shortly, and any member may stand.'
      : `Every seat is held. There is nothing to do until ${formatDay(nextContestOpens)}, when the next election opens and any member may stand.`;
  });

  let seatBusy = $state(false);
  let seatError = $state('');

  // The election calendar, next to the chairs (docs/adr/051: the clock
  // belongs to the seat). A vacant chair takes any future date. A held one
  // can only be brought forward — pushing it back would hand out a term
  // nobody voted for, which is what 051 put the clock on the seat to
  // prevent — so the form offers the control and the server holds the rule.
  let editingSeat = $state('');
  let termDraft = $state('');

  function editTerm(seat) {
    titlingSeat = '';
    editingSeat = seat.id;
    termDraft = seat.term_ends_at || '';
    seatError = '';
  }

  async function saveTerm(seatId) {
    seatBusy = true;
    seatError = '';
    try {
      await api(`nodes/${slug}/seats/${seatId}`, { method: 'PATCH', body: { term_ends_at: termDraft } });
      markDecided();
      editingSeat = '';
      await onReload();
    } catch (e) {
      seatError = e.message || 'Could not set the term end';
    } finally {
      seatBusy = false;
    }
  }

  // A seat's title: a label on the chair ("Treasurer") that stays with it
  // when the holder changes and grants nothing (GitHub issue 551). Saving an
  // empty one removes it.
  let titlingSeat = $state('');
  let seatTitleDraft = $state('');

  function editSeatTitle(seat) {
    titlingSeat = seat.id;
    editingSeat = '';
    seatTitleDraft = seat.title || '';
    seatError = '';
  }

  async function saveSeatTitle(seatId) {
    seatBusy = true;
    seatError = '';
    try {
      await api(`nodes/${slug}/seats/${seatId}/title`, { method: 'PUT', body: { title: seatTitleDraft } });
      titlingSeat = '';
      await onReload();
    } catch (e) {
      seatError = e.message || 'Could not save the title';
    } finally {
      seatBusy = false;
    }
  }

  async function addSeat() {
    seatBusy = true;
    seatError = '';
    try {
      await api(`nodes/${slug}/seats`, { method: 'POST' });
      markDecided();
      await onReload();
    } catch (e) {
      seatError = e.message || 'Could not add a seat';
    } finally {
      seatBusy = false;
    }
  }

  async function removeSeat(seatId) {
    seatBusy = true;
    seatError = '';
    try {
      await api(`nodes/${slug}/seats/${seatId}`, { method: 'DELETE' });
      markDecided();
      await onReload();
    } catch (e) {
      seatError = e.message || 'Could not remove the seat';
    } finally {
      seatBusy = false;
    }
  }
</script>

<div class="council">
  <p class="council-line">
    {#if seats.length === 0}
      This council has no seats yet. Until a seat exists there is nothing to elect and nothing to nominate anyone into.
    {:else}
      {seats.length} seat{seats.length === 1 ? '' : 's'} on the council,
      {vacantSeats.length === 0
        ? 'all held'
        : `${seats.length - vacantSeats.length} held and ${vacantSeats.length} vacant`}.
      {#if rules?.admin_term_months > 0}{` Each term runs ${rules.admin_term_months} months.`}{/if}
    {/if}
  </p>

  {#if seats.length > 0}
    <ul class="seat-list">
      {#each seats as seat}
        <li class="seat-row">
          <div class="seat-main">
            <!-- Three states, not two. A chair whose holder this
                 viewer is not shown is held, and rendering it from
                 an absent name would put it in the Vacant column
                 and report a seated council as empty. -->
            <!-- The chair's own label. It belongs to the seat, so a
                 vacant chair keeps it, and it grants nothing. -->
            {#if seat.title}
              <span class="seat-title">{seat.title}</span>
            {/if}
            <span class="seat-who" class:vacant={seat.vacant}>
              {#if seat.vacant}Vacant{:else if seat.holder_withheld}Held{:else}<PersonName name={seat.display_name} username={seat.username} patchName={seat.patch_name} />{/if}
            </span>
            <span class="seat-fate lt-muted">{seatLine(seat)}</span>
            {#if seat.fill === 'contest_open' && seat.contest_id}
              <a
                class="seat-contest"
                href="/patches/{slug}/governance/{seat.contest_id}"
                onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/governance/${seat.contest_id}`); }}
              >
                See the election
              </a>
            {:else if seat.fill === 'nomination' && canPropose && !isPatchAdmin}
              <!-- The door a member had no way to find (F-042).
                   Standing opens the same ratification a
                   nomination does, with their own name on it. -->
              <a
                class="seat-contest"
                href="/patches/{slug}/governance/new?type=stand"
                onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/governance/new?type=stand`); }}
              >
                Stand for this seat
              </a>
            {/if}
          </div>
          {#if isPatchAdmin}
            <div class="seat-controls">
              {#if titlingSeat === seat.id}
                <input class="lt-field" data-density="compact" type="text" maxlength="40" placeholder="Treasurer" bind:value={seatTitleDraft} disabled={seatBusy} aria-label="Seat title" />
                <button class="lt-btn lt-btn-sm lt-btn-primary" disabled={seatBusy} onclick={() => saveSeatTitle(seat.id)}>
                  Save
                </button>
                <button class="lt-btn lt-btn-sm" disabled={seatBusy} onclick={() => { titlingSeat = ''; }}>Cancel</button>
              {:else if editingSeat === seat.id}
                <input class="lt-field" data-density="compact" type="date" bind:value={termDraft} disabled={seatBusy} aria-label="Term end" />
                <button class="lt-btn lt-btn-sm lt-btn-primary" disabled={seatBusy || !termDraft} onclick={() => saveTerm(seat.id)}>
                  Save
                </button>
                <button class="lt-btn lt-btn-sm" disabled={seatBusy} onclick={() => { editingSeat = ''; }}>Cancel</button>
              {:else}
                <button class="lt-btn lt-btn-sm" disabled={seatBusy} onclick={() => editTerm(seat)}>
                  {seat.term_ends_at ? 'Change term end' : 'Set term end'}
                </button>
                <button
                  class="lt-btn lt-btn-sm"
                  disabled={seatBusy}
                  title="A label for this seat, like Treasurer. It stays with the seat and carries no powers."
                  onclick={() => editSeatTitle(seat)}
                >
                  {seat.title ? 'Change title' : 'Give a title'}
                </button>
                <!-- The act this row has been describing. The page
                     said "You can nominate a member for a vacant
                     seat today" and offered only Change term end
                     and Remove seat, so the co-op's one admin read
                     the sentence, looked at the row, looked back at
                     the sentence, and found the form two menus away
                     by exhausting the alternatives. docs/adr/107
                     put a picker on the contest panel and left this
                     path, which is the one an admin uses to fill a
                     chair between contests. -->
                {#if seat.vacant && seat.fill === 'nomination'}
                  <a
                    class="lt-btn lt-btn-sm lt-btn-primary"
                    href="/patches/{slug}/governance/new?type=membership"
                    onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/governance/new?type=membership`); }}
                  >
                    Nominate a member
                  </a>
                {/if}
                {#if seat.vacant}
                  <button class="lt-btn lt-btn-sm" disabled={seatBusy} onclick={() => removeSeat(seat.id)}>
                    Remove seat
                  </button>
                {/if}
              {/if}
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}

  <!-- What the reader can do about this council today. Second person,
       one sentence, and where the answer is "nothing until a date"
       it says that rather than leaving three general rules to be
       sorted out by the person who wanted a seat. -->
  {#if councilAction}
    <p class="council-do">{councilAction}</p>
  {/if}

  {#if isPatchAdmin}
    <div class="council-controls">
      <button class="lt-btn lt-btn-sm" disabled={seatBusy} onclick={addSeat}>Add a seat</button>
      <span class="council-hint lt-muted">
        Adding a seat does not make anybody an admin. The community fills it.
      </span>
    </div>
    <p class="council-hint lt-muted">
      A seat's term end is this patch's election calendar. A vacant seat takes any future date; a held one can only be brought
      forward, because pushing it back would extend a term nobody voted for. A term ending takes nobody's seat away: the
      holder serves until a successor is elected.{#if inactivityDays > 0}{' '}Inactivity is the only thing that empties a held
      seat early, and it is the reminder in the bell rather than anything on this calendar.{/if}
    </p>
    {#if seatError}
      <p class="seat-error">{seatError}</p>
    {/if}
  {/if}
</div>

<style>
  .council {
    margin-top: 0.85rem;
    padding-top: 0.85rem;
    border-top: 1px solid var(--color-border);
  }

  .council-line {
    font-size: 0.85rem;
    margin: 0;
  }

  .seat-list {
    list-style: none;
    margin: 0.5rem 0 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
  }

  .seat-row {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    justify-content: space-between;
    gap: 0.5rem;
    font-size: 0.82rem;
    padding: 0.35rem 0;
  }

  .seat-row + .seat-row {
    border-top: 1px solid var(--color-border);
  }

  .seat-main {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    min-width: 0;
    flex: 1 1 14rem;
  }

  .seat-who {
    font-weight: 500;
  }

  .seat-who.vacant {
    font-weight: 400;
    color: var(--color-text-muted);
    font-style: italic;
  }

  .seat-fate {
    font-size: 0.78rem;
    line-height: 1.5;
  }

  .seat-contest {
    font-size: 0.78rem;
    color: var(--color-primary);
    text-decoration: none;
  }

  .seat-contest:hover {
    text-decoration: underline;
  }

  .seat-controls {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.35rem;
  }

  .seat-controls input[type='date'] {
    min-width: 0;
  }

  .council-do {
    font-size: 0.82rem;
    line-height: 1.5;
    margin: 0.7rem 0 0;
    padding-left: 0.6rem;
    border-left: 2px solid var(--color-primary);
  }

  .council-controls {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    margin-top: 0.6rem;
  }

  .council-hint {
    font-size: 0.78rem;
    margin: 0.4rem 0 0;
  }

  .seat-error {
    font-size: 0.8rem;
    color: var(--color-error);
    margin: 0.4rem 0 0;
  }

  .seat-title {
    font-weight: 600;
    margin-right: 0.4rem;
  }
</style>
