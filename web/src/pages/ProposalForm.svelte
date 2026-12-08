<script>
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { allMembers } from '../lib/patchMembers.js';
  import { navigate, getQuery } from '../stores/router.svelte.js';
  import { formatDay } from '../lib/datetime.js';
  import MarkdownRenderer from '../components/MarkdownRenderer.svelte';
  import SegmentedControl from '../components/SegmentedControl.svelte';
  import AIUseQuestion from '../components/AIUseQuestion.svelte';
  import { aiField, aiAnswerMissing } from '../lib/aiUse.js';
  import { getAiDisclosure } from '../stores/quilt.svelte.js';
  import { getUser } from '../stores/auth.svelte.js';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let membershipRole = $derived(patch.value.membershipRole);

  // The New Proposal button on the proposals list is already gated, but this
  // route is reachable by URL, so the page states the rule itself. From
  // the role: following carries no governance rights, and docs/adr/117 is
  // why is_member now agrees.
  let canPropose = $derived(membershipRole === 'member' || membershipRole === 'admin');

  // The patch's decision method decides what this form is (docs/adr/092).
  // On an admin-decides patch the maintainer decides every proposal: an
  // admin's is a direct change unless they ask the members first, and a
  // member's is a request to the maintainer. The form used to offer everyone
  // a voting duration and a "Submit Proposal" button, then apply an admin's
  // instantly — docs/adr/041 says the UI never says "propose", "submit" or
  // "vote" for a direct change, and the rules editor honoured that while
  // this page did not. `membershipRole`, not `isAdmin`: the node payload
  // sets is_admin for instance admins too, and deciding here needs the
  // patch's own role.
  let decisionMethod = $derived(patch.value.node?.governance_config?.decision_method || '');
  let adminDecides = $derived(decisionMethod === 'admin');
  let isPatchAdmin = $derived(membershipRole === 'admin');
  // Where the patch decides (docs/adr/053). Elsewhere, CreateProposal opens
  // a proposal for discussion with no ballot and no clock, and the decision
  // comes back as an attestation — so there is no window to choose and
  // nothing to "submit" to a vote. The form used to offer both regardless.
  let decidesElsewhere = $derived(patch.value.node?.governance_config?.proposal_venue === 'elsewhere');
  let putToVote = $state(false);
  // The cases in CreateProposal's order, so the form says what the server
  // will do: an admin's direct change wins even elsewhere; past that a
  // patch that decides elsewhere discusses, whoever raised it; and only
  // then does admin-decides send a member's to the maintainer or let an
  // admin ask the members first.
  // A sense check asks and decides nothing, so none of the rest applies to
  // it: no direct change, no maintainer, no meeting, and a window that is
  // always asked for (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
  let isSense = $derived(proposalType === 'sense');
  let directChange = $derived(adminDecides && isPatchAdmin && !putToVote);
  let forDiscussion = $derived(decidesElsewhere && !directChange);
  let advisoryVote = $derived(adminDecides && isPatchAdmin && putToVote && !decidesElsewhere);
  let toMaintainer = $derived(adminDecides && !isPatchAdmin && !decidesElsewhere);
  let asksDuration = $derived(!forDiscussion && (!adminDecides || advisoryVote));
  // The document door's own label, so the pointer to it names the button
  // the reader will actually find (GovernanceList, GovernanceDetail).
  let docDoor = $derived(adminDecides && isPatchAdmin ? 'Edit' : 'Propose change');

  $effect(() => {
    patch.value.setBreadcrumbExtra?.([{ label: adminDecides && isPatchAdmin ? 'New change' : 'New Proposal' }]);
    return () => patch.value.setBreadcrumbExtra?.([]);
  });

  let title = $state('');
  let body = $state('');
  // Whether AI wrote the proposal
  // (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). Null until
  // somebody answers.
  let aiUse = $state(null);
  // "Propose this" on a notice links here with ?from_notice=<id> and nothing
  // else: the notice is members-only, so its words never ride in the address.
  // The form reads it once, through the room-gated notice route, and keeps no
  // link to it afterwards (nothing about the notice is sent with the proposal).
  let noticeId = $derived(getQuery().get('from_notice') || '');
  let startedFromNotice = $state(false);
  let noticeTried = '';
  $effect(() => {
    // Keyed on the id, so a form reused for another notice reads that one.
    if (!noticeId || !slug || noticeTried === noticeId) return;
    const asked = noticeId;
    noticeTried = asked;
    api(`notices/${encodeURIComponent(asked)}`)
      .then((data) => {
        // A notice from another patch is not this form's to quote, and one
        // hidden by a block has no text to quote.
        if (!data || data.node_slug !== slug || !data.notice || data.notice.hidden_by_block) return;
        // Only the viewer's own notice (the server's `may_edit` is the
        // author's): somebody else's members-only words are not theirs to
        // carry into a proposal that may be public.
        if (data.may_edit !== true) return;
        if (title.trim() || body.trim()) return;
        title = data.notice.title || '';
        body = data.notice.body || '';
        startedFromNotice = true;
      })
      .catch(() => {});
  });

  // "Raise as a proposal" on a sense check links here with
  // ?from_proposal=<id>, the way a notice does: the form reads the sense
  // check once, through the proposal's own read gate, prefills an untouched
  // form with its title and text, and keeps no link to it. Nothing about the
  // sense check is sent with the new proposal, which is born voting on
  // today's terms like any other (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
  let sourceId = $derived(getQuery().get('from_proposal') || '');
  let startedFromSense = $state(false);
  let sourceTried = '';
  $effect(() => {
    if (!sourceId || !slug || sourceTried === sourceId) return;
    const asked = sourceId;
    sourceTried = asked;
    api(`proposals/${encodeURIComponent(asked)}`)
      .then((data) => {
        // Only a sense check, and only this patch's own.
        if (!data || data.sense_check == null || data.node_id !== patch.value.node?.id) return;
        if (title.trim() || body.trim()) return;
        title = data.title || '';
        body = data.body || '';
        startedFromSense = true;
      })
      .catch(() => {});
  });

  // The council page links here with ?type=membership from a vacant chair's
  // "Nominate a member", so the form opens on the thing that was clicked
  // rather than on Action with the reader hunting for the radio they just
  // asked for. The $effect below still drops it if this patch cannot
  // nominate, so a stale or hand-typed link cannot select an option the
  // server would refuse.
  // ?type=stand comes from a vacant chair's "Stand for this seat" (F-042).
  const askedType = getQuery().get('type');
  // ?type=removal&user=<id> comes from Patch Settings → Members, where a
  // voting patch's Remove opens this form on the person it was pressed for
  // (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
  let proposalType = $state(['membership', 'stand', 'removal'].includes(askedType) ? askedType : 'action');
  // The patch's own default window, which is also what the server uses
  // when none is sent. 72 hours stands in only where the patch names none.
  let durationHours = $state(72);
  let durationTouched = $state(false);
  let defaultDuration = $derived(patch.value.node?.governance_config?.default_vote_duration_hours || 72);
  $effect(() => {
    if (!durationTouched) durationHours = defaultDuration;
  });
  let submitting = $state(false);
  let error = $state('');
  let previewMode = $state(false);

  const baseDurationOptions = [
    { value: 24, label: '24 hours' },
    { value: 48, label: '48 hours' },
    { value: 72, label: '72 hours (3 days)' },
    { value: 168, label: '1 week' },
    { value: 336, label: '2 weeks' },
  ];
  // A patch whose default is not one of the presets still gets it offered,
  // rather than a select that silently shows the first option.
  let durationOptions = $derived(
    baseDurationOptions.some((o) => o.value === defaultDuration)
      ? baseDurationOptions
      : [...baseDurationOptions, { value: defaultDuration, label: hoursLabel(defaultDuration) }].sort((a, b) => a.value - b.value)
  );
  function hoursLabel(h) {
    if (h % 168 === 0) {
      const w = h / 168;
      return w === 1 ? '1 week' : `${w} weeks`;
    }
    if (h % 24 === 0) {
      const d = h / 24;
      return d === 1 ? '1 day' : `${d} days`;
    }
    return `${h} hours`;
  }

  // Nominating an admin (docs/adr/051, docs/adr/100). A meritocratic patch
  // ratifies admins, and an elected one fills a mid-term vacancy the same
  // way — so there the nomination also needs a vacant seat to land in.
  // `membershipRole`, not `isAdmin`: the node payload sets is_admin for
  // instance admins too, and the server refuses them.
  let nomineeId = $state('');
  let leadershipModel = $state('');
  let vacantSeats = $state(0);
  // Chairs a member could stand for today: the ones the server routes to
  // nomination (vacant, not in a contest, on a council with an admin).
  let standableSeats = $state(0);
  // Whether the governance overview has answered yet, either way.
  let govLoaded = $state(false);
  let nextContestOpens = $state('');
  let nominatable = $state([]);
  let isMeritocratic = $derived(leadershipModel === 'meritocratic');
  let isElected = $derived(leadershipModel === 'elected');
  let canNominate = $derived(isPatchAdmin && (isMeritocratic || (isElected && vacantSeats > 0)));
  // Standing for a seat yourself (F-042): an elected patch, a plain member,
  // and a chair to stand for. An admin already holds the role, and a
  // follower is not on the ladder.
  let canStand = $derived(membershipRole === 'member' && isElected && standableSeats > 0);

  // Removing a member (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
  // Only where the members vote on proposals: on an admin-decides patch, or
  // one that decides at its meetings, an admin removes somebody directly
  // from Patch Settings, and there is no vote here to ask for.
  let canProposeRemoval = $derived(!adminDecides && !decidesElsewhere);
  let removalTargetId = $state(getQuery().get('user') || '');
  let removalKind = $state('remove');
  // Empty is a ban with no end.
  let banDays = $state('');
  // An admin may ban the person at once while the members vote. The vote
  // is then the short one, and a vote that does not carry puts them back.
  let interimBan = $state(getQuery().get('now') === '1');
  let removable = $state([]);
  let removalTarget = $derived(removable.find((m) => m.user_id === removalTargetId));
  // The server fixes the window of a vote behind an interim ban, so there
  // is no duration to choose.
  let durationFixed = $derived(proposalType === 'removal' && interimBan);

  // A membership proposal is a nomination and nothing else (docs/adr/100):
  // it has to name the person it is about, and only someone who may nominate
  // can raise one. Offering the type to everyone is what left a member with
  // no way to ask for a seat except a targetless vote on his own name.
  let typeOptions = $derived([
    { value: 'action', label: 'Action', description: 'Propose a concrete action for the community to take' },
    // Offered to everyone who sees this form, on every patch: it decides
    // nothing, so no decision method, venue or leadership model applies.
    { value: 'sense', label: 'Sense check', description: 'Ask what people think. Nothing is decided.' },
    ...(canNominate
      ? [{ value: 'membership', label: 'Membership', description: 'Nominate an active member for admin' }]
      : []),
    ...(canStand
      ? [{ value: 'stand', label: 'Stand for a seat', description: 'Put yourself forward for a vacant seat on the council. The members ratify it.' }]
      : []),
    ...(canProposeRemoval
      ? [{ value: 'removal', label: 'Removal', description: 'Ask the members to remove someone from this patch, or ban them' }]
      : []),
    { value: 'other', label: 'Other', description: 'Any other proposal that needs community input' },
  ]);

  $effect(() => {
    if (slug) loadGovernanceContext();
  });

  // Keep the chosen type valid: an elected patch whose last seat was filled
  // stops offering Membership, and a radio left on a vanished option would
  // submit a type the server refuses.
  // Waits for the overview: `canNominate` is false until it lands, so an
  // unguarded reset would undo the ?type=membership the council page just
  // sent and drop the reader back on Action.
  $effect(() => {
    if (govLoaded && proposalType === 'membership' && !canNominate) proposalType = 'action';
    if (govLoaded && proposalType === 'stand' && !canStand) proposalType = 'action';
    if (proposalType === 'removal' && !canProposeRemoval) proposalType = 'action';
  });

  // Members and admins other than you: a removal is about somebody in the
  // room, and leaving is how you remove yourself. Loaded when the type is
  // chosen, every page of them.
  let removableLoaded = false;
  $effect(() => {
    if (proposalType === 'removal' && slug && !removableLoaded) {
      removableLoaded = true;
      const me = getUser()?.id;
      allMembers(slug)
        .then((rows) => {
          removable = rows.filter((m) => (m.role === 'member' || m.role === 'admin') && m.user_id !== me);
        })
        .catch(() => { removable = []; });
    }
  });
  // Only an admin can ban at once.
  $effect(() => {
    if (!isPatchAdmin) interimBan = false;
  });
  // A removal opens with the person's name on it, once, as a candidacy does.
  let removalTitled = $state('');
  $effect(() => {
    if (proposalType !== 'removal' || !removalTarget) return;
    const name = removalTarget.display_name || removalTarget.username;
    const suggested = `${removalKind === 'ban' ? 'Ban' : 'Remove'} ${name}`;
    if (!title.trim() || title === removalTitled) {
      title = suggested;
      removalTitled = suggested;
    }
  });

  // A candidacy is about one person, so it opens with their name on it
  // rather than an empty title to invent. Once: a title the member cleared
  // stays cleared.
  let standTitled = false;
  $effect(() => {
    if (proposalType === 'stand' && !standTitled && !title.trim()) {
      standTitled = true;
      const me = getUser();
      title = `${me?.display_name || me?.username || 'Me'} for the council`;
    }
  });

  async function loadGovernanceContext() {
    try {
      const ov = await api(`nodes/${slug}/governance/overview`);
      leadershipModel = ov?.rules?.leadership_venue === 'elsewhere' ? '' : (ov?.rules?.leadership_model || '');
      // `vacant`, not an absent holder_id: a chair whose holder this
      // viewer is not shown carries no holder_id either (docs/adr/095's
      // roster rule reaching the council), and counting those as vacancies
      // would offer a nomination into an occupied seat.
      vacantSeats = (ov?.seats || []).filter((s) => s.vacant).length;
      standableSeats = (ov?.seats || []).filter((s) => s.vacant && s.fill === 'nomination').length;
      nextContestOpens = ov?.next_contest_opens || '';
      if (!canNominate) return;
      // Only plain members can be nominated: an admin already holds the role,
      // and a follower is not on the ladder. Every page of them: the listing
      // is paged, and a picker built on page one hid everyone after it.
      nominatable = (await allMembers(slug, { role: 'member' })).filter((m) => m.role === 'member');
    } catch {
      leadershipModel = '';
      nominatable = [];
    } finally {
      govLoaded = true;
    }
  }

  async function handleSubmit() {
    if (!title.trim()) {
      error = 'Title is required';
      return;
    }
    if (proposalType === 'membership' && !nomineeId) {
      error = 'Choose the member this nomination is about';
      return;
    }
    if (proposalType === 'removal' && !removalTargetId) {
      error = 'Choose who this removal is about';
      return;
    }
    const days = String(banDays).trim() === '' ? 0 : Number(banDays);
    if (proposalType === 'removal' && removalKind === 'ban' && (!Number.isInteger(days) || days < 0)) {
      error = 'Enter the number of days, or leave it empty for a ban with no end';
      return;
    }
    const aiMissing = aiAnswerMissing(getAiDisclosure(), aiUse);
    if (aiMissing) {
      error = aiMissing;
      return;
    }

    error = '';
    submitting = true;
    try {
      const payload = {
        title: title.trim(),
        body: body.trim() || '',
        proposal_type: proposalType,
        ai_use: aiField(getAiDisclosure(), aiUse),
      };
      // A window only where a vote will run. A direct change and a request
      // to the maintainer have no ballot, so sending one would be a number
      // the server ignores and the form pretended to mean something.
      if (asksDuration) payload.duration_hours = durationHours;
      if (adminDecides && isPatchAdmin) payload.put_to_vote = putToVote;
      // Only a membership proposal carries a subject, and only where the
      // community ratifies admins.
      if (proposalType === 'membership' && nomineeId) {
        payload.target_user_id = nomineeId;
      }
      // Standing is a membership proposal about its own author: the same
      // ratification a nomination runs, with the member's own name on it.
      if (proposalType === 'stand') {
        payload.proposal_type = 'membership';
        payload.target_user_id = getUser()?.id;
      }
      // A removal is a membership proposal about the person it removes,
      // told apart from a nomination by `removal`.
      if (proposalType === 'removal') {
        payload.proposal_type = 'membership';
        payload.target_user_id = removalTargetId;
        payload.removal = removalKind;
        if (removalKind === 'ban' && days > 0) payload.ban_days = days;
        if (interimBan) payload.interim_ban = true;
        if (durationFixed) delete payload.duration_hours;
      }
      // A sense check carries a title, a description and a window, and the
      // server refuses anything else by name.
      const sensePayload = {
        title: title.trim(),
        body: body.trim() || '',
        sense_check: true,
        duration_hours: durationHours,
        ai_use: aiField(getAiDisclosure(), aiUse),
      };
      const result = await api(`nodes/${slug}/proposals`, {
        method: 'POST',
        body: isSense ? sensePayload : payload,
      });
      navigate(`/patches/${slug}/governance/${result.id}`);
    } catch (e) {
      error = e.message || 'Failed to create proposal';
    } finally {
      submitting = false;
    }
  }
