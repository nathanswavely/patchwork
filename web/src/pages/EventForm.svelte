<script>
  import { X } from 'phosphor-svelte';
  import { api } from '../lib/api.js';
  import { toZonedInputValue, fromZonedInputValue, sameZoneAsViewer, isPlaceZone } from '../lib/datetime.js';
  import { navigate, getQuery } from '../stores/router.svelte.js';
  import VocabLabel from '../components/VocabLabel.svelte';
  import WorkspaceSearch from '../components/WorkspaceSearch.svelte';
  import TrustAsk from '../components/TrustAsk.svelte';
  import JoinToPost from '../components/JoinToPost.svelte';
  import CoHostPicker from '../components/CoHostPicker.svelte';
  import AIUseQuestion from '../components/AIUseQuestion.svelte';
  import { aiField, aiAnswerMissing } from '../lib/aiUse.js';
  import { admissionField } from '../lib/admission.js';
  import { reachablePatchPickerProvider } from '../lib/finderProviders.js';
  import { isAdmin, isTrustedContributor, getTrustedPatches, getPatchTrustedOn } from '../stores/auth.svelte.js';
  import { allMyMemberships } from '../lib/pages.js';
  import { getSubmissionsEnabled, getInstanceTimezone, getAiDisclosure } from '../stores/quilt.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { startParts, repeatChoices, buildRepeat, repeatState, WEEK_ORDER, DAY_SHORT, DAY_NAMES } from '../lib/repeat.js';

  let { eventId = '', nodeSlug = '' } = $props();
  let isEdit = $derived(!!eventId);

  // A ?node=slug query param (or nodeSlug prop) pre-scopes the form to one
  // patch — the suggest-an-event door (docs/adr/026). The user may not
  // belong to that patch, and the door already answered which patch this
  // is for, so the field states it rather than asking again.
  let lockSlug = $derived(nodeSlug || getQuery().get('node') || '');

  let title = $state('');
  let description = $state('');
  let nodeId = $state('');
  let location = $state('');
  let startsAt = $state('');
  let endsAt = $state('');
  // A flyer or show photo, held wherever the patch already keeps it
  // (docs/adr/007). The description is required alongside it, and the server
  // refuses the pair without one.
  let imageUrl = $state('');
  let imageAlt = $state('');
  let eventUrl = $state('');
  // The "Paid event" checkbox
  // (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md). Unticked
  // is unsaid, never "free".
  let paidEvent = $state(false);
  // Whether AI made the description and the image, asked separately because
  // a flyer and its words are often made by different hands
  // (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). Null until
  // somebody answers; nothing is preselected.
  let aiUse = $state(null);
  let imageAi = $state(null);
  // An imported event was written elsewhere and carries provenance instead
  // of an answer (decision 5), so the form does not ask.
  let imported = $state(false);
  let askAi = $derived(!imported && getAiDisclosure() !== 'off');
  // Who this event is for
  // (docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-the-patch-allows.md).
  // Public unless somebody says otherwise, which is what every event
  // created in the product was before the control existed.
  let visibility = $state('public');

  // A repeating event
  // (docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md).
  // Asked once, when the event is made. After that the rule has its own
  // edit, reached from any of its dates as "Edit every date", which is
  // this same form opened with ?all=1: `seriesId` is set and the save goes
  // to the series instead of to the one date.
  let seriesId = $state('');
  // ?all=1 is every upcoming date; ?all=from is this date and the later
  // ones, which the server answers by ending the rule the day before and
  // starting a new one here.
  let seriesScope = $derived(getQuery().get('all') === 'from' ? 'from' : getQuery().get('all') === '1' ? 'all' : '');
  let everyDate = $derived(seriesScope !== '');
  // The date the change starts from, as the series keys it: this date's
  // own local day, read once at load so moving the start does not move it.
  let fromDate = $state('');
  // Which days the rule lands on, as loaded. A save that changes them
  // removes the upcoming dates on the old days, so the form says so first.
  let loadedDays = $state('');
  // Set when the event being edited is one date of a series and this is
  // NOT the every-date edit: the form says so, because saving takes the
  // date out of the series.
  let dateOfSeries = $state('');
  let repeatChoice = $state('none');
  let repeatInterval = $state(1);
  let repeatDays = $state([]);
  let repeatUntil = $state('');
  let repeatParts = $derived(startParts(startsAt));
  let repeatOptions = $derived(repeatChoices(repeatParts));
  // A start moved off the last Tuesday can no longer be "the last
  // Tuesday". Fall back to the plain monthly-by-weekday reading of the
  // new date rather than keep a choice the menu no longer shows.
  $effect(() => {
    if (!repeatOptions.some((o) => o.id === repeatChoice)) {
      repeatChoice = repeatChoice === 'monthly_last' || repeatChoice === 'monthly_weekday'
        ? (repeatOptions.find((o) => o.id === 'monthly_weekday' || o.id === 'monthly_last')?.id || 'none')
        : 'none';
    }
  });
  // The part of a rule that decides which days it lands on. The time of
  // day and the last date are left out: changing either keeps every date
  // that is still wanted.
  function daysOf(rule, start) {
    if (!rule) return '';
    return JSON.stringify([rule.freq, rule.interval || 1, rule.weekdays || [], rule.ordinal || 0, (start || '').slice(0, 10)]);
  }

  function toggleRepeatDay(day) {
    repeatDays = repeatDays.includes(day) ? repeatDays.filter((d) => d !== day) : [...repeatDays, day];
  }

  // Co-hosts (docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-
  // share-the-pen.md): rows the picker edits, and on an edit the links the
  // event already had, which is what a save diffs against. Nothing is
  // written until the form is saved.
  let coHosts = $state([]);
  let initialLinks = $state([]);
  let eventStatus = $state('');
  // This viewer edits only as a co-host the owner granted edit rights to.
  // Answered by the server with the check UpdateEvent runs, and it shuts
  // the two things a co-host does not decide: who the event is for, and
  // who else hosts it.
  let coEditing = $state(false);

  // The patch this event is for: chosen in the picker, or fixed by the door
  // that was walked in through. { id, name, slug, status }.
  let hostingPatch = $state(null);
  // Fixed means the field states a patch rather than asking for one: an edit
  // cannot move an event between patches, and the suggest door (docs/adr/026)
  // is already scoped to the patch it came from. Neither is a choice, so
  // neither gets a picker.
  let fixed = $derived(isEdit || !!lockSlug);

  // The zone the times in this form are written in (docs/adr/045). It
  // follows the hosting patch, because an event inherits its patch's zone
  // unless it says otherwise — so picking a patch is what sets the clock
  // the boxes below are read in.
  let timezone = $state('');
  // What the patch would give this event on its own. The control appears
  // only when the two differ — a touring band's out-of-town date — because
  // a field that must be filled for every event is a field filled wrong.
  let patchTimezone = $state('');
  let zoneOverridden = $state(false);

  // Whether a typed zone names a place this browser can resolve. Shared
  // with patch settings and matched by the server, which is the authority;
  // this is so a typo is visible before a save round trip rather than
  // after it. A fixed-offset name like EST is refused here too — see
  // isPlaceZone.
  const isValidZone = isPlaceZone;

  // What zone this event would get from its patch alone. Fetched rather
  // than assumed: an event payload's zone arrives already resolved, so an
  // inheriting event and one pinning its patch's zone are indistinguishable
  // in it, and guessing the instance's here would make every save freeze a
  // copy of a zone the event was happily inheriting.
  //
  // The same fetch carries `viewer_trusted` — whether this viewer's
  // trusted-contributor grant, quilt-wide or scoped to this one patch,
  // reaches it (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-
  // carries-its-calendar). It is read here rather than asked separately,
  // since every path that sets the hosting patch already calls this.
  let hostingViewerTrusted = $state(false);
  // The patch's membership policy, for the line that tells a suggester what
  // would spare them the review (JoinToPost). Read from the same fetch.
  let hostingMembershipPolicy = $state('');
  // The patch's `follower_permissions.events`, which the ADR makes a ceiling
  // on the tier rather than a default for it. The node payload already
  // carries the whole blob, so this is read from the fetch the form makes
  // anyway rather than asked for separately. Absent reads as allowed, which
  // is what the server's own default says about a patch that has never
  // opened its rules editor.
  let followersMayHaveEvents = $state(true);
  async function loadPatchZone(slug) {
    const fallback = getInstanceTimezone() || '';
    if (!slug) {
      patchTimezone = fallback;
      hostingViewerTrusted = false;
      hostingMembershipPolicy = '';
      followersMayHaveEvents = true;
      return;
    }
    try {
      const data = await api(`nodes/${slug}`);
      const node = data.node || data;
      patchTimezone = node.timezone || fallback;
      hostingViewerTrusted = data.viewer_trusted === true;
      hostingMembershipPolicy = node.membership_policy || '';
      followersMayHaveEvents = node.follower_permissions?.events !== false;
    } catch {
      patchTimezone = fallback;
      hostingViewerTrusted = false;
      hostingMembershipPolicy = '';
      followersMayHaveEvents = true;
    }
  }
  // Set when a submit came back pending_review — the form is replaced by
  // a confirmation instead of navigating to an event nobody else can see.
  let pendingReviewers = $state('');
  let loadingPatch = $state(true);
  let submitting = $state(false);
  let error = $state('');

  $effect(() => {
    if (isEdit) {
      // Read here so the form reloads when "Edit every date instead"
      // changes only the query string.
      loadEvent(seriesScope);
    } else if (lockSlug) {
      loadLockedNode();
    } else {
      // Nothing to fetch: the picker loads its corpus on first focus.
      loadingPatch = false;
    }
  });

  async function loadEvent(wholeSeries) {
    loadingPatch = true;
    seriesId = '';
    dateOfSeries = '';
    fromDate = '';
    loadedDays = '';
    try {
      let event = await api(`events/${eventId}`);
      const thisDate = event;
      if (event.series_id && wholeSeries) {
        // The every-date edit. The series answers in an event's shape,
        // with the first date's times, so everything below reads it as is.
        const series = await api(`event-series/${event.series_id}`);
        seriesId = series.id;
        const state = repeatState(series.repeat);
        repeatChoice = state.choice;
        repeatInterval = state.interval;
        repeatDays = state.weekdays;
        repeatUntil = state.until;
        // From this date on, the two time boxes are this date's; for
        // every date they are the first one's, which is what the rule
        // counts from.
        event = wholeSeries === 'from'
          ? { ...series, starts_at: thisDate.starts_at, ends_at: thisDate.ends_at }
          : series;
      } else {
        dateOfSeries = event.series_id || '';
      }
      title = event.title || '';
      description = event.description || '';
      nodeId = event.node_id || '';
      location = event.location || '';
      imageUrl = event.image_url || '';
      imageAlt = event.image_alt || '';
      eventUrl = event.event_url || '';
      paidEvent = event.admission === 'paid';
      aiUse = event.ai_use ?? null;
      imageAi = event.image_ai ?? null;
      imported = !!event.source_id;
      visibility = event.visibility || 'public';
      eventStatus = event.status || '';
      coEditing = event.viewer_co_edits === true;
      initialLinks = event.links || [];
      coHosts = savedCoHosts();
      // Read in the event's zone, not the editor's: an organizer editing a
      // Lancaster show sees 8:00 PM whether they are in Lancaster or on
      // tour, because 8pm is the fact they are editing.
      timezone = event.timezone || '';
      startsAt = toZonedInputValue(event.starts_at, timezone);
      endsAt = toZonedInputValue(event.ends_at, timezone);
      if (seriesId) {
        if (wholeSeries === 'from') fromDate = startsAt.slice(0, 10);
        loadedDays = daysOf(repeatRule, startsAt);
      }
      hostingPatch = {
        id: event.node_id,
        name: event.node_name || '',
        slug: event.node_slug || '',
        status: event.node_status || '',
      };
      await loadPatchZone(event.node_slug);
      zoneOverridden = !!timezone && !!patchTimezone && timezone !== patchTimezone;
    } catch (e) {
      error = e.message || 'Failed to load event';
    } finally {
      loadingPatch = false;
    }
  }

  async function loadLockedNode() {
    loadingPatch = true;
    try {
      const data = await api(`nodes/${lockSlug}`);
      const node = data.node || data;
      nodeId = node.id;
      hostingPatch = {
        id: node.id,
        name: node.name,
        slug: node.slug,
        status: data.is_unclaimed ? 'unclaimed' : node.status || 'active',
      };
      hostingViewerTrusted = data.viewer_trusted === true;
      hostingMembershipPolicy = node.membership_policy || '';
      followersMayHaveEvents = node.follower_permissions?.events !== false;
      patchTimezone = node.timezone || getInstanceTimezone() || '';
      if (!isEdit) timezone = patchTimezone;
    } catch (e) {
      error = e.message || 'Failed to load patch';
    } finally {
      loadingPatch = false;
    }
  }

  // The patches this person may post straight to: active admin and member
  // rows, matching the server's userHasNodeRole, asked for by role rather
  // than filtered out of the whole relationship list. A pending request
  // carries role='member' and must never count here: the picker would label
  // the row "member", the button would say Create Event, and the server
  // would make a submission. The server's role filter is active rows only.
  let activeRoles = $state(new Map());

  function loadActiveRoles() {
    return allMyMemberships({ role: 'admin,member' })
      .then((rows) => {
        activeRoles = new Map(rows.filter((m) => m.status === 'active').map((m) => [m.node_slug, m.role]));
      })
      .catch(() => {
        activeRoles = new Map();
      });
  }

  $effect(() => {
    loadActiveRoles();
  });

  // Who may post straight to a patch, mirroring CreateEvent (docs/adr/026):
  // members and admins of an active patch, the instance admin anywhere, and
  // a trusted contributor. Everybody else may still suggest, and the field
  // says so rather than finding out on submit.
  //
  // Trust is given by whoever would otherwise review
  // (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md):
  // an instance admin on an unclaimed patch, at either scope, and the
  // patch's own admins on an active one. The quilt-wide flag is never read
  // for an active patch.
  //
  // `viewerTrusted` is the patch's own `viewer_trusted`, which answers for
  // whichever granter applies. The picker's bulk preview below has not
  // fetched most rows and passes nothing, so it falls back to what the
  // signed-in user carries: the flag for unclaimed patches, and the list of
  // patches that gave the grant for active ones. The one decision that
  // actually gates the button and the review notice, the chosen patch,
  // passes its own fetched value.
  let patchTrustedSlugs = $derived(new Set(getPatchTrustedOn().map((p) => p.slug)));
  function postsDirectly(status, slug, viewerTrusted) {
    if (isAdmin()) return true;
    if (status === 'unclaimed') return viewerTrusted ?? isTrustedContributor();
    const role = activeRoles.get(slug);
    return role === 'member' || role === 'admin' || (viewerTrusted ?? patchTrustedSlugs.has(slug));
  }

  // Posting on the patch's grant and nothing else: outside the room, so the
  // event is public and the form offers no other tier (decision 3). The
  // server refuses one.
  let onPatchGrant = $derived.by(() => {
    if (!hostingPatch || hostingPatch.status !== 'active' || isAdmin()) return false;
    const role = activeRoles.get(hostingPatch.slug);
    return hostingViewerTrusted && role !== 'member' && role !== 'admin';
  });

  // Why a suggestion would be refused, in the words the server would use.
  // A patch that will not take one is shown and refused with the reason
  // rather than hidden (CONTEXT.md "Patch picker") — absence would read as
  // "not on this quilt".
  function refusalFor(node) {
    if (!getSubmissionsEnabled()) return 'not taking suggestions';
    if (node.status === 'active' && !node.accept_event_suggestions) {
      return 'not taking suggestions';
    }
    return '';
  }

  function hostingPatchProvider() {
    return reachablePatchPickerProvider((n) => {
      const direct = postsDirectly(n.status, n.slug);
      const refusal = direct ? '' : refusalFor(n);
      return {
        type: n.status === 'unclaimed' ? 'Unclaimed patches' : 'Patches',
        // Your own patches wear the standing that lets you post to them;
        // everything else says what pressing the button will actually do.
        sublabel: direct
          ? activeRoles.get(n.slug) || (patchTrustedSlugs.has(n.slug) ? 'trusted contributor' : '')
          : refusal || 'will be reviewed',
        disabled: !!refusal,
        id: n.id,
        status: n.status,
      };
    });
  }

  async function choosePatch(item) {
    hostingPatch = {
      id: item.id,
      name: item.label,
      slug: item.slug,
      status: item.status,
    };
    nodeId = item.id;
    // A patch cannot co-host its own event; the server refuses that link.
    coHosts = coHosts.filter((r) => r.slug !== item.slug);
    // A new event follows the patch it is being posted to, so picking a
    // patch is what sets the clock this form is written in.
    await loadPatchZone(item.slug);
    if (!isEdit && !zoneOverridden) timezone = patchTimezone;
  }

  function clearPatch() {
    hostingPatch = null;
    nodeId = '';
    // Without a patch there is no zone to inherit, so the form falls back
    // to the editor's own clock rather than keeping the last patch's.
    if (!zoneOverridden) {
      timezone = '';
      patchTimezone = '';
    }
  }

  // A pick the server will hold for review. Drives the button, so the label
  // promises what the patch actually allows.
  let willReview = $derived(
    !!hostingPatch && !postsDirectly(hostingPatch.status, hostingPatch.slug, hostingViewerTrusted)
  );
  let reviewers = $derived(
    hostingPatch?.status === 'unclaimed' ? 'quilt admins' : 'patch admins'
  );

  // The tier control is for people posting to their own patch. A suggestion
  // is public whatever it asks for (docs/adr/026) and the server says so, so
  // the form does not offer a choice it cannot keep. Nor does a co-host's:
  // the tier is read against the owner's Follower Permissions, and the
  // server refuses a co-host who changes it.
  let showTierControl = $derived(!!hostingPatch && !willReview && !coEditing && !onPatchGrant);

  // Mirrors the server's userSpeaksForNode, the standing the link handshake
  // asks for (docs/adr/032, docs/adr/057): instance admins, the patch's
  // admins, and a trusted contributor whose grant reaches it while it is
  // unclaimed. Same rule as EventLinks, which carries the reasoning.
  let trustedSlugs = $derived(new Set(getTrustedPatches().map((p) => p.slug)));
  function speaksFor(slug, status, viewerTrusted = false) {
    if (isAdmin()) return true;
    if (activeRoles.get(slug) === 'admin') return true;
    if (status !== 'unclaimed') return false;
    return viewerTrusted || isTrustedContributor() || trustedSlugs.has(slug);
  }

  // Co-hosts are chosen by whoever speaks for the hosting patch, on an event
  // that publishes: a suggestion is not an active event, and only active
  // events take links. A co-host editing someone else's event chooses
  // nobody, because adding hosts is the owner's arrangement to make.
  let canChooseCoHosts = $derived(
    !!hostingPatch &&
      !coEditing &&
      speaksFor(hostingPatch.slug, hostingPatch.status, hostingViewerTrusted) &&
      (isEdit ? eventStatus === 'active' : !willReview)
  );

  // Co-hosting is for public events
  // (docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-share-the-pen.md):
  // a confirmed link never widens who may read an event, so a co-host could
  // not read a followers or members event it was named on, and the server
  // refuses edit rights there. The field shows only while the event is
  // public, and the save sends no co-host changes otherwise.
  // Nor on a repeating event: a link is made to one event, so naming a
  // co-host here would put them on the first date and no other. A co-host
  // is added on the date it is for.
  let coHostsOffered = $derived(canChooseCoHosts && visibility === 'public' && !repeatRule && !seriesId);

  // The picker's rows as the saved links have them: what an edit starts
  // from, and what is left when the audience stops being public.
  function savedCoHosts() {
    return initialLinks.map((l) => ({
      id: l.node_id,
      slug: l.node_slug,
      name: l.node_name || l.node_slug,
      status: l.node_status || '',
      can_edit: l.can_edit === true,
      link: l,
    }));
  }

  // Leaving public drops whatever the picker held that was not saved, so
  // picks made for a public event are not sent for a narrower one, nor
  // brought back unasked if the audience is switched back.
  function onTierChange(e) {
    if (e.currentTarget.value !== 'public') coHosts = savedCoHosts();
  }

  // Turns the picker's rows into link requests once the event is saved: a
  // new row is a request (carrying its edit rights, which only this side may
  // grant), a dropped row is a removal, and a changed checkbox is a PATCH.
  // Each call is its own, so one refusal does not cost the rest; the names
  // that failed come back for one toast.
  async function applyCoHosts(id) {
    const failed = [];
    const before = new Map(initialLinks.map((l) => [l.node_slug, l]));
    const after = new Set(coHosts.map((r) => r.slug));
    for (const l of initialLinks) {
      if (after.has(l.node_slug)) continue;
      try {
        await api(`events/${id}/links/${l.node_id}`, { method: 'DELETE' });
      } catch (e) {
        failed.push(`${l.node_name}: ${e.data?.error || e.message}`);
      }
    }
    for (const r of coHosts) {
      const prev = before.get(r.slug);
      try {
        if (!prev) {
          await api(`events/${id}/links`, { method: 'POST', body: { target: r.slug, can_edit: r.can_edit } });
        } else if ((prev.can_edit === true) !== r.can_edit) {
          await api(`events/${id}/links/${prev.node_id}`, { method: 'PATCH', body: { can_edit: r.can_edit } });
        }
      } catch (e) {
        failed.push(`${r.name}: ${e.data?.error || e.message}`);
      }
    }
    return failed;
  }

  function reportCoHostFailures(failed) {
    if (failed.length) showToast(`Saved, but not every co-host change went through. ${failed.join('. ')}`, 'error');
  }

  // Who may make an event repeat, mirroring the server's seriesEditable:
  // a member or admin of an active patch, or a trusted contributor its own
  // admins named, and on an unclaimed one whoever the instance admin's
  // grant reaches, or an instance admin. Narrower
  // than who posts directly: an instance admin with no role on a patch
  // that has its own admins can add a date to its calendar but not stand
  // a rule on it (docs/adr/115). A suggestion is one date.
  let canRepeat = $derived.by(() => {
    if (!hostingPatch) return false;
    if (hostingPatch.status === 'unclaimed') return isAdmin() || hostingViewerTrusted;
    const role = activeRoles.get(hostingPatch.slug);
    return role === 'member' || role === 'admin' || hostingViewerTrusted;
  });
  let showRepeat = $derived(!!seriesId || (!isEdit && canRepeat));
  let repeatRule = $derived(
    showRepeat
      ? buildRepeat({ choice: repeatChoice, interval: repeatInterval, weekdays: repeatDays, until: repeatUntil }, repeatParts)
      : null
  );

  // What the patch allows. Where Follower Permissions has events switched
  // off, the followers tier is not offered — it would be read down to
  // members-only on every read path, and a control that promises otherwise
  // is the thing the ceiling exists to stop. An event that already says
  // 'followers' keeps saying it: the switch is read, never written, so the
  // option stays on screen for the row that holds it.
  let tierOptions = $derived(
    followersMayHaveEvents || visibility === 'followers'
      ? ['public', 'followers', 'members']
      : ['public', 'members']
  );
  const TIER_LABELS = {
    public: 'Public',
    followers: 'Followers',
    members: 'Members only',
  };

  // An admin of this patch can go and change the switch; anyone else is
  // being told a fact about where they are.
  let canEditRules = $derived(
    isAdmin() || activeRoles.get(hostingPatch?.slug) === 'admin'
  );

  // The trust ask (docs/adr/2026-09-18-..., decision 7): offered exactly
  // where the review cost is being paid — a new event about to queue on an
  // unclaimed patch, with that patch preselected. Not on an edit: the ask is
  // about the events this person hasn't posted yet, and an edit's own door
  // is already fixed. Not for an instance admin or anyone whose grant
  // already reaches this patch: willReview is false for both, same as the
  // notice it sits under.
  let showTrustAsk = $derived(
    !isEdit && !!hostingPatch && hostingPatch.status === 'unclaimed' && willReview
  );

  // The ask itself, its states and its request live in TrustAsk, which the
  // patch's own page also renders
  // (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md,
  // decision 11). The form holds only what it needs to lead there.
  let trustAskRef = $state(null);
  let trustReady = $state(false);
  let trustCanAsk = $state(false);
  let trustPatch = $derived(
    hostingPatch ? { id: hostingPatch.id, slug: hostingPatch.slug, name: hostingPatch.name } : null
  );

  // The Repeats control is absent for a suggester on an unclaimed patch, and
  // an absent control explains nothing. A line stands where it would be and
  // leads to the same ask: one panel and one request, so the button opens
  // the panel above and brings it into view; it does not render a second.
  // Shown under exactly the ask's own condition, which already rules out
  // an edit, an active patch, an instance admin and anyone the grant
  // reaches (all of whom either have the control or are owed no ask). A
  // waiting request and a decline still in its cooldown are both said above
  // already, so the line keeps its sentence and drops its button.
  let showRepeatHint = $derived(showTrustAsk && trustReady && !showRepeat);

  // The same place on an active patch, for the same reason: a new event
  // about to queue for that patch's admins.
  let showJoinToPost = $derived(
    !isEdit && !!hostingPatch && hostingPatch.status === 'active' && willReview
  );


  function validate() {
    if (!title.trim()) return 'Title is required';
    if (!nodeId) return 'Please select a patch';
    if (!startsAt) return 'Start date/time is required';
    if (seriesId && !repeatRule) return 'Choose how this event repeats, or use Stop repeating on the event page.';
    if (repeatRule && endsAt && endsAt <= startsAt) return 'A repeating event has to end after it starts.';
    if (repeatRule?.until && repeatRule.until < startsAt.slice(0, 10)) return 'The last date cannot be before the first.';
    if (timezone && !isValidZone(timezone))
      return 'Timezone must name a place, like America/New_York. A fixed-offset name like EST is an hour wrong for half the year.';
    if (!imported) {
      const missing = aiAnswerMissing(getAiDisclosure(), aiUse, ...(imageUrl.trim() ? [imageAi] : []));
      if (missing) return missing;
    }
    return '';
  }

  async function handleSubmit() {
    const validationError = validate();
    if (validationError) {
      error = validationError;
      return;
    }

    error = '';
    submitting = true;
    try {
      const body = {
        title: title.trim(),
        description: description.trim() || undefined,
        node_id: nodeId,
        location: location.trim() || undefined,
        starts_at: fromZonedInputValue(startsAt, timezone),
        ends_at: fromZonedInputValue(endsAt, timezone),
        // Sent only when it differs from what the patch would supply, so an
        // ordinary event stays inheriting rather than freezing a copy.
        timezone: timezone && timezone !== patchTimezone ? timezone : undefined,
        image_url: imageUrl.trim(),
        image_alt: imageAlt.trim(),
        event_url: eventUrl.trim(),
        // Always sent: a key left out of a PATCH is a stored answer kept,
        // and unticking the box is the only way to take "paid" back.
        admission: imported ? undefined : admissionField(paidEvent),
        visibility,
        ai_use: imported ? undefined : aiField(getAiDisclosure(), aiUse),
        // No image, no answer about one: a removed image takes its answer with it.
        image_ai: imported ? undefined : aiField(getAiDisclosure(), imageUrl.trim() ? imageAi : null),
      };
      if (seriesId) {
        // The series holds its own zone, and "" hands it back to the patch.
        const result = await api(`event-series/${seriesId}`, {
          method: 'PATCH',
          // Stated in full: a field left out is a field kept, and this
          // form has no other way to empty a description or an end time.
          body: {
            ...body,
            description: description.trim(),
            location: location.trim(),
            timezone: body.timezone || '',
            ends_at: body.ends_at || '',
            repeat: repeatRule,
            from: fromDate || undefined,
          },
        });
        showToast(fromDate ? 'This date and later ones updated' : 'Every upcoming date updated', 'success');
        navigate(result.next_event_id ? `/events/${result.next_event_id}` : `/patches/${hostingPatch.slug}/events`);
      } else if (isEdit) {
        const result = await api(`events/${eventId}`, { method: 'PATCH', body });
        if (result?.status === 'pending_review') {
          // A non-trusted creator's edit on an unclaimed patch goes back
          // through review (docs/adr/026).
          pendingReviewers = reviewers;
          showToast('Submitted for review', 'success');
        } else {
          const failed = coHostsOffered ? await applyCoHosts(eventId) : [];
          showToast('Event updated', 'success');
          reportCoHostFailures(failed);
          navigate(`/events/${eventId}`);
        }
      } else {
        const result = await api('events', { method: 'POST', body: repeatRule ? { ...body, repeat: repeatRule } : body });
        if (result?.status === 'pending_review') {
          pendingReviewers = reviewers;
          showToast('Submitted for review', 'success');
        } else {
          const failed = coHostsOffered && coHosts.length ? await applyCoHosts(result.id) : [];
          showToast(repeatRule ? 'Repeating event created' : 'Event created', 'success');
          reportCoHostFailures(failed);
          navigate(`/events/${result.id}`);
        }
      }
    } catch (e) {
      error = e.message || (isEdit ? 'Failed to update event' : 'Failed to create event');
      showToast('Something went wrong. Please try again.', 'error');
    } finally {
      submitting = false;
    }
  }
