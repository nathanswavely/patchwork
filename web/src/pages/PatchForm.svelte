<script>
  import { tick } from 'svelte';
  import { api } from '../lib/api.js';
  import { navigate, replaceRoute, getPath, getQuery } from '../stores/router.svelte.js';
  import { isNarrow } from '../stores/viewport.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { loadMemberships } from '../stores/memberships.svelte.js';
  import { isAdmin as isInstanceAdmin } from '../stores/auth.svelte.js';
  import { getSubmissionsEnabled, getAiDisclosure, getInstanceTimezone } from '../stores/quilt.svelte.js';
  import { isPlaceZone } from '../lib/datetime.js';
  import AIUseQuestion from '../components/AIUseQuestion.svelte';
  import AIWorkQuestion from '../components/AIWorkQuestion.svelte';
  import { aiField, aiAnswerMissing } from '../lib/aiUse.js';
  import TemplatePreviewDrawer from '../components/TemplatePreviewDrawer.svelte';
  import MarkdownRenderer from '../components/MarkdownRenderer.svelte';
  import TagPicker from '../components/TagPicker.svelte';
  import MapLocationPicker from '../components/MapLocationPicker.svelte';
  import { suggestPlace, worthLookingUp } from '../lib/placeSuggestion.js';
  import { hasMapLocation } from '../lib/mapLocation.js';
  import { MOTIFS } from '../lib/patchIcons.js';
  import { PALETTE_KEYS, paletteForPatch } from '../lib/quiltTheme.js';
  import { BLOCKS, getBlockIndex, getRotation } from '../lib/quiltBlocks.js';
  import { appearanceFor, tileBlock, tilePalette } from '../lib/tileChoice.js';
  import TileChooser from '../components/TileChooser.svelte';
  import TilePreview from '../components/TilePreview.svelte';
  import { templateMembershipPolicy } from '../lib/governanceTemplates.js';
  import { findSameNamed, worthChecking } from '../lib/sameNamedPatch.js';

  // Patch setup (docs/adr/039) reuses this exact form: a claim is creation
  // with prepopulated fields, not a handoff. mode='setup' prepopulates
  // from the existing unclaimed listing (`initial`) instead of starting
  // blank, locks the slug, and posts to the claim's setup endpoint before
  // saving the (possibly edited) fields — everything else about the form,
  // including the lining presentation below, is identical to creation.
  let {
    mode = 'create',
    slug: setupSlug = '',
    claimId = '',
    expiresAt = '',
    initial = null,
  } = $props();

  // The fork (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar):
  // ordinary creation opens on "Is this your patch to run?" before any
  // field, so nothing promises admin of a place nobody has admitted the
  // visitor to. Claim setup skips it — a claimant has already answered by
  // claiming. Answered by entering the steps, never persisted: it is a
  // question about this visit, not a standing preference, and going back
  // from the first step returns to it.
  let readyToCreate = $derived(mode === 'setup' || getQuery().has('step'));

  // The form runs over four steps. Nothing is sent until the last one: a
  // patch is created by one request, so stopping halfway leaves nothing
  // half made. Each step is in the browser history (?step=N), because on a
  // phone the back gesture is how people go back, and without an entry it
  // would leave the page and lose everything typed. Nothing is stored, so
  // a reload or a pasted step address starts again at the first step.
  const STEPS = ['About', 'Where', 'Appearance', "How it's run"];
  let reached = $state(1);
  let step = $derived.by(() => {
    const n = parseInt(getQuery().get('step') || '1', 10);
    return Number.isInteger(n) ? Math.min(Math.max(n, 1), reached) : 1;
  });
  let stepHeading = $state(null);

  // The address says the step it is showing, not one this visit never
  // reached.
  $effect(() => {
    const asked = getQuery().get('step');
    if (readyToCreate && asked !== null && asked !== String(step)) {
      replaceRoute(`${getPath()}?step=${step}`);
    }
  });

  async function go(n) {
    error = '';
    reached = Math.max(reached, n);
    navigate(`${getPath()}?step=${n}`, { force: true });
    window.scrollTo(0, 0);
    // The new step's heading takes focus, so a screen reader hears where
    // it landed rather than staying on a button that is gone.
    await tick();
    stepHeading?.focus();
  }

  async function next() {
    const problem = checkStep(step);
    if (problem) {
      error = problem;
      return;
    }
    const from = step;
    await go(step + 1);
    // Back returns through history when this entry came from the step
    // before it, so Back and the back gesture do the same thing.
    window.history.replaceState({ ...window.history.state, patchStepFrom: from }, '');
  }

  function back() {
    if (window.history.state?.patchStepFrom === step - 1) {
      window.history.back();
      tick().then(() => stepHeading?.focus());
      return;
    }
    go(step - 1);
  }

  function cancel() {
    navigate(mode === 'setup' ? `/patches/${setupSlug}` : '/dashboard');
  }

  function onFormSubmit() {
    if (step < STEPS.length) next();
    else handleSubmit();
  }

  let name = $state(initial?.name || '');
  let description = $state(initial?.description || '');
  let address = $state(initial?.address || '');
  let website = $state(initial?.website || '');

  // A patch already on the quilt under this name, said while the founder is
  // still typing rather than after Create (F-033). It warns and never
  // refuses: names are not unique here (sameNamedPatch.js says why). Creation
  // only; setup is claiming a listing that is, by definition, this name.
  let sameNamed = $state(null);
  let sameNamedSeq = 0;
  $effect(() => {
    const typed = name;
    if (mode !== 'create' || !worthChecking(typed)) {
      sameNamed = null;
      return;
    }
    const seq = ++sameNamedSeq;
    const timer = setTimeout(async () => {
      const q = encodeURIComponent(typed.trim());
      const [everyone, mine] = await Promise.all([
        api(`nodes?search=${q}&limit=20`).catch(() => null),
        api(`nodes?scope=my&search=${q}&limit=20`).catch(() => null),
      ]);
      // A slower answer for an earlier spelling must not overwrite this one.
      if (seq !== sameNamedSeq) return;
      sameNamed = findSameNamed(typed, everyone?.items, mine?.items);
    }, 400);
    return () => clearTimeout(timer);
  });

  // Map location, offered here rather than only in settings (docs/adr/082).
  // The address and the marker stay separate acts: leaving the address field
  // opens the picker and may propose a marker, and the patch is created with
  // no coordinates unless somebody confirms one. Accepting by submitting the
  // form would make the point derived rather than placed, which is the thing
  // the ADR exists to prevent.
  let latitude = $state(initial?.latitude ?? null);
  let longitude = $state(initial?.longitude ?? null);
  let showPicker = $state(hasMapLocation(initial?.latitude, initial?.longitude));
  let suggestion = $state(null);
  let lookingUp = $state(false);
  let lastLookedUp = '';
  let mapCenter = $state(null);
  let placed = $derived(hasMapLocation(latitude, longitude));

  api('instance')
    .then((inst) => {
      if (inst?.geography?.latitude != null && inst?.geography?.longitude != null) {
        mapCenter = { lat: inst.geography.latitude, lng: inst.geography.longitude };
      }
    })
    .catch(() => {});

  // Fired when the address field loses focus, not on every keystroke: a map
  // that materializes mid-typing shoves every control below it down the page
  // while somebody is still using one.
  //
  // The same shove happens on blur when the blur *is* a press: mousedown on
  // Create Patch blurs the address field, the picker (320px of map) lands
  // above the button, and mouseup arrives on the map instead — the press is
  // swallowed. So while a pointer is down, the reveal waits for it to come
  // up, plus a tick so the click has dispatched against the layout it
  // started on. The suggestion itself is unchanged: it is still only a
  // proposal until somebody confirms it (docs/adr/082).
  let pointerHeld = false;

  $effect(() => {
    const down = () => { pointerHeld = true; };
    const up = () => { pointerHeld = false; };
    // Capture phase, so the flag is set before the press blurs anything.
    window.addEventListener('pointerdown', down, true);
    window.addEventListener('pointerup', up);
    window.addEventListener('pointercancel', up);
    return () => {
      window.removeEventListener('pointerdown', down, true);
      window.removeEventListener('pointerup', up);
      window.removeEventListener('pointercancel', up);
    };
  });

  function pointerReleased() {
    return new Promise((resolve) => {
      const done = () => {
        window.removeEventListener('pointerup', done);
        window.removeEventListener('pointercancel', done);
        setTimeout(resolve, 0);
      };
      window.addEventListener('pointerup', done);
      window.addEventListener('pointercancel', done);
    });
  }

  async function addressSettled() {
    const q = address.trim();
    if (!worthLookingUp(q)) return;
    if (q === lastLookedUp) return;
    lastLookedUp = q;
    if (pointerHeld) await pointerReleased();
    showPicker = true;
    // A marker the person already placed is theirs; never propose over it.
    if (placed) return;
    lookingUp = true;
    try {
      suggestion = await suggestPlace(q);
    } finally {
      lookingUp = false;
    }
  }

  function confirmPlacement(lat, lng) {
    latitude = lat;
    longitude = lng;
    suggestion = null;
  }

  function clearPlacement() {
    latitude = null;
    longitude = null;
    suggestion = null;
    showPicker = false;
  }
  // The clock this patch keeps, asked at creation
  // (docs/adr/2026-11-11-a-patch-is-asked-its-timezone-when-it-is-made.md).
  // A patch born without one keeps the quilt's, which on a fresh instance is
  // UTC, so its first event landed at the hour nobody there lives in (F-024).
  // Preselected to this device's zone, since the person making a patch is
  // usually standing in it, with the quilt's own zone offered beside it and
  // any other place one choice away. Creation only: setup leaves the
  // listing's zone to Patch Settings, which asks what should happen to the
  // events a listing may already carry.
  const deviceZone = (() => {
    try {
      const z = Intl.DateTimeFormat().resolvedOptions().timeZone || '';
      return isPlaceZone(z) ? z : '';
    } catch {
      return '';
    }
  })();
  let quiltZone = $derived(getInstanceTimezone());
  let zoneChoice = $state('');
  let otherZone = $state('');
  let zoneOptions = $derived.by(() => {
    const opts = [];
    if (deviceZone) {
      opts.push({ value: deviceZone, label: `${zoneName(deviceZone)} (${deviceZone === quiltZone ? 'this device and this quilt' : 'this device'})` });
    }
    if (quiltZone && quiltZone !== deviceZone) {
      opts.push({ value: quiltZone, label: `${zoneName(quiltZone)} (this quilt)` });
    }
    opts.push({ value: 'other', label: 'Another timezone' });
    return opts;
  });
  // Seeded once there is something to seed from; the instance store can
  // arrive after the form mounts, and a choice the person made is theirs.
  $effect(() => {
    if (!zoneChoice) zoneChoice = deviceZone || quiltZone || 'other';
  });
  let chosenZone = $derived(zoneChoice === 'other' ? otherZone.trim() : zoneChoice);
  // Said under the field it is about, once the person has left it or tried
  // to submit, as well as in the form's error line at the bottom: the
  // settings page's refusal used to land a screen below where it was typed.
  let otherZoneLeft = $state(false);
  let otherZoneBad = $derived(otherZoneLeft && !!chosenZone && !isPlaceZone(chosenZone));
  function zoneName(tz) {
    return tz.replace(/_/g, ' ');
  }
  let visibility = $state(initial?.visibility || 'public');
  // The membership policy, preselected to the closed option.
  //
  // This has been wrong twice in opposite directions. First the create form
  // never asked at all, and the API's default made the patch open. F-008
  // answered that by starting unset, so the person had to choose. That fixed
  // the right bug the wrong way round: unset weights the three options
  // equally and the first card reads as the ordinary pick, while the template
  // list below *is* preselected, at Minimal, whose own rules say invite_only.
  // So the form pre-answered one question and left the other looking like a
  // choice between equals. On the reference instance a five-minute-old
  // account took the first card and got a patch anyone could join.
  //
  // Preselected is not the same as unasked. The question is still on the
  // screen, still required, and one click changes it. What moved is which way
  // it fails when nobody engages with it, and closed is the safe direction: a
  // patch that should have been open is a setting away, and a patch that
  // should have been closed has already admitted people.
  //
  // Setup (docs/adr/039) asks the same question, seeded from the chosen
  // template rather than fixed here, because a claimant picking a template is
  // already saying what kind of patch this is. See policySeeded below.
  let membershipPolicy = $state('invite_only');
  const membershipPolicies = [
    { id: 'invite_only', name: 'Invite only', desc: 'Only people an admin invites can join.' },
    { id: 'approval_required', name: 'Approval required', desc: 'Anyone can ask to join; an admin approves each request.' },
    { id: 'open', name: 'Open', desc: 'Anyone can join without approval.' },
  ];
  // Minimal is the default (docs/adr/041): the typical new patch is one
  // person running a listing; ceremony is opted into, not inherited.
  let template = $state('minimal');

  // In setup mode the policy follows the template until the claimant answers
  // the question themselves, after which it is theirs and nothing moves it.
  // Each template's rules file already states a membership policy, so the
  // seed is that template's own answer rather than a fourth opinion — and
  // the server falls back to the same value when a client sends no policy,
  // so the form and the API agree about what Minimal means. Creation is
  // untouched: it starts blank and refuses to submit unanswered.
  let policyAnswered = $state(false);
  let seededPolicy = $derived(templateMembershipPolicy(template));
  let policySeeded = $derived(mode === 'setup' && !policyAnswered && !!seededPolicy);
  $effect(() => {
    if (policySeeded) membershipPolicy = seededPolicy;
  });
  // Tags, in priority order — the first motif-bearing tag derives the
  // motif, and shared tags place new patches near their kind on the quilt.
  let tags = $state(Array.isArray(initial?.tags) ? [...initial.tags] : []);
  // Words that are not in the vocabulary yet (docs/adr/114). They travel in
  // their own field so an unknown name in `tags` stays an error.
  let suggestTags = $state([]);
  // Whether the organisation is a nonprofit (#448). In setup it starts from
  // what the listing's suggester said, and the claimant confirms or corrects.
  let nonprofit = $state(initial?.nonprofit === true);
  // Whether AI wrote the description, and whether this patch's work relies
  // on AI (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). In setup
  // the description answer starts from the suggester's, who answered for
  // what they typed. The declaration never does: an unclaimed patch carries
  // none, and claiming is where it is first asked.
  let aiUse = $state(initial?.ai_use ?? null);
  let aiWork = $state(null);

  // Tile appearance (the Appearance step, TileChooser). At creation it
  // starts on a preset seeded at random, so every new patch starts
  // somewhere real and someone who skips the step still gets a chosen tile;
  // creation pins it. In setup mode it seeds from the listing's current
  // effective appearance (chosen or hash-assigned) so the claimant sees
  // what's already there rather than a reroll, including a drafted block.
  // Motif stays '' (auto-derived from tags) unless the listing has an
  // explicit pick. A drafted block is inline data on `appearance`
  // (docs/adr/029), so it is created by the same one request.
  const seededTile = (() => {
    const blank = { grid: 3, seams: [], colors: {} };
    if (mode !== 'setup' || !initial) {
      return {
        mode: 'preset',
        palette: PALETTE_KEYS[Math.floor(Math.random() * PALETTE_KEYS.length)],
        block: BLOCKS[Math.floor(Math.random() * BLOCKS.length)].key,
        draftBlock: blank,
        bundle: [],
        rotation: [0, 90, 180, 270][Math.floor(Math.random() * 4)],
        icon: '',
      };
    }
    const ap = initial.appearance || null;
    // raw: see PatchSettingsAppearance — a fabric picker shows real fabric,
    // whatever register the viewer reads the quilt in (docs/adr/112).
    const pal = paletteForPatch(initial.id, ap, { raw: true });
    const drafted = !!ap?.block && typeof ap.block === 'object';
    return {
      mode: drafted ? 'draft' : 'preset',
      palette: pal.paletteKey || PALETTE_KEYS[0],
      block: drafted ? BLOCKS[0].key : BLOCKS[getBlockIndex(initial.id, ap)].key,
      draftBlock: drafted ? JSON.parse(JSON.stringify({ ...blank, ...ap.block })) : blank,
      bundle: drafted ? (Array.isArray(ap.bundle) && ap.bundle.length ? [...ap.bundle] : [...pal.slots]) : [],
      rotation: getRotation(initial.id, ap),
      icon: ap?.icon && MOTIFS[ap.icon] ? ap.icon : '',
    };
  })();
  let tile = $state(seededTile);

  let submitting = $state(false);
  // The lining (docs/adr/037): shown at creation because adoption should
  // never be a surprise. Text fetched lazily when the drawer opens.
  let liningOpen = $state(false);
  let lining = $state(null);

  function toggleLining() {
    liningOpen = !liningOpen;
    if (liningOpen && !lining) {
      api('instance/lining').then((l) => { lining = l; }).catch(() => {});
    }
  }
  let error = $state('');
  let previewTemplate = $state('');

  // Each card says who decides and how, then who it tends to suit, with no
  // head count: a size routed a forty-member venue board away from the one
  // template that elects a council, and nearly put a four-person press off
  // the one that fit (F-032). Every card also says a patch can decide at a
  // meeting, because where decisions happen is a setting each of the four
  // has. The words are the server's TemplateInfo, verbatim
  // (internal/governance/defaults.go); TestTemplateCardsMatchTheServer
  // holds the two together. docs/adr/2026-11-11-a-template-card-says-who-decides.md
  const elsewhereLine = 'Decisions can be made at a meeting instead, and recorded here.';
  const templates = [
    { id: 'minimal', name: 'Minimal', desc: 'You decide. Members can propose, and you approve or decline, or ask them to vote first.', leadership: 'Maintainer', bestFor: 'Bands, solo artists, pop-up projects' },
    { id: 'casual', name: 'Casual', desc: 'Members vote for three days, and a proposal passes with more approvals than rejections. The admins run things day to day.', leadership: 'Maintainer', bestFor: 'Small collectives, meetups, studios' },
    { id: 'collaborative', name: 'Collaborative', desc: 'Members vote for a week, and a quarter of them must take part. Admins nominate new admins, and members confirm them.', leadership: 'Meritocratic', bestFor: 'Venues, co-ops, makerspaces, community radio' },
    { id: 'formal', name: 'Formal', desc: 'Members elect a council for one-year terms. A proposal needs half the members to vote, and fails if anyone rejects it.', leadership: 'Elected council', bestFor: 'Boards, coalitions, arts districts, mutual aid networks' },
  ];

  // Each step checks its own fields on Next. Create checks them all again,
  // in order, because the back gesture can leave a step after its field
  // was emptied; a problem returns the person to the step that holds it.
  function checkStep(n) {
    if (n === 1) {
      if (!name.trim()) return 'Name is required';
      const aiMissing = aiAnswerMissing(getAiDisclosure(), aiUse);
      if (aiMissing) return aiMissing;
    }
    if (n === 2 && mode !== 'setup' && chosenZone && !isPlaceZone(chosenZone)) {
      otherZoneLeft = true;
      return 'That is not a place this quilt keeps time in. Try America/New_York.';
    }
    if (n === 4 && !membershipPolicy) return 'Choose a membership policy';
    return '';
  }

  function formatExpiry(iso) {
    if (!iso) return '';
    return new Date(iso).toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' });
  }

  async function handleSubmit() {
    for (let n = 1; n <= STEPS.length; n++) {
      const problem = checkStep(n);
      if (problem) {
        if (n !== step) await go(n);
        error = problem;
        return;
      }
    }

    error = '';
    submitting = true;

    const appearance = appearanceFor(tile);

    if (mode === 'setup') {
      // Setup submit is the creation moment (docs/adr/039): the claim's
      // setup endpoint activates the patch, forks governance from the
      // chosen template, and adopts the lining; the (possibly edited)
      // fields save separately. A PATCH failure after activation still
      // lands the claimant on their new patch — the edits just wait in
      // Settings.
      try {
        // The policy travels with the template, not in the PATCH below:
        // setup is where governance is forked, and the rules file is written
        // from this answer. PATCH /nodes does not accept a membership policy
        // at all — it is governance, and governance moves through the rules.
        await api(`claims/${claimId}/setup`, {
          method: 'POST',
          body: { template, membership_policy: membershipPolicy },
        });
      } catch (e) {
        if (e.status === 410) {
          showToast(e.message || 'Your setup window has expired. The patch is claimable again.', 'error');
          navigate(`/patches/${setupSlug}`);
        } else if (e.status === 409) {
          showToast('This patch is no longer claimable.', 'error');
          navigate(`/patches/${setupSlug}`);
        } else {
          error = e.message || 'Failed to complete setup';
          showToast('Something went wrong. Please try again.', 'error');
        }
        submitting = false;
        return;
      }

      try {
        await api(`nodes/${setupSlug}`, {
          method: 'PATCH',
          body: {
            name: name.trim(),
            description: description.trim() || undefined,
            address: address.trim() || undefined,
            website: website.trim() || undefined,
            latitude: placed ? latitude : undefined,
            longitude: placed ? longitude : undefined,
            visibility,
            appearance,
            tags: tags.length > 0 ? tags : undefined,
            suggest_tags: suggestTags.length > 0 ? suggestTags : undefined,
            nonprofit,
            ai_use: aiField(getAiDisclosure(), aiUse),
            ai_work: aiWork,
          },
        });
        showToast('This patch is yours', 'success');
      } catch (e) {
        showToast('Patch set up. Finish edits in Patch Settings.', 'info');
      }
      // The claimant is this patch's admin now, but the memberships store
      // still says they belong nowhere, and the zero-membership redirect in
      // App.svelte reads that store. Refresh it before landing.
      await loadMemberships();
      navigate(`/patches/${setupSlug}`);
      submitting = false;
      return;
    }

    try {
      const body = {
        name: name.trim(),
        description: description.trim() || undefined,
        address: address.trim() || undefined,
        website: website.trim() || undefined,
        latitude: placed ? latitude : undefined,
        longitude: placed ? longitude : undefined,
        visibility,
        membership_policy: membershipPolicy,
        template,
        timezone: chosenZone || undefined,
        appearance,
        tags: tags.length > 0 ? tags : undefined,
        suggest_tags: suggestTags.length > 0 ? suggestTags : undefined,
        nonprofit: nonprofit || undefined,
        ai_use: aiField(getAiDisclosure(), aiUse),
        ai_work: aiWork,
      };
      const result = await api('nodes', { method: 'POST', body });
      // A word an admin already declined does not fail the creation; the
      // patch exists and the person is told why the chip is missing.
      if (result?.tag_warning) showToast(result.tag_warning, 'info');
      // Creating a patch makes you its admin, server-side. The memberships
      // store loaded before that row existed, and App.svelte's onboarding
      // redirect sends anyone with zero memberships to /welcome — which is
      // where a founder landed instead of on their patch. Refresh first.
      await loadMemberships();
      showToast('Patch created', 'success');
      navigate(`/patches/${result.slug}`);
    } catch (e) {
      error = e.message || 'Failed to create patch';
      showToast('Something went wrong. Please try again.', 'error');
    } finally {
      submitting = false;
    }
  }