</script>

<!-- Outside .container-narrow on purpose: a centered notice inheriting that
     column would center on the column instead of the page. -->
{#if !canPropose}
  <div class="lt-empty lt-fade-in">
    <p class="lt-empty-title">Only members can create proposals.</p>
    <p class="lt-muted">Become a member to take part in how this patch governs itself.</p>
  </div>
{:else}
<div class="lt-fade-in">
  <div class="container-narrow">
    <div style="padding-top: 2rem;">
      <p class="amendment-hint lt-muted">Want to change a governance document or rules? Go to the <a href="/patches/{slug}/governance/docs" onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/governance/docs`); }}>Documents</a> page and click "{docDoor}" on the document you want to change.</p>

      <form onsubmit={(e) => { e.preventDefault(); handleSubmit(); }}>
        {#if startedFromSense && !isSense}
          <p class="notice-origin lt-muted">Started from a sense check. This is a new proposal.</p>
        {/if}
        {#if startedFromNotice}
          <p class="notice-origin lt-muted">Started from a notice. The notice stays on the noticeboard for members; a proposal may be readable more widely.</p>
        {/if}
        <div class="field">
          <label class="lt-label" for="title"><span>Title <span class="lt-required">*</span></span></label>
          <input class="lt-field" id="title" type="text" bind:value={title} disabled={submitting} required />
        </div>

        <div class="field">
          <label class="lt-label">
            <span>Description</span>
            <SegmentedControl
              options={[{ value: 'write', label: 'Write' }, { value: 'preview', label: 'Preview' }]}
              value={previewMode ? 'preview' : 'write'}
              label="Write or preview"
              onchange={(v) => { previewMode = v === 'preview'; }}
            />
          </label>
          {#if previewMode}
            <div class="preview-pane">
              {#if body.trim()}
                <MarkdownRenderer content={body} />
              {:else}
                <span class="lt-muted">Nothing to preview</span>
              {/if}
            </div>
          {:else if isSense}
            <textarea
              class="lt-field"
              id="body"
              bind:value={body}
              rows="8"
              placeholder="What you are asking and why. Use **bold**, *italic*, and - lists."
              disabled={submitting}
            ></textarea>
          {:else}
            <textarea
              class="lt-field"
              id="body"
              bind:value={body}
              rows="8"
              placeholder="What you are proposing, why, and what happens if it passes. Use **bold**, *italic*, and - lists."
              disabled={submitting}
            ></textarea>
          {/if}
        </div>

        {#if getAiDisclosure() !== 'off'}
          <div class="field">
            <AIUseQuestion bind:value={aiUse} disabled={submitting} />
          </div>
        {/if}

        <div class="field">
          <label class="lt-label">Type</label>
          <div class="type-radio-group">
            {#each typeOptions as opt}
              <label class="type-radio-option" class:selected={proposalType === opt.value}>
                <input
                  type="radio"
                  name="proposal-type"
                  value={opt.value}
                  bind:group={proposalType}
                  disabled={submitting}
                />
                <div class="type-radio-content">
                  <span class="type-radio-label">{opt.label}</span>
                  <span class="type-radio-desc">{opt.description}</span>
                </div>
              </label>
            {/each}
          </div>

          <!-- Nominating for admin (docs/adr/051). Only appears where the
               community ratifies admins and only for someone who may
               nominate; everywhere else a membership proposal is ordinary. -->
          {#if proposalType === 'membership' && canNominate}
            <div class="nominee-field">
              <label class="lt-label" for="nominee"><span>Nominate for admin <span class="lt-required">*</span></span></label>
              {#if nominatable.length > 0}
                <select class="lt-field" id="nominee" bind:value={nomineeId} disabled={submitting} required>
                  <option value="">Choose a member</option>
                  {#each nominatable as m}
                    <option value={m.user_id}>{m.display_name || m.username}</option>
                  {/each}
                </select>
                <p class="nominee-hint lt-muted">
                  {#if isElected}
                    If this passes, they take the vacant seat and serve out its term. Nobody has to approve it afterwards.
                  {:else}
                    If this passes, they become an admin. Nobody has to approve it afterwards.
                  {/if}
                </p>
              {:else}
                <p class="nominee-hint lt-muted">There is nobody to nominate yet.</p>
              {/if}
            </div>
          {/if}

          <!-- An elected patch with no vacancy: say where the way onto the
               council actually is, rather than leaving someone to invent
               one (docs/adr/100). -->
          {#if proposalType === 'stand' && canStand}
            <p class="nominee-hint lt-muted">
              If this passes, you take the vacant seat and serve out its term. Nobody has to approve it afterwards.
            </p>
          {/if}

          {#if proposalType === 'removal' && canProposeRemoval}
            <div class="nominee-field">
              <label class="lt-label" for="removal-target"><span>Who <span class="lt-required">*</span></span></label>
              <select class="lt-field" id="removal-target" bind:value={removalTargetId} disabled={submitting} required>
                <option value="">Choose a member</option>
                {#each removable as m (m.user_id)}
                  <option value={m.user_id}>{m.display_name || m.username}{m.role === 'admin' ? ' (admin)' : ''}</option>
                {/each}
              </select>
              <div class="removal-kind">
                <SegmentedControl
                  options={[{ value: 'remove', label: 'Remove' }, { value: 'ban', label: 'Ban' }]}
                  value={removalKind}
                  label="Remove or ban"
                  onchange={(v) => { removalKind = v; }}
                />
              </div>
              {#if removalKind === 'ban'}
                <label class="lt-label" for="ban-days"><span>Days</span></label>
                <input class="lt-field ban-days" id="ban-days" type="number" min="1" step="1" inputmode="numeric" placeholder="No end" bind:value={banDays} disabled={submitting} />
              {/if}
              <p class="nominee-hint lt-muted">
                {#if removalKind === 'ban'}
                  If this passes, they are out and can't join, follow or ask to join until the ban ends.
                {:else}
                  If this passes, they are out of the patch, and can come back the way anyone joins it.
                {/if}
                They can read this proposal but don't vote on it.
              </p>
              {#if isPatchAdmin}
                <label class="interim-option">
                  <input type="checkbox" bind:checked={interimBan} disabled={submitting} />
                  <span>Ban them now while the members vote</span>
                </label>
                {#if interimBan}
                  <p class="nominee-hint lt-muted">The vote runs for 48 hours. If it doesn't pass, the ban lifts and they are back as they were.</p>
                {/if}
              {/if}
            </div>
          {/if}

          {#if !isSense}
          {#if isElected && !canNominate && !canStand}
            <p class="nominee-hint lt-muted">
              {#if !isPatchAdmin}
                Admins here hold seats on the council, and none is vacant to stand for now.
                {#if nextContestOpens}The next election opens {formatDay(nextContestOpens)}, and any member may stand in it.{:else}A seat comes up at an election any member may stand in.{/if}
              {:else if nextContestOpens}
                Every seat on the council is held, so there is nobody to nominate. The next election opens {formatDay(nextContestOpens)}. You can add a seat on the Governance page.
              {:else}
                Every seat on the council is held, so there is nobody to nominate. You can add a seat on the Governance page.
              {/if}
            </p>
          {/if}
          {/if}
        </div>

        <!-- Who decides this (docs/adr/092). On an admin-decides patch an
             admin chooses between applying now and asking the members first;
             a member is told their proposal goes to the maintainer. On every
             voting patch nothing appears here: the vote is the decision. -->
        {#if !isSense}
        <!-- Nobody decides a sense check, so there is no ceremony to choose
             and nothing to say about who does: this whole block is not its. -->
        {#if adminDecides && isPatchAdmin}
          <div class="field">
            <label class="lt-label">How this gets decided</label>
            <div class="type-radio-group">
              <label class="type-radio-option" class:selected={!putToVote}>
                <input type="radio" name="ceremony" value={false} bind:group={putToVote} disabled={submitting} />
                <div class="type-radio-content">
                  <span class="type-radio-label">Apply it now</span>
                  <span class="type-radio-desc">You decide this patch's proposals. This takes effect as soon as you save it.</span>
                </div>
              </label>
              <label class="type-radio-option" class:selected={putToVote}>
                <input type="radio" name="ceremony" value={true} bind:group={putToVote} disabled={submitting} />
                <div class="type-radio-content">
                  {#if decidesElsewhere}
                    <span class="type-radio-label">Open it for discussion</span>
                    <span class="type-radio-desc">Nobody votes here. It stays open for discussion until the meeting's decision is recorded.</span>
                  {:else}
                    <span class="type-radio-label">Ask the members first</span>
                    <span class="type-radio-desc">Opens an advisory vote. You still decide, at any time, with the tally in front of you.</span>
                  {/if}
                </div>
              </label>
            </div>
          </div>
        {:else if toMaintainer}
          <p class="ceremony-note lt-muted">
            This patch's maintainer decides proposals. Yours goes to them, and they may ask the members before deciding.
          </p>
        {:else if forDiscussion}
          <p class="ceremony-note lt-muted">
            This patch decides its proposals at its meetings. Yours opens here for discussion, with no vote, and the decision is recorded once the meeting has made it.
          </p>
        {/if}
        {/if}

        {#snippet durationField(label)}
          <div class="field">
            <label class="lt-label" for="duration">{label}</label>
            <select class="lt-field" id="duration" bind:value={durationHours} onchange={() => { durationTouched = true; }} disabled={submitting}>
              {#each durationOptions as opt}
                <option value={opt.value}>{opt.label}</option>
              {/each}
            </select>
            <span class="duration-tip">This patch's default is {hoursLabel(defaultDuration)}.</span>
          </div>
        {/snippet}
        {#if isSense}
          {@render durationField('How long to ask')}
        {:else}
        {#if asksDuration && !durationFixed}
          {@render durationField(advisoryVote ? 'How long to ask' : 'Voting Duration')}
        {/if}
        {/if}

        {#if error}
          <p class="lt-error-text">{error}</p>
        {/if}

        <div class="lt-actions field-actions">
          <button type="submit" class="lt-btn lt-btn-primary" disabled={submitting}>
            {#if isSense}
              {submitting ? 'Asking...' : 'Ask'}
            {:else}
            {#if directChange}
              {submitting ? 'Applying...' : 'Apply change'}
            {:else if advisoryVote}
              {submitting ? 'Opening...' : 'Open advisory vote'}
            {:else if toMaintainer}
              {submitting ? 'Sending...' : 'Send to the maintainer'}
            {:else if forDiscussion}
              {submitting ? 'Opening...' : 'Open for discussion'}
            {:else}
              {submitting ? 'Creating...' : 'Submit Proposal'}
            {/if}
            {/if}
          </button>
          <button
            type="button"
            class="lt-btn lt-btn-secondary"
            onclick={() => navigate(`/patches/${slug}/governance`)}
          >
            Cancel
          </button>
        </div>
      </form>
    </div>
  </div>
</div>
{/if}

<style>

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

  /* Direct child only: the field's header label (e.g. "Description" + its
     Write/Preview toggle). Without `>` this also matched the nested
     .type-radio-option labels and shoved their radio and text to opposite
     edges via space-between. */
  /* A label's words and its Write/Preview toggle share a line. */
  .field > label {
    flex-direction: row;
    align-items: center;
    justify-content: space-between;
  }

  textarea {
    min-height: 160px;
  }

  .preview-pane {
    padding: 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    min-height: 160px;
    background: var(--color-bg);
    line-height: 1.6;
    font-size: 0.9rem;
  }

  .preview-pane :global(strong) { font-weight: 700; }
  .preview-pane :global(em) { font-style: italic; }
  .preview-pane :global(ul) { padding-left: 1.5rem; margin: 0.5rem 0; }
  .preview-pane :global(p) { margin: 0.5rem 0; }

  .notice-origin {
    font-size: 0.85rem;
    margin: 0;
  }

  .nominee-field {
    margin-top: 0.75rem;
  }

  .nominee-field select {
    width: 100%;
  }

  .nominee-hint {
    font-size: 0.78rem;
    margin: 0.35rem 0 0;
  }

  .removal-kind {
    margin: 0.6rem 0 0.4rem;
  }

  .ban-days {
    max-width: 8rem;
  }

  .interim-option {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-top: 0.75rem;
    font-size: 0.88rem;
  }

  .type-radio-group {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .type-radio-option {
    display: flex;
    align-items: flex-start;
    gap: 0.5rem;
    padding: 0.6rem 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    cursor: pointer;
    transition: border-color 150ms ease, background 150ms ease;
  }

  .type-radio-option:hover {
    border-color: var(--color-primary);
  }

  .type-radio-option.selected {
    border-color: var(--color-primary);
    background: color-mix(in srgb, var(--color-primary) 5%, transparent);
  }

  .type-radio-option input[type="radio"] {
    margin-top: 0.15rem;
    accent-color: var(--color-primary);
  }

  .type-radio-content {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
  }

  .type-radio-label {
    font-size: 0.9rem;
    font-weight: 500;
    color: var(--color-text);
  }

  .type-radio-desc {
    font-size: 0.8rem;
    color: var(--color-text-muted);
  }

  .ceremony-note {
    font-size: 0.88rem;
    margin: 0 0 1.25rem;
  }

  .duration-tip {
    font-size: 0.8rem;
    color: var(--color-text-muted);
    margin-top: 0.25rem;
  }

  .field-actions {
    padding-top: 0.5rem;
  }
</style>