</script>

<!-- The trust ask (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-
     carries-its-calendar, decision 7): rendered under the two places this
     form already tells someone their event will be reviewed — the locked
     door's heading and the picker's field hint. A snippet rather than two
     copies, since both spots gate on the same `showTrustAsk`, which already
     rules out an active patch, an instance admin, and anyone whose grant
     already reaches this patch. Only one of the two spots renders at a
     time, so there is one TrustAsk and `trustAskRef` is it. -->
{#snippet trustAsk()}
  {#if showTrustAsk}
    <TrustAsk bind:this={trustAskRef} bind:ready={trustReady} bind:canAsk={trustCanAsk} patch={trustPatch} />
  {:else if showJoinToPost}
    <!-- On an active patch what spares a suggester the review is
         membership, offered by the patch's own policy (decision 6). Joining
         happens in a sheet over the form, so a half-written event is kept,
         and the form is a member's form the moment it succeeds. -->
    <JoinToPost
      slug={hostingPatch.slug}
      patchName={hostingPatch.name}
      membershipPolicy={hostingMembershipPolicy}
      onChanged={loadActiveRoles}
    />
  {/if}
{/snippet}

<div class="lt-fade-in">
  <div class="container-narrow">
    <div>
      {#if pendingReviewers}
        <div class="lt-card pending-confirm">
          <h2>Submitted for review</h2>
          <p class="lt-muted">
            The {pendingReviewers} will look at it. Your event will appear on
            the calendar once it's approved.
          </p>
          <div class="lt-actions field-actions">
            {#if lockSlug}
              <a
                href="/patches/{lockSlug}"
                class="lt-btn lt-btn-primary"
                onclick={(e) => { e.preventDefault(); navigate(`/patches/${lockSlug}`); }}
              >Back to patch</a>
            {:else}
              <a
                href="/events"
                class="lt-btn lt-btn-primary"
                onclick={(e) => { e.preventDefault(); navigate('/events'); }}
              >Back to events</a>
            {/if}
          </div>
        </div>
      {:else}
      <!-- The heading follows who is posting, not which door they came in
           through (docs/adr/026): a member or admin of the patch posts
           directly, and only an outsider's event is held for review. Both
           reach this form from the patch page, and an admin whose own form
           said "will be reviewed" was reading somebody else's sentence.
           `willReview` is false until the locked patch has loaded, so the
           heading waits for it rather than flipping mid-load. -->
      {#if seriesId && fromDate}
        <h1>Edit this date and later ones</h1>
        <p class="lt-muted" style="margin-bottom: 1.5rem;">
          Changes here apply from this date on. Earlier dates, and any date
          that was edited on its own, stay as they are.
          <a
            href="/events/{eventId}/edit?all=1"
            onclick={(e) => { e.preventDefault(); navigate(`/events/${eventId}/edit?all=1`, { force: true }); }}
          >Edit every date instead</a>
        </p>
      {:else if seriesId}
        <h1>Edit every date</h1>
        <p class="lt-muted" style="margin-bottom: 1.5rem;">
          Changes here apply to every upcoming date of this repeating event.
          Dates that already happened, and any date that was edited on its
          own, stay as they are.
          <a
            href="/events/{eventId}/edit?all=from"
            onclick={(e) => { e.preventDefault(); navigate(`/events/${eventId}/edit?all=from`, { force: true }); }}
          >Edit only this date and later ones</a>
        </p>
      {:else if isEdit}
        <h1>Edit <VocabLabel term="event" /></h1>
        <p class="lt-muted" style="margin-bottom: 1.5rem;">Update your event details.</p>
        {#if dateOfSeries}
          <p class="series-note">
            This is one date of a repeating event. Saving here changes this
            date only, and it will no longer change with the others.
            <a
              href="/events/{eventId}/edit?all=1"
              onclick={(e) => { e.preventDefault(); navigate(`/events/${eventId}/edit?all=1`, { force: true }); }}
            >Edit every date instead</a>
            {' or '}
            <a
              href="/events/{eventId}/edit?all=from"
              onclick={(e) => { e.preventDefault(); navigate(`/events/${eventId}/edit?all=from`, { force: true }); }}
            >this date and later ones</a>
          </p>
        {/if}
      {:else if lockSlug && !hostingPatch && !error}
        <h1>New <VocabLabel term="event" /></h1>
        <p class="lt-muted" style="margin-bottom: 1.5rem;">Loading patch...</p>
      {:else if lockSlug && willReview}
        <h1>Suggest an <VocabLabel term="event" /></h1>
        <p class="lt-muted" style="margin-bottom: 1.5rem;">
          Suggest an event{hostingPatch ? ` for ${hostingPatch.name}` : ''}. It will be reviewed before it appears.
        </p>
        {@render trustAsk()}
      {:else if lockSlug}
        <h1>Create <VocabLabel term="event" /></h1>
        <p class="lt-muted" style="margin-bottom: 1.5rem;">
          Add an event for {hostingPatch?.name || 'this patch'}. It appears as soon as you save it.
        </p>
      {:else}
        <h1>Create <VocabLabel term="event" /></h1>
        <p class="lt-muted" style="margin-bottom: 1.5rem;">Schedule a new event for your community.</p>
      {/if}

      <form onsubmit={(e) => { e.preventDefault(); handleSubmit(); }}>
        <div class="field">
          <label class="lt-label" for="title"><span>Title <span class="lt-required">*</span></span></label>
          <input class="lt-field" id="title" type="text" bind:value={title} disabled={submitting} required />
        </div>

        <div class="field">
          <label class="lt-label" for="description">Description</label>
          <textarea class="lt-field" id="description" bind:value={description} rows="4" disabled={submitting}></textarea>
        </div>

        {#if askAi}
          <div class="field">
            <AIUseQuestion bind:value={aiUse} disabled={submitting} />
          </div>
        {/if}

        <div class="field">
          <label class="lt-label" for="node"><span>Hosting Patch <span class="lt-required">*</span></span></label>
          {#if fixed}
            <!-- Stated, not asked. An edit cannot move an event between
                 patches and a suggestion goes to the patch you came from,
                 so a control here would be a dropdown that refuses to open. -->
            {#if loadingPatch}
              <p class="fixed-patch lt-muted">Loading…</p>
            {:else if hostingPatch}
              <p class="fixed-patch">{hostingPatch.name}</p>
            {:else}
              <p class="lt-muted" style="font-size: 0.85rem;">
                {error || 'Could not load this patch.'}
              </p>
            {/if}
          {:else if hostingPatch}
            <span class="chosen-patch">
              {hostingPatch.name}
              <button
                type="button"
                class="chip-x"
                title="Choose a different patch"
                disabled={submitting}
                onclick={clearPatch}
              >
                <X size={11} />
              </button>
            </span>
          {:else}
            <WorkspaceSearch
              variant="picker"
              matchField
              browse
              inputId="node"
              placeholder="Find a patch…"
              provider={hostingPatchProvider}
              onSelect={choosePatch}
            />
          {/if}
          {#if !fixed && willReview}
            <p class="lt-hint image-hint">
              You aren't a member of this patch, so the {reviewers} will look
              at your event before it appears.
            </p>
            {@render trustAsk()}
          {/if}
        </div>

        {#if showTierControl}
          <div class="field">
            <label class="lt-label" for="event-visibility">Who can see this</label>
            <select class="lt-field" id="event-visibility" bind:value={visibility} onchange={onTierChange} disabled={submitting}>
              {#each tierOptions as tier (tier)}
                <option value={tier}>{TIER_LABELS[tier]}</option>
              {/each}
            </select>
            {#if !followersMayHaveEvents}
              <p class="lt-hint image-hint">
                Followers can't see this patch's non-public events. That is set
                at the patch level, under
                {#if canEditRules}<a
                  href="/patches/{hostingPatch.slug}/governance/rules/propose"
                  onclick={(e) => { e.preventDefault(); navigate(`/patches/${hostingPatch.slug}/governance/rules/propose`); }}
                >Follower Permissions</a>{:else}Follower Permissions{/if}.
              </p>
            {/if}
          </div>
        {/if}

        <!-- After who can see this, because it depends on it: changing the
             audience shows or hides this field below the select rather than
             moving the form above it. -->
        {#if coHostsOffered}
          <div class="field">
            <label class="lt-label" for="co-hosts">Co-hosts</label>
            <CoHostPicker bind:rows={coHosts} hostSlug={hostingPatch.slug} disabled={submitting} />
            <p class="lt-hint image-hint">
              A patch you don't run confirms before the event shows on its
              calendar. Can edit lets that patch's admins change everything
              here except who can see it.
            </p>
          </div>
        {:else if canChooseCoHosts}
          <div class="field">
            <p class="lt-hint image-hint">Co-hosts are for public events.</p>
          </div>
        {/if}

        <div class="field">
          <label class="lt-label" for="location">Location</label>
          <input class="lt-field" id="location" type="text" bind:value={location} placeholder="Where is this happening?" disabled={submitting} />
        </div>

        <!-- Where the event already lives on the web: tickets, the venue's
             own listing, the RSVP form. Events pulled from a calendar feed
             fill this in from the feed (docs/adr/079). -->
        <div class="field">
          <label class="lt-label" for="event-url">Event page</label>
          <input class="lt-field" id="event-url" type="url" bind:value={eventUrl} disabled={submitting} placeholder="https://..." />
          <p class="lt-hint image-hint">
            Where to buy tickets or read more, if this event has a page
            somewhere else.
          </p>
        </div>

        <!-- Not asked of an imported event: nobody here wrote it, and the
             importer never answers for it. -->
        {#if !imported}
          <div class="field">
            <label class="lt-check">
              <input type="checkbox" bind:checked={paidEvent} disabled={submitting} />
              <span>Paid event</span>
            </label>
          </div>
        {/if}

        <div class="field">
          <label class="lt-label" for="image-url">Image address</label>
          <input class="lt-field" id="image-url" type="url" bind:value={imageUrl} disabled={submitting} placeholder="https://..." />
          <p class="lt-hint image-hint">
            Link a flyer or photo you already have online. Patchwork points at
            it and never keeps a copy.
          </p>
        </div>

        <!-- The description only appears once there is something to describe.
             Asking for alt text beside an empty address is a field with no
             referent. -->
        {#if imageUrl.trim()}
          <div class="field">
            <label class="lt-label" for="image-alt">Describe the image</label>
            <input class="lt-field" id="image-alt" type="text" bind:value={imageAlt} disabled={submitting} placeholder="Flyer for the March show" />
            <p class="lt-hint image-hint">
              Read aloud by screen readers, and shown if the image stops
              loading.
            </p>
          </div>
          {#if askAi}
            <div class="field">
              <AIUseQuestion bind:value={imageAi} legend="Was AI used to make this image?" disabled={submitting} />
            </div>
          {/if}
        {/if}

        <div class="lt-field-row">
          <div class="field">
            <label class="lt-label" for="starts-at"><span>Starts At <span class="lt-required">*</span></span></label>
            <input class="lt-field" id="starts-at" type="datetime-local" bind:value={startsAt} disabled={submitting} required />
          </div>
          <div class="field">
            <label class="lt-label" for="ends-at">Ends At</label>
            <input class="lt-field" id="ends-at" type="datetime-local" bind:value={endsAt} disabled={submitting} />
          </div>
        </div>

        {#if showRepeat}
          <div class="field">
            <label class="lt-label" for="event-repeat">Repeats</label>
            <select class="lt-field" id="event-repeat" bind:value={repeatChoice} disabled={submitting || !repeatParts}>
              {#each repeatOptions as option (option.id)}
                {#if option.id !== 'none' || !seriesId}
                  <option value={option.id}>{option.label}</option>
                {/if}
              {/each}
            </select>
            {#if !repeatParts}
              <p class="lt-hint image-hint">Pick a start date to choose how this repeats.</p>
            {/if}
          </div>

          {#if repeatChoice !== 'none' && repeatParts}
            <div class="lt-field-row">
              <div class="field">
                <label class="lt-label" for="event-repeat-interval">Every</label>
                <select class="lt-field" id="event-repeat-interval" bind:value={repeatInterval} disabled={submitting}>
                  {#each (repeatChoice === 'weekly' ? [1, 2, 3, 4] : [1, 2, 3, 4, 6, 12]) as n (n)}
                    <option value={n}>{n === 1 ? (repeatChoice === 'weekly' ? 'Week' : 'Month') : `${n} ${repeatChoice === 'weekly' ? 'weeks' : 'months'}`}</option>
                  {/each}
                </select>
              </div>
              <div class="field">
                <label class="lt-label" for="event-repeat-until">Last date</label>
                <input class="lt-field" id="event-repeat-until" type="date" bind:value={repeatUntil} min={startsAt.slice(0, 10)} disabled={submitting} />
              </div>
            </div>

            {#if repeatChoice === 'weekly'}
              <fieldset class="repeat-days">
                <legend class="lt-label">On</legend>
                <div class="repeat-day-row">
                  {#each WEEK_ORDER as day (day)}
                    <!-- The day the event starts on is always one of its
                         days, so that box is stated rather than offered. -->
                    <label class="repeat-day">
                      <input
                        type="checkbox"
                        checked={day === repeatParts.weekday || repeatDays.includes(day)}
                        disabled={submitting || day === repeatParts.weekday}
                        onchange={() => toggleRepeatDay(day)}
                        aria-label={DAY_NAMES[day]}
                      />
                      <span>{DAY_SHORT[day]}</span>
                    </label>
                  {/each}
                </div>
              </fieldset>
            {/if}

            <p class="lt-hint image-hint">
              Each date is added to the calendar as its own event, about three
              months ahead, and more are added as time passes. Leave the last
              date empty to keep going until you end it.
            </p>
          {/if}
        {:else if showRepeatHint}
          <p class="lt-hint image-hint">
            Only trusted contributors can make an event repeat here.
            {#if trustCanAsk}
              <button type="button" class="link-button trust-ask-btn" onclick={() => trustAskRef?.open()}>Ask to be one.</button>
            {/if}
          </p>
        {/if}

        <!--
          The zone the boxes above are written in. Said out loud only when
          the editor is somewhere else, because an organizer posting a show
          at their own venue in their own city is not doing a conversion and
          does not need to be told about one (docs/adr/045).
        -->
        {#if timezone && !sameZoneAsViewer(timezone)}
          <p class="zone-note lt-muted">
            Times are in {timezone.replace(/_/g, ' ')}{zoneOverridden ? '' : ", this patch's timezone"}.
          </p>
        {/if}

        <div class="field">
          {#if zoneOverridden}
            <label class="lt-label" for="event-timezone">Timezone</label>
            <input
              class="lt-field"
              id="event-timezone"
              type="text"
              bind:value={timezone}
              disabled={submitting}
              placeholder={patchTimezone || 'America/New_York'}
            />
            <p class="lt-muted">
              An IANA name. Clear it to go back to
              {patchTimezone ? patchTimezone.replace(/_/g, ' ') : "the patch's timezone"}.
              {#if timezone && !isValidZone(timezone)}
                <span class="zone-invalid">Not a place this quilt keeps time in. Try America/New_York.</span>
              {/if}
            </p>
          {:else}
            <button type="button" class="link-button" onclick={() => (zoneOverridden = true)} disabled={submitting}>
              This event is in a different timezone
            </button>
          {/if}
        </div>

        {#if seriesId && loadedDays && daysOf(repeatRule, startsAt) !== loadedDays}
          <p class="series-note">
            This changes which days the event falls on. Upcoming dates on
            the old days will be removed and new ones added, so links to
            the old dates will stop working.
          </p>
        {/if}

        {#if error}
          <p class="lt-error-text">{error}</p>
        {/if}

        <div class="lt-actions field-actions">
          <button type="submit" class="lt-btn lt-btn-primary" disabled={submitting || !nodeId}>
            {submitting ? 'Saving...' : seriesId && fromDate ? 'Save This and Later Dates' : seriesId ? 'Save Every Date' : isEdit ? 'Save Changes' : willReview ? 'Suggest Event' : 'Create Event'}
          </button>
          <button
            type="button"
            class="lt-btn lt-btn-secondary"
            onclick={() => navigate(isEdit ? `/events/${eventId}` : lockSlug ? `/patches/${lockSlug}` : '/dashboard')}
          >
            Cancel
          </button>
        </div>
      </form>
      {/if}
    </div>
  </div>
</div>

<style>
  .trust-ask-btn {
    padding: 0;
    border: none;
    background: none;
    font: inherit;
    font-size: inherit;
    color: var(--color-primary);
    cursor: pointer;
    text-decoration: underline;
  }

  .series-note {
    margin: -0.75rem 0 1.5rem;
    padding: 0.6rem 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
    font-size: 0.9rem;
  }
  .repeat-days {
    border: none;
    padding: 0;
    margin: 0 0 0.75rem;
  }
  .repeat-day-row {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem 0.9rem;
  }
  .repeat-day {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    font-size: 0.9rem;
  }

  .zone-note {
    margin: -0.25rem 0 0.75rem;
    font-size: 0.9rem;
  }
  .zone-invalid {
    color: var(--color-error);
  }
  .link-button {
    background: none;
    border: none;
    padding: 0;
    font: inherit;
    font-size: 0.9rem;
    color: var(--color-primary);
    cursor: pointer;
    text-decoration: underline;
  }
  .link-button:disabled {
    cursor: default;
    opacity: 0.6;
  }

  h1 {
    margin-bottom: 0.25rem;
  }

  form {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .pending-confirm h2 {
    font-size: 1.1rem;
    margin-bottom: 0.35rem;
  }

  .image-hint {
    margin: 0.3rem 0 0;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    flex: 1;
  }

  .fixed-patch {
    margin: 0;
    padding: 0.1rem 0;
    font-weight: 500;
  }

  .chosen-patch {
    display: inline-flex;
    align-items: center;
    align-self: flex-start;
    gap: 0.3rem;
    padding: 0.15rem 0.55rem;
    border: 1px dashed var(--color-border);
    border-radius: 999px;
    background: var(--color-surface);
    font-size: 0.85rem;
    font-weight: 600;
  }

  .chip-x {
    display: inline-flex;
    align-items: center;
    padding: 0;
    border: none;
    background: none;
    color: var(--color-text-muted);
    cursor: pointer;
  }

  .chip-x:hover:not(:disabled) {
    color: var(--color-text);
  }

  textarea {
    min-height: 80px;
  }

  .field-actions {
    padding-top: 0.5rem;
  }


  /* The only way to change the hosting patch; on a finger it is a real
     target, reaching into the chip's padding rather than growing it. */
  @media (pointer: coarse) {
    .chip-x {
      min-width: 36px;
      min-height: 36px;
      justify-content: center;
      margin: -0.5rem -0.6rem -0.5rem -0.3rem;
    }
  }
</style>
