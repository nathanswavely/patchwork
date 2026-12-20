<script>
  import { tick } from 'svelte';
  import { api } from '../lib/api.js';
  import { navigate, replaceRoute, getPath, getQuery } from '../stores/router.svelte.js';
  import { isNarrow } from '../stores/viewport.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { loadMemberships } from '../stores/memberships.svelte.js';
  import { getSubmissionsEnabled, getAiDisclosure, getInstanceTimezone } from '../stores/quilt.svelte.js';
  import { isPlaceZone } from '../lib/datetime.js';
  import { aiField, aiAnswerMissing } from '../lib/aiUse.js';
  import TemplatePreviewDrawer from '../components/TemplatePreviewDrawer.svelte';
  import MarkdownRenderer from '../components/MarkdownRenderer.svelte';
  import MapLocationPicker from '../components/MapLocationPicker.svelte';
  import { suggestPlace, worthLookingUp } from '../lib/placeSuggestion.js';
  import { hasMapLocation } from '../lib/mapLocation.js';
  import { appearanceFor, tileBlock, tilePalette } from '../lib/tileChoice.js';
  import TileChooser from '../components/TileChooser.svelte';
  import TilePreview from '../components/TilePreview.svelte';
  import { templateMembershipPolicy } from '../lib/governanceTemplates.js';
  import { findSameNamed, worthChecking } from '../lib/sameNamedPatch.js';
  import { seedTile, detectDeviceZone, zoneName, setupPatchBody, createPatchBody, pointerReleased } from '../lib/patchFormSeed.js';
  import PatchFormAbout from '../components/PatchFormAbout.svelte';
  import PatchFormGovernance from '../components/PatchFormGovernance.svelte';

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

  // `?name=` is the name a creator typed at signup (lib/creatorFlow.js).
  let name = $state(initial?.name || (mode === 'create' ? getQuery().get('name') || '' : ''));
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
  const deviceZone = detectDeviceZone();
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
  const seededTile = seedTile(mode, initial);
  let tile = $state(seededTile);

  let submitting = $state(false);
  let error = $state('');
  let previewTemplate = $state('');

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
    const fields = {
      name, description, address, website, latitude, longitude, placed, visibility,
      membershipPolicy, template, chosenZone, tags, suggestTags, nonprofit,
      aiDisclosure: getAiDisclosure(), aiUse, aiWork,
    };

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
          body: setupPatchBody(fields, appearance),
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
      const body = createPatchBody(fields, appearance);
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
          <PatchFormAbout {mode} {setupSlug} {submitting} {sameNamed} bind:name bind:description bind:website bind:tags bind:suggestTags bind:nonprofit bind:aiUse bind:aiWork />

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
          <PatchFormGovernance bind:template bind:membershipPolicy bind:policyAnswered {policySeeded} {submitting} onPreview={(id) => previewTemplate = id} />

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



  .field-hint {
    margin-bottom: 0.5rem;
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