</script>

<div class="lt-fade-in" class:has-step-bar={readyToCreate && isNarrow()}>
  <div class="container-narrow">
    <div>
      {#if mode === 'create' && !readyToCreate}
        <h1>Add a patch</h1>
        <p class="fork-question">Is this your patch to run?</p>
        <div class="fork-cards">
          <button type="button" class="fork-card" onclick={() => go(1)}>
            <strong>I run this patch</strong>
            <span>You become its admin. Members, events and settings are yours from the start.</span>
          </button>
          <button type="button" class="fork-card" onclick={() => navigate('/submit')}>
            <strong>Someone else runs it</strong>
            <span>It joins the quilt as an unclaimed patch. The people who run it can claim it later, and you can add its events once it's approved.</span>
          </button>
        </div>
      {:else}
      {#if mode === 'setup'}
        <h1>Set up your patch</h1>
        <p class="lt-muted" style="margin-bottom: 0.35rem;">Complete this patch's details to activate it.</p>
        {#if expiresAt}
          <p class="lt-muted setup-expiry" style="margin-bottom: 1.5rem;">Approval expires {formatExpiry(expiresAt)}.</p>
        {/if}
      {:else}
        <h1>Create Patch</h1>
        {#if step === 1}
          <p class="lt-muted" style="margin-bottom: 1.5rem;">Start a new community, collective, venue, or group.</p>
          {#if getSubmissionsEnabled()}
            <p class="lt-muted" style="margin-bottom: 1.5rem;">Not yours to run? <a href="/submit" class="suggest-link" onclick={(e) => { e.preventDefault(); navigate('/submit'); }}>Suggest it instead</a></p>
          {/if}
        {/if}
      {/if}


      <!-- Where this is in the four steps: Liquid Textile's steps. A passed
           step is a link back; aria-current="step" is the only state. -->
      <nav class="step-nav" aria-label="Steps">
        <ol class="lt-steps">
          {#each STEPS as label, i (label)}
            <li>
              {#if i + 1 < step}
                <a class="lt-step" href="{getPath()}?step={i + 1}" onclick={(e) => { e.preventDefault(); go(i + 1); }}>{label}</a>
              {:else}
                <span class="lt-step" aria-current={i + 1 === step ? 'step' : undefined}>{label}</span>
              {/if}
            </li>
          {/each}
        </ol>
      </nav>

      <form onsubmit={(e) => { e.preventDefault(); onFormSubmit(); }}>
        <h2 class="step-title" tabindex="-1" bind:this={stepHeading}>{STEPS[step - 1]}</h2>

        {#if step === 1}
          {#if mode === 'setup'}
            <div class="field">
              <label class="lt-label" for="setup-slug">Address</label>
              <input class="lt-field" id="setup-slug" type="text" value={setupSlug} disabled readonly />
              <span class="lt-hint field-hint">This is the patch's existing address.</span>
            </div>
          {/if}

          <div class="field">
            <label class="lt-label" for="name"><span>Name <span class="lt-required">*</span></span></label>
            <input class="lt-field" id="name" type="text" bind:value={name} disabled={submitting} required placeholder="e.g. Gallery Row, Lancaster Beats Lab" />
            {#if mode === 'create' && sameNamed}
              <!-- Opens in a new tab so the half-filled form survives the look. -->
              <!-- One sentence whether or not the match is the founder's own:
                   scope=my includes a patch they only follow, so "you already
                   have this" would overclaim. Theirs is still the one linked. -->
              <p class="lt-hint field-hint same-named" role="status">
                {#if sameNamed.status === 'unclaimed'}
                  {sameNamed.name} is already listed on this quilt and not yet claimed. If it's yours, claim it rather than adding another.
                {:else}
                  There's already a patch called {sameNamed.name} on this quilt.
                {/if}
                <a href="/patches/{sameNamed.slug}" target="_blank" rel="noopener">Open it</a>
              </p>
            {/if}
          </div>

          <div class="field">
            <label class="lt-label" for="description">Description</label>
            <textarea class="lt-field" id="description" bind:value={description} rows="4" disabled={submitting} placeholder="What is this patch about?"></textarea>
          </div>

          {#if getAiDisclosure() !== 'off'}
            <div class="field">
              <AIUseQuestion bind:value={aiUse} disabled={submitting} />
            </div>
          {/if}

          <div class="field">
            <label class="lt-label" for="website">Website</label>
            <input class="lt-field" id="website" type="url" bind:value={website} disabled={submitting} placeholder="https://..." />
          </div>

          <div class="field">
            <label class="lt-label">Tags</label>
            <p class="lt-hint field-hint">
              What kind of patch is this? Tags help people find you, and new
              patches are placed near others with the same tags on the quilt.
              The first tag decides your default motif.
              {#if !isInstanceAdmin()}
                Missing a word? Suggest it, and an admin decides whether it
                joins the quilt's tags.
              {/if}
            </p>
            <TagPicker bind:selected={tags} bind:suggested={suggestTags} deferSuggestions disabled={submitting} />
          </div>

          <label class="lt-check">
            <input type="checkbox" bind:checked={nonprofit} disabled={submitting} />
            <span>This is a nonprofit organisation</span>
          </label>

          <div class="field">
            <AIWorkQuestion bind:value={aiWork} disabled={submitting} />
          </div>

        {:else if step === 2}
          <div class="field">
            <!-- "Location" names an event's venue and never this field
                 (CONTEXT.md, docs/adr/046). The patch's own prose field is
                 the Address, which is what Patch Settings calls it too. -->
            <label class="lt-label" for="address">Address</label>
            <input
              class="lt-field"
              id="address"
              type="text"
              bind:value={address}
              disabled={submitting}
              placeholder="Where is this based?"
              onblur={addressSettled}
            />

            {#if placed}
              <p class="place-state">
                On the map. <button type="button" class="link-btn" onclick={clearPlacement}>Remove</button>
              </p>
            {:else if lookingUp}
              <p class="place-state lt-muted">Looking for this address...</p>
            {/if}

            {#if showPicker && !placed}
              <MapLocationPicker
                lat={latitude}
                lng={longitude}
                center={mapCenter}
                {suggestion}
                onSave={confirmPlacement}
                onCancel={clearPlacement}
              />
            {/if}
          </div>

          {#if mode !== 'setup'}
            <div class="field">
              <label class="lt-label" for="patch-timezone">Timezone</label>
              <p class="lt-hint field-hint">The clock this patch's events are listed in.</p>
              <select class="lt-field" id="patch-timezone" bind:value={zoneChoice} disabled={submitting}>
                {#each zoneOptions as opt (opt.value)}
                  <option value={opt.value}>{opt.label}</option>
                {/each}
              </select>
              {#if zoneChoice === 'other'}
                <input
                  class="lt-field other-zone"
                  id="patch-timezone-other"
                  type="text"
                  aria-label="Other timezone"
                  bind:value={otherZone}
                  disabled={submitting}
                  placeholder="America/New_York"
                  aria-invalid={otherZoneBad}
                  onblur={() => { otherZoneLeft = true; }}
                />
                {#if otherZoneBad}
                  <p class="lt-error-text">That is not a place this quilt keeps time in. Try America/New_York.</p>
                {/if}
                <p class="lt-hint field-hint">
                  A place name like Europe/Berlin. Leave it empty to follow the
                  quilt's clock, {zoneName(quiltZone || 'UTC')}.
                </p>
              {/if}
            </div>
          {/if}

        {:else if step === 3}
          <p class="lt-hint step-hint">
            How this patch looks on the quilt.
            {#if mode !== 'setup'}The preset shown was picked at random.{/if}
            You can change it later in Patch Settings.
          </p>
          <TileChooser bind:tile disabled={submitting} />
        {:else}
          <div class="field">
            <label class="lt-label">Governance Template</label>
            <p class="lt-hint field-hint">How should this patch be organized? You can change this later.</p>
            <div class="template-grid">
              {#each templates as t}
                <label class="template-card" class:selected={template === t.id}>
                  <input type="radio" name="template" value={t.id} bind:group={template} disabled={submitting} />
                  <div class="template-info">
                    <div class="template-top">
                      <strong>{t.name}</strong>
                      <button type="button" class="preview-link" onclick={(e) => { e.preventDefault(); e.stopPropagation(); previewTemplate = t.id; }}>Preview</button>
                    </div>
                    <span class="template-desc">{t.desc}</span>
                    <span class="template-meta">{t.leadership} · {t.bestFor}</span>
                    <span class="template-meta">{elsewhereLine}</span>
                  </div>
                </label>
              {/each}
            </div>
          </div>

          <fieldset class="field policy-field">
            <legend class="lt-label"><span>Membership Policy <span class="lt-required">*</span></span></legend>
            <!-- The distinction the form otherwise never mentions. Joining and
                 following are different relationships, and only one of them is
                 what this setting governs — so somebody can pick Open reasoning
                 that people need it to see the patch at all, which is the one
                 thing it has nothing to do with. -->
            <p class="lt-hint field-hint">
              Members vote on proposals and appear in the patch's member list.
              Following is separate and always open: anyone can follow a public
              patch and see its events.
            </p>
            {#if policySeeded}
              <!-- What the control cannot show: that this answer came from the
                   template below and will keep following it until it is
                   answered here. Without the line, picking a template silently
                   moves an answer further up the page. -->
              <p class="lt-hint field-hint">Set by the {templates.find((t) => t.id === template)?.name || template} template. Change it if that is not this patch.</p>
            {/if}
            <div class="policy-grid">
              {#each membershipPolicies as p (p.id)}
                <label class="policy-card" class:selected={membershipPolicy === p.id}>
                  <input type="radio" name="membership_policy" value={p.id} bind:group={membershipPolicy} onchange={() => policyAnswered = true} disabled={submitting} required />
                  <span class="policy-info">
                    <strong>{p.name}</strong>
                    <span class="policy-desc">{p.desc}</span>
                  </span>
                </label>
              {/each}
            </div>
          </fieldset>

          <!-- One sentence, not a section
               (docs/adr/2026-09-18-the-default-should-match-the-assumption.md
               decision 10). docs/adr/037 earned the lining its own block above
               because adopting it is a standing commitment a patch cannot undo;
               a default that Patch Settings can flip does not deserve equal
               weight, and this form is already long. It is here at all because
               admins formed the opposite belief in silence, and a default
               nobody is told about is how that happened the first time. -->
          <div class="field">
            <label class="lt-label">Members and governance</label>
            <p class="lt-hint field-hint">
              Your member list and your proposals start out visible to members only. Events, your description and your tile are public. You can publish either one later in Patch Settings.
            </p>
          </div>

          <div class="field">
            <label class="lt-label">The lining</label>
            <p class="lt-hint field-hint">
              Every patch starts with a shared community standards called the lining. It is always public, and if your patch amends it, the changes are public and the patch is marked as having amended the lining.
            </p>
            <button type="button" class="lining-toggle" onclick={toggleLining}>
              {liningOpen ? 'Hide the lining' : 'Read the lining'}
            </button>
            {#if liningOpen}
              <div class="lining-text">
                {#if lining}
                  <MarkdownRenderer content={lining.body} />
                {:else}
                  <span class="lt-muted">Loading...</span>
                {/if}
              </div>
            {/if}
          </div>

        {/if}

        {#if error}
          <p class="lt-error-text">{error}</p>
        {/if}

        <!-- On a phone the buttons ride in the action bar at the foot of the
             screen, so Next is never a long scroll from the field it
             follows. On the Appearance step the bar carries the tile, so a
             fabric picked off the wall shows where it was picked. -->
        <div class={isNarrow() ? 'lt-action-bar step-bar' : 'step-actions'}>
          {#if step === 1}
            <button type="button" class="lt-btn lt-btn-secondary" onclick={cancel}>Cancel</button>
          {:else}
            <button type="button" class="lt-btn lt-btn-secondary" onclick={back} disabled={submitting}>Back</button>
          {/if}
          {#if step === 3 && isNarrow()}
            <span class="bar-tile">
              <TilePreview block={tileBlock(tile)} palette={tilePalette(tile)} rotation={tile.rotation} size={36} />
            </span>
          {/if}
          {#if step < STEPS.length}
            <button type="submit" class="lt-btn lt-btn-primary">Next</button>
          {:else}
            <button type="submit" class="lt-btn lt-btn-primary" disabled={submitting}>
              {#if mode === 'setup'}
                {submitting ? 'Finishing...' : 'Finish setup'}
              {:else}
                {submitting ? 'Creating...' : 'Create Patch'}
              {/if}
            </button>
          {/if}
        </div>
      </form>
      {/if}
    </div>
  </div>
</div>


{#if previewTemplate}
  <TemplatePreviewDrawer templateId={previewTemplate} onClose={() => previewTemplate = ''} />
{/if}

<style>
  h1 {
    margin-bottom: 0.25rem;
  }

  .fork-question {
    color: var(--color-text-muted);
    margin-bottom: 1.25rem;
  }

  .fork-cards {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .fork-card {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    align-items: flex-start;
    text-align: left;
    padding: 1rem 1.1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-surface);
    color: var(--color-text);
    cursor: pointer;
    transition: border-color 150ms ease, background 150ms ease;
  }

  .fork-card:hover,
  .fork-card:focus-visible {
    border-color: var(--color-primary);
  }

  .fork-card strong {
    font-size: 0.95rem;
  }

  .fork-card span {
    font-size: 0.85rem;
    color: var(--color-text-muted);
  }

  @media (min-width: 641px) {
    .fork-cards {
      flex-direction: row;
    }

    .fork-card {
      flex: 1;
    }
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
    flex: 1;
  }

  .place-state {
    font-size: 0.82rem;
    margin: 0.4rem 0 0;
  }

  .link-btn {
    border: none;
    background: none;
    padding: 0;
    font: inherit;
    color: var(--color-primary);
    cursor: pointer;
    text-decoration: underline;
  }

  /* The policy and template cards sit inside a field and took its label's
     type through .field label; they keep it. */
  .policy-card,
  .template-card {
    font-size: 0.85rem;
    font-weight: 500;
    color: var(--color-text-muted);
  }

  textarea {
    min-height: 80px;
  }

  .field-hint {
    margin-bottom: 0.5rem;
  }

  .policy-field {
    border: none;
    padding: 0;
    margin: 0;
    min-width: 0;
  }

  .policy-field legend {
    padding: 0;
    margin-bottom: 0.25rem;
  }

  .policy-grid {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .policy-card {
    display: flex;
    align-items: flex-start;
    gap: 0.75rem;
    padding: 0.6rem 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    cursor: pointer;
    transition: border-color 150ms ease, background 150ms ease;
  }

  .policy-card:hover {
    border-color: var(--color-primary);
  }

  .policy-card.selected {
    border-color: var(--color-primary);
    background: color-mix(in srgb, var(--color-primary) 5%, var(--color-surface));
  }

  .policy-card input[type="radio"] {
    margin-top: 0.15rem;
    flex-shrink: 0;
  }

  .policy-info {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    min-width: 0;
  }

  .policy-info strong {
    font-size: 0.9rem;
  }

  .policy-desc {
    font-size: 0.82rem;
    color: var(--color-text-muted);
  }

  .template-grid {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .template-card {
    display: flex;
    align-items: flex-start;
    gap: 0.75rem;
    padding: 0.75rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    cursor: pointer;
    transition: border-color 150ms ease, background 150ms ease;
  }

  .template-card:hover {
    border-color: var(--color-primary);
  }

  .template-card.selected {
    border-color: var(--color-primary);
    background: color-mix(in srgb, var(--color-primary) 5%, var(--color-surface));
  }

  .template-card input[type="radio"] {
    margin-top: 0.15rem;
    flex-shrink: 0;
  }

  .template-info {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    /* Fill the card so .template-top's space-between actually reaches the
       right edge — without this the column shrink-wraps and Preview hugs
       the title. */
    flex: 1;
    min-width: 0;
  }

  .template-top {
    display: flex;
    justify-content: space-between;
    align-items: center;
  }

  .template-info strong {
    font-size: 0.9rem;
  }

  .preview-link {
    border: none;
    background: none;
    color: var(--color-primary);
    font-size: 0.78rem;
    cursor: pointer;
    padding: 0;
    text-decoration: none;
  }

  .preview-link:hover {
    text-decoration: underline;
  }

  .template-desc {
    font-size: 0.82rem;
    color: var(--color-text-muted);
  }

  .template-meta {
    font-size: 0.72rem;
    color: var(--color-text-muted);
    margin-top: 0.15rem;
  }

  .other-zone {
    margin-top: 0.5rem;
  }

  .suggest-link {
    font-weight: 600;
    color: var(--color-primary);
    text-decoration: none;
  }

  .suggest-link:hover {
    text-decoration: underline;
  }

  .lining-toggle {
    align-self: flex-start;
    border: none;
    background: none;
    padding: 0;
    font-size: 0.85rem;
    color: var(--color-primary);
    text-decoration: underline;
    cursor: pointer;
  }

  .lining-text {
    margin-top: 0.6rem;
    padding: 1rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    background: var(--color-bg);
    font-size: 0.88rem;
    line-height: 1.7;
    max-height: 320px;
    overflow-y: auto;
  }


  .step-nav {
    margin-bottom: 1.25rem;
  }

  .step-title {
    margin: 0;
    font-size: 1.2rem;
  }

  .step-title:focus {
    outline: none;
  }

  .step-hint {
    margin: -0.5rem 0 0;
  }

  .step-actions {
    display: flex;
    justify-content: space-between;
    gap: 0.75rem;
    padding-top: 0.5rem;
  }

  .step-bar {
    flex-wrap: nowrap;
  }

  .bar-tile {
    display: flex;
    border: 1px solid var(--color-border);
    border-radius: 3px;
    overflow: hidden;
  }

  /* Room to scroll the last field clear of the action bar. */
  .has-step-bar {
    padding-bottom: 5rem;
  }
</style>
