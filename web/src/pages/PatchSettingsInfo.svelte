<script>
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { navigate, followPatchSlug } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { isAdmin as isInstanceAdmin } from '../stores/auth.svelte.js';
  import InlineEdit from '../components/InlineEdit.svelte';
  import ConfirmAction from '../components/ConfirmAction.svelte';
  import TagPicker from '../components/TagPicker.svelte';
  import MapLocationPicker from '../components/MapLocationPicker.svelte';
  import { hasMapLocation, formatCoord } from '../lib/mapLocation.js';
  import { isPlaceZone } from '../lib/datetime.js';
  import { suggestPlace, worthLookingUp } from '../lib/placeSuggestion.js';
  import AIUseQuestion from '../components/AIUseQuestion.svelte';
  import AIWorkQuestion from '../components/AIWorkQuestion.svelte';
  import { aiField, aiAnswerMissing } from '../lib/aiUse.js';
  import { getAiDisclosure, getShortDomain } from '../stores/quilt.svelte.js';
  import { loadMemberships } from '../stores/memberships.svelte.js';
  import { ArrowUp, ArrowDown, PencilSimple, Plus } from 'phosphor-svelte';
  import ShareLink from '../components/ShareLink.svelte';
  import EmbedSnippet from '../components/EmbedSnippet.svelte';
  import { moved, linkHost, patchShareLink, MAX_LINKS, MAX_LINK_LABEL } from '../lib/links.js';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let node = $derived(patch.value.node);

  // The membership policy, stated here and changed elsewhere. It is governance — it
  // lives in the patch's rules file and PATCH /nodes refuses it outright —
  // so this page cannot hold the control without making the rules file and
  // the row two sources for one fact. But an admin looking for it comes
  // here first, and finding nothing reads as "there is no such setting":
  // an open patch stayed open because its admin could not find the door.
  // So the setting appears where it is looked for, says what it currently
  // is, and hands over to the page that owns it.
  const MEMBERSHIP_POLICY_LABEL = {
    open: 'Open. Anyone can join without approval.',
    approval_required: 'Approval required. Anyone can ask; an admin answers each request.',
    invite_only: 'Invite only. Only people an admin invites can join.',
  };
  let membershipPolicyLabel = $derived(MEMBERSHIP_POLICY_LABEL[node?.membership_policy] || '');
  // The rules editor is a member's page, gated on a role in this patch
  // (RulesProposalEditor). An instance admin holding no role here reaches
  // Settings but not that, so they are told where it is rather than sent
  // to a refusal.
  let isPatchAdmin = $derived(patch.value.membershipRole === 'admin');

  // Map location (issue #4): a placed marker, independent of the address
  // prose above. Placement is a deliberate, explicit-save flow — the picker
  // opens, the admin drops/drags a marker, and only then does it save.
  let placingLocation = $state(false);
  let savingLocation = $state(false);
  let mapCenter = $state(null);
  // The quilt's zone, so this patch's empty timezone field can say what
  // leaving it empty actually means rather than just looking unset.
  let instanceTimezone = $state('');
  let onMap = $derived(hasMapLocation(node?.latitude, node?.longitude));

  // A suggested placement from the address (docs/adr/082), offered only to a
  // patch that is not on the map yet. A patch someone already placed keeps
  // the point they chose: proposing over a deliberate placement is the one
  // thing the confirm step exists to prevent.
  let suggestion = $state(null);
  let lookingUp = $state(false);

  // The lookup runs when the picker opens rather than on page load, so
  // visiting settings costs nothing for a patch nobody is placing.
  async function openPicker() {
    placingLocation = true;
    suggestion = null;
    if (onMap) return;
    const address = (node?.address || '').trim();
    if (!worthLookingUp(address)) return;
    lookingUp = true;
    try {
      suggestion = await suggestPlace(address);
    } finally {
      lookingUp = false;
    }
  }

  function closePicker() {
    placingLocation = false;
    suggestion = null;
  }
  let locationReadout = $derived(
    onMap ? formatCoord(node.latitude, node.longitude) : ''
  );

  // Center the empty picker on the instance's configured area, the same
  // origin the discovery map uses.
  $effect(() => {
    if (mapCenter) return;
    api('instance')
      .then((inst) => {
        if (inst?.geography) {
          mapCenter = { lat: inst.geography.latitude, lng: inst.geography.longitude };
          instanceTimezone = inst.geography.timezone || '';
        }
      })
      .catch(() => {});
  });

  async function saveLocation(lat, lng) {
    savingLocation = true;
    try {
      await api(`nodes/${slug}`, {
        method: 'PATCH',
        body: { latitude: lat, longitude: lng },
      });
      showToast('Map location saved', 'success');
      placingLocation = false;
      patch.value.reload();
    } catch (e) {
      showToast(e.message || 'Failed to save map location', 'error');
    } finally {
      savingLocation = false;
    }
  }

  async function removeLocation() {
    savingLocation = true;
    try {
      await api(`nodes/${slug}`, {
        method: 'PATCH',
        body: { latitude: null, longitude: null },
      });
      showToast('Removed from map', 'success');
      placingLocation = false;
      patch.value.reload();
    } catch (e) {
      showToast(e.message || 'Failed to remove from map', 'error');
    } finally {
      savingLocation = false;
    }
  }

  // Links state (managed separately since InlineEdit doesn't handle arrays)
  let links = $state([]);
  let addingLink = $state(false);
  let editingLink = $state(-1);
  // Reorder mode: the rows show arrows and nothing opens.
  let reordering = $state(false);
  let newLinkUrl = $state('');
  let newLinkLabel = $state('');
  let savingLinks = $state(false);

  // Sync links from node data
  $effect(() => {
    if (node?.links) {
      links = Array.isArray(node.links) ? node.links.map(l => ({ ...l })) : [];
    } else {
      links = [];
    }
  });

  // Tags, in the stored priority order. Edits save on change; the last
  // write wins, so an instance admin can seed tags and the patch admin's
  // later edit simply replaces them (docs/adr/021).
  let tags = $state([]);
  let savingTags = $state(false);
  let tagsSynced = false;
  // Suggestions already waiting for review (docs/adr/114), sent only to this
  // patch's admins.
  let pendingTags = $derived(Array.isArray(node?.pending_tags) ? node.pending_tags : []);
  $effect(() => {
    if (node && !tagsSynced) {
      tags = Array.isArray(node.tags) ? [...node.tags] : [];
      tagsSynced = true;
    }
  });

  let tagsDirty = $derived(
    JSON.stringify(tags) !== JSON.stringify(Array.isArray(node?.tags) ? node.tags : [])
  );

  async function saveTags() {
    savingTags = true;
    try {
      // The server's replace-all is scoped to approved tags, so this cannot
      // delete a suggestion already waiting.
      await api(`nodes/${slug}`, { method: 'PATCH', body: { tags } });
      showToast('Tags saved', 'success');
      tagsSynced = false;
      patch.value.reload();
    } catch (e) {
      showToast(e.message || 'Failed to save tags', 'error');
    } finally {
      savingTags = false;
    }
  }

  function resetTags() {
    tags = Array.isArray(node?.tags) ? [...node.tags] : [];
  }

  // Suggesting is sent at once, like withdrawing. It used to ride on Save
  // tags, and a suggestion made without saving never reached the queue
  // although its chip already looked like it was waiting there. Only
  // suggest_tags is sent, so unsaved picks stay unsaved. Errors go back to
  // the picker, which shows them under the field.
  async function suggestTag(name) {
    await api(`nodes/${slug}`, { method: 'PATCH', body: { suggest_tags: [name] } });
    showToast(`Suggested ${name}, sent for review`, 'success');
    patch.value.reload();
  }

  // Taking a suggestion back is its own act, never a side effect of saving
  // the form (docs/adr/114).
  async function withdrawSuggestion(name) {
    try {
      await api(`nodes/${slug}/suggested-tags/${encodeURIComponent(name)}`, { method: 'DELETE' });
      showToast(`Withdrew ${name}`, 'success');
      patch.value.reload();
    } catch (e) {
      showToast(e.message || 'Failed to withdraw', 'error');
    }
  }

  // Changing this patch's zone changes what time its events say
  // (docs/adr/067: the stored instant and the wall clock it reads as are
  // different things). The events that inherit the patch's zone do not
  // move; their readings do — four rehearsals typed as 7pm start saying
  // 2pm. The server refuses to guess which was meant and answers 409 with
  // the count, and this is the question it asks.
  let zoneChoice = $state(null);
  let zoneSaving = $state('');

  // Checked before the round trip so a typo is visible where it was typed.
  // The server validates too and is the authority; a zone it cannot resolve
  // would silently hand every event in this patch the quilt's clock instead.
  // A fixed-offset name like EST is refused as well — it is not a place,
  // and it is an hour wrong for half the year.
  async function saveTimezone(newValue) {
    const tz = (newValue || '').trim();
    if (tz && !isPlaceZone(tz)) {
      showToast('That is not a place this quilt keeps time in. Try America/New_York.', 'error');
      return;
    }
    try {
      await saveField('timezone', tz);
    } catch (e) {
      if (e?.status === 409 && e?.data?.code === 'timezone_events_undecided') {
        zoneChoice = { ...e.data, timezone: tz };
        return;
      }
      showToast(e.message || 'Failed to save the timezone', 'error');
    }
  }

  async function resolveZoneChange(mode) {
    zoneSaving = mode;
    try {
      const result = await api(`nodes/${slug}`, {
        method: 'PATCH',
        body: { timezone: zoneChoice.timezone, timezone_events: mode },
      });
      const moved = result?.timezone_change?.events_moved ?? 0;
      const affected = result?.timezone_change?.events_affected ?? 0;
      showToast(
        mode === 'keep_clock'
          ? `Timezone saved. ${moved} event${moved === 1 ? '' : 's'} kept ${moved === 1 ? 'its' : 'their'} listed time.`
          : `Timezone saved. ${affected} event${affected === 1 ? '' : 's'} stayed put and now read in ${zoneChoice.to.replace(/_/g, ' ')}.`,
        'success'
      );
      zoneChoice = null;
      patch.value.reload();
    } catch (e) {
      showToast(e.message || 'Failed to save the timezone', 'error');
    } finally {
      zoneSaving = '';
    }
  }

  // The adder's credit (docs/adr/2026-12-05-credit-is-for-adding-never-for-
  // owning.md, decision 6). It is the only place added_by_hidden is sent: the
  // rest of this page patches the fields it owns, so a save elsewhere never
  // resets it.
  // Only once it is claimed: an unclaimed patch names its adder to every
  // visitor, and there is no owner yet whose choice this would be.
  let addedBy = $derived(patch.value.isUnclaimed ? null : patch.value.addedBy);
  let savingAddedBy = $state(false);
  async function saveAddedByHidden(value) {
    savingAddedBy = true;
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body: { added_by_hidden: value } });
      showToast('Saved', 'success');
      patch.value.reload();
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    } finally {
      savingAddedBy = false;
    }
  }

  // The patch's address (docs/adr/2026-12-07-a-patch-can-change-its-address.md).
  // The page moves to the new one when it saves; the server keeps the old
  // one leading here, so nothing printed breaks.
  let editingSlug = $state(false);
  let slugDraft = $state('');
  let slugError = $state('');
  let savingSlug = $state(false);
  // Everything in the share link before the slug, so the field reads as
  // the link it will make.
  let slugPrefix = $derived.by(() => {
    const { text } = patchShareLink(slug, getShortDomain(), window.location.origin);
    return text.slice(0, text.length - slug.length);
  });

  function startSlugEdit() {
    slugDraft = slug;
    slugError = '';
    editingSlug = true;
  }

  function cancelSlugEdit() {
    editingSlug = false;
    slugError = '';
  }

  // Typed the way a name is typed, kept the way an address is kept:
  // lowercase, a space becomes a hyphen. Anything else is left for the
  // server to name, rather than vanishing as it is typed.
  function tidySlugDraft() {
    slugDraft = slugDraft.toLowerCase().replace(/\s+/g, '-');
  }

  async function saveSlug() {
    const next = slugDraft.trim().replace(/^-+|-+$/g, '');
    if (!next || next === slug) {
      cancelSlugEdit();
      return;
    }
    savingSlug = true;
    slugError = '';
    try {
      const updated = await api(`nodes/${slug}`, { method: 'PATCH', body: { slug: next } });
      editingSlug = false;
      showToast('Address changed', 'success');
      // Memberships are keyed by slug, so the patch switcher and the
      // pending-request chips would otherwise still hold the old one.
      loadMemberships();
      followPatchSlug(slug, updated?.slug || next);
    } catch (e) {
      slugError = e.message || 'Failed to save';
    } finally {
      savingSlug = false;
    }
  }

  async function saveField(field, newValue) {
    await api(`nodes/${slug}`, { method: 'PATCH', body: { [field]: newValue } });
    showToast('Saved', 'success');
    patch.value.reload();
  }

  // Whether AI wrote the description
  // (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). Saved on pick,
  // and sent again with every description edit so the two stay together; on
  // a quilt that requires an answer, the description will not save without
  // one.
  let descAiUse = $state(null);
  async function saveDescription(value) {
    const aiMissing = aiAnswerMissing(getAiDisclosure(), descAiUse);
    if (aiMissing) throw new Error(aiMissing);
    await api(`nodes/${slug}`, {
      method: 'PATCH',
      body: { description: value, ai_use: aiField(getAiDisclosure(), descAiUse) },
    });
    showToast('Saved', 'success');
    patch.value.reload();
  }
  async function saveDescAiUse(value) {
    try {
      await saveField('ai_use', value);
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    }
  }

  // The patch-level declaration (decision 6). Saved on pick, and changing
  // it is audited, so a patch cannot quietly drop the badge.
  let savingAiWork = $state(false);
  async function saveAiWork(value) {
    savingAiWork = true;
    try {
      await saveField('ai_work', value);
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    } finally {
      savingAiWork = false;
    }
  }

  // The image pair (docs/adr/007). Seeded from the node and sent in one PATCH,
  // because neither half is valid without the other.
  let imageUrl = $state('');
  let imageAlt = $state('');
  // Whether AI made the image, asked beside its description
  // (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md, decision 3) and
  // saved with the pair.
  let imageAi = $state(null);
  let imageSeeded = $state('');
  let savingImage = $state(false);
  let imageError = $state('');

  $effect(() => {
    if (node?.id && imageSeeded !== node.id) {
      imageUrl = node.image_url || '';
      imageAlt = node.image_alt || '';
      imageAi = node.image_ai ?? null;
      descAiUse = node.ai_use ?? null;
      imageSeeded = node.id;
    }
  });

  let imageDirty = $derived(
    imageUrl.trim() !== (node?.image_url || '') ||
      imageAlt.trim() !== (node?.image_alt || '') ||
      (imageUrl.trim() !== '' && (imageAi ?? null) !== (node?.image_ai ?? null))
  );

  async function saveImage() {
    const aiMissing = imageUrl.trim() ? aiAnswerMissing(getAiDisclosure(), imageAi) : '';
    if (aiMissing) {
      imageError = aiMissing;
      return;
    }
    savingImage = true;
    imageError = '';
    try {
      await api(`nodes/${slug}`, {
        method: 'PATCH',
        body: {
          image_url: imageUrl.trim(),
          image_alt: imageAlt.trim(),
          // A removed image takes its answer with it.
          image_ai: aiField(getAiDisclosure(), imageUrl.trim() ? imageAi : null),
        },
      });
      showToast('Saved', 'success');
      patch.value.reload();
    } catch (e) {
      imageError = e.message || 'Could not save the image';
    } finally {
      savingImage = false;
    }
  }

  // Patch visibility. Each option carries the consequence, not just the word:
  // "Private" alone reads like a promise the patch page can't keep.
  const visibilityOptions = [
    {
      value: 'public',
      label: 'Public',
      description:
        'On the quilt. Anyone can find this patch through the quilt, search, the map, and public event feeds, and other quilts can follow it.',
    },
    {
      value: 'private',
      label: 'Private',
      description:
        'Off the quilt. Kept out of the quilt, search, the map, and public feeds, and it does not federate.',
    },
  ];
  let currentVisibility = $derived(node?.visibility || 'public');
  let savingVisibility = $state(false);

  async function saveVisibility(value) {
    if (value === currentVisibility) return;
    savingVisibility = true;
    try {
      await saveField('visibility', value);
    } catch (e) {
      showToast(e.message || 'Failed to save visibility', 'error');
    } finally {
      savingVisibility = false;
    }
  }

  // Event suggestions switch (docs/adr/026): whether non-members can
  // suggest events to this patch for admin review.
  let savingSuggestions = $state(false);
  async function saveSuggestions(enabled) {
    savingSuggestions = true;
    try {
      await saveField('accept_event_suggestions', enabled);
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    } finally {
      savingSuggestions = false;
    }
  }

  // Whether the organisation says it is a nonprofit (#448). A field and not
  // a tag: tags place patches and draw motifs (docs/adr/021), and a legal
  // structure says nothing about who a patch is like.
  let savingNonprofit = $state(false);
  async function saveNonprofit(value) {
    savingNonprofit = true;
    try {
      await saveField('nonprofit', value);
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
    } finally {
      savingNonprofit = false;
    }
  }

  // The moved-to pointer (docs/adr/090). Its own block rather than an
  // InlineEdit, because it needs a sentence saying what setting it does to
  // the patch, and because clearing it is a real act somebody will want.
  let movedTo = $state('');
  let movedSeeded = $state('');
  let savingMoved = $state(false);
  let movedError = $state('');

  $effect(() => {
    if (node?.id && movedSeeded !== node.id) {
      movedTo = node.moved_to || '';
      movedSeeded = node.id;
    }
  });

  let movedDirty = $derived(movedTo.trim() !== (node?.moved_to || ''));

  async function saveMovedTo(value) {
    savingMoved = true;
    movedError = '';
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body: { moved_to: value } });
      showToast('Saved', 'success');
      movedSeeded = '';
      patch.value.reload();
    } catch (e) {
      movedError = e.message || 'Could not save that link';
    } finally {
      savingMoved = false;
    }
  }

  // When the group started (docs/adr/098). A date input rather than an
  // InlineEdit, which has no date type. Blank means the group started with
  // its patch; a date means it predates it, and the voting tenure the patch
  // may require is capped at that age.
  let foundedAt = $state('');
  let foundedSeeded = $state('');
  let savingFounded = $state(false);
  let foundedError = $state('');
  const today = new Date().toISOString().slice(0, 10);

  $effect(() => {
    if (node?.id && foundedSeeded !== node.id) {
      foundedAt = node.founded_at || '';
      foundedSeeded = node.id;
    }
  });

  let foundedDirty = $derived(foundedAt !== (node?.founded_at || ''));

  async function saveFoundedAt(value) {
    savingFounded = true;
    foundedError = '';
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body: { founded_at: value } });
      showToast('Saved', 'success');
      foundedSeeded = '';
      patch.value.reload();
    } catch (e) {
      foundedError = e.message || 'Could not save that date';
    } finally {
      savingFounded = false;
    }
  }

  // Every change to the list is one PATCH of the whole list: the order of
  // the array is the order of the buttons on the patch's page
  // (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md).
  async function saveLinks(updatedLinks, done) {
    savingLinks = true;
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body: { links: updatedLinks } });
      links = updatedLinks;
      showToast(done, 'success');
      patch.value.reload();
      return true;
    } catch (e) {
      showToast(e.message || 'Failed to save', 'error');
      return false;
    } finally {
      savingLinks = false;
    }
  }

  // Removing is offered inside the open form, so it closes the form.
  async function removeLink(index) {
    if (await saveLinks(links.filter((_, i) => i !== index), 'Link removed')) {
      cancelLinkForm();
      if (links.length < 2) reordering = false;
    }
  }

  function moveLink(index, by) {
    const next = moved(links, index, by);
    if (next === links) return;
    return saveLinks(next, 'Saved');
  }

  // The one form adds a link and edits one; editingLink is the index being
  // edited, or -1 for a new link.
  function startAddLink() {
    reordering = false;
    editingLink = -1;
    newLinkUrl = '';
    newLinkLabel = '';
    addingLink = true;
  }

  function startEditLink(index) {
    editingLink = index;
    newLinkUrl = links[index].url;
    newLinkLabel = links[index].label || '';
    addingLink = true;
  }

  function cancelLinkForm() {
    addingLink = false;
    editingLink = -1;
    newLinkUrl = '';
    newLinkLabel = '';
  }

  async function addLink() {
    if (!newLinkUrl.trim()) return;
    const entry = { url: newLinkUrl.trim(), label: newLinkLabel.trim() };
    const editing = editingLink >= 0;
    const updatedLinks = editing
      ? links.map((l, i) => (i === editingLink ? entry : l))
      : [...links, entry];
    if (await saveLinks(updatedLinks, editing ? 'Saved' : 'Link added')) cancelLinkForm();
  }
</script>

<div class="settings-info">
  <InlineEdit
    label="Name"
    value={node?.name || ''}
    type="text"
    onSave={(v) => saveField('name', v)}
    placeholder="Patch name"
  />

  <InlineEdit
    label="Description"
    value={node?.description || ''}
    type="textarea"
    onSave={saveDescription}
    placeholder="Describe this patch"
  />
  {#if getAiDisclosure() !== 'off'}
    <div class="ai-section">
      <AIUseQuestion bind:value={descAiUse} onchange={saveDescAiUse} legend="Did you use AI to write the description?" />
    </div>
  {/if}

  <!-- Location: the address, the clock it keeps, and the marker on the map,
       together because they all say where this patch is — in three different
       units. Each stays its own field: an address never implies a map
       position, and a pin is a position where a zone is what its clock
       reads (docs/adr/045). -->
  <div class="links-section location-section">
    <div class="links-header">
      <span class="links-label">Location</span>
    </div>
    <InlineEdit
      label="Address"
      value={node?.address || ''}
      type="text"
      onSave={(v) => saveField('address', v)}
      placeholder="e.g. Lancaster, PA"
    />

    <!--
      Where this patch keeps time (docs/adr/045). Next to the address because
      it is the same claim in the units a clock uses, and separate from the
      map marker for the same reason the address is: a pin is a position, a
      zone is what its clock reads.

      Every event this patch hosts inherits it, and a calendar feed the patch
      attaches is read in it — so a blank here is not neutral, it means the
      quilt's zone.
    -->
    <InlineEdit
      label="Timezone"
      value={node?.timezone || ''}
      type="text"
      onSave={(v) => saveTimezone(v)}
      placeholder={instanceTimezone || 'e.g. America/New_York'}
    />
    <p class="lt-hint field-hint">
      An IANA place name. Leave it empty to follow the quilt{instanceTimezone
        ? `, which keeps time in ${instanceTimezone.replace(/_/g, ' ')}`
        : ''}.
    </p>

    <!--
      The question docs/adr/067 makes unavoidable. Two answers, both
      defensible, neither a default: re-anchoring rewrites stored instants
      and leaving them alone rewrites every reading. Whichever is chosen,
      the toast says what happened and to how many.
    -->
    {#if zoneChoice}
      <div class="zone-choice">
        <p class="zone-choice-lead">
          {zoneChoice.events_affected} event{zoneChoice.events_affected === 1 ? '' : 's'}
          follow{zoneChoice.events_affected === 1 ? 's' : ''} this patch's timezone.
          Moving from {zoneChoice.from.replace(/_/g, ' ')} to {zoneChoice.to.replace(/_/g, ' ')}
          changes what time {zoneChoice.events_affected === 1 ? 'it reads' : 'they read'} as.
        </p>
        <div class="lt-actions zone-choice-actions">
          <button
            type="button"
            class="lt-btn lt-btn-primary"
            disabled={!!zoneSaving}
            onclick={() => resolveZoneChange('keep_clock')}
          >{zoneSaving === 'keep_clock'
              ? 'Moving...'
              : zoneChoice.events_affected === 1
                ? 'Keep the listed time'
                : 'Keep the listed times'}</button>
          <button
            type="button"
            class="lt-btn lt-btn-secondary"
            disabled={!!zoneSaving}
            onclick={() => resolveZoneChange('keep_instant')}
          >{zoneSaving === 'keep_instant'
              ? 'Saving...'
              : zoneChoice.events_affected === 1
                ? 'Leave the event where it is'
                : 'Leave the events where they are'}</button>
          <button
            type="button"
            class="lt-btn lt-btn-secondary"
            disabled={!!zoneSaving}
            onclick={() => (zoneChoice = null)}
          >Cancel</button>
        </div>
        <p class="lt-muted zone-choice-hint">
          Keeping listed times moves each event to the new zone, so 7pm stays 7pm.
          Leaving them where they are keeps the exact moment and changes the clock time shown.
          Events with a timezone of their own, and events from a calendar feed, are not touched.
        </p>
      </div>
    {/if}

    <!-- Map location (issue #4). Sharing a section with the address does
         not make them one claim: an address never implies a map position. -->
    <div class="map-block">
      <span class="sub-label">Map location</span>
      {#if onMap}
        <p class="location-state">
          On the map at <span class="location-coords">{locationReadout}</span>
        </p>
      {:else}
        <p class="lt-muted">Not on the map.</p>
      {/if}
      <p class="lt-muted tags-hint">
        Placing a marker adds this patch to the map. The marker can be
        approximate, and is separate from the address above.
      </p>

      {#if lookingUp}
        <p class="lt-muted tags-hint">Looking for this address...</p>
      {/if}

      {#if placingLocation}
        <MapLocationPicker
          lat={node?.latitude ?? null}
          lng={node?.longitude ?? null}
          center={mapCenter}
          saving={savingLocation}
          {suggestion}
          onSave={saveLocation}
          onCancel={closePicker}
        />
      {:else}
        <div class="lt-actions location-actions">
          <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={openPicker}>
            {onMap ? 'Adjust map location' : 'Set map location'}
          </button>
          {#if onMap}
            <ConfirmAction
              label="Remove from map"
              confirmLabel="Remove"
              variant="danger"
              disabled={savingLocation}
              onConfirm={removeLocation}
            />
          {/if}
        </div>
      {/if}
    </div>
  </div>

  <InlineEdit
    label="Website"
    value={node?.website || ''}
    type="text"
    onSave={(v) => saveField('website', v)}
    placeholder="https://..."
  />

  <!-- When the group started (docs/adr/098). Its own field because the
       voting tenure a patch may require is capped at its age, and a group
       older than its patch should be able to say so. -->
  <div class="links-section">
    <div class="links-header">
      <span class="links-label">Founded</span>
    </div>
    <input
      class="lt-field founded-input"
      type="date"
      max={today}
      bind:value={foundedAt}
      disabled={savingFounded}
    />
    <p class="lt-muted tags-hint">
      When this group started, if it predates its patch. Voting tenure is never
      required to be longer than the group has existed.
    </p>
    {#if foundedError}<p class="image-error">{foundedError}</p>{/if}
    {#if foundedDirty}
      <div class="lt-actions tags-actions">
        <button
          class="lt-btn lt-btn-primary lt-btn-sm"
          onclick={() => saveFoundedAt(foundedAt)}
          disabled={savingFounded}
        >{savingFounded ? 'Saving...' : 'Save'}</button>
        <button
          class="lt-btn lt-btn-secondary lt-btn-sm"
          onclick={() => { foundedAt = node?.founded_at || ''; foundedError = ''; }}
          disabled={savingFounded}
        >Cancel</button>
      </div>
    {/if}
  </div>

  <!-- Nonprofit (#448): a fact about how the organisation is set up, said by
       its admins and shown as a badge on the patch's page. -->
  <div class="links-section">
    <div class="links-header">
      <span class="links-label">Nonprofit</span>
    </div>
    <label class="lt-check toggle-row">
      <input
        type="checkbox"
        checked={node?.nonprofit === true}
        disabled={savingNonprofit}
        onchange={(e) => saveNonprofit(e.target.checked)}
      />
      <span>This is a nonprofit organisation</span>
    </label>
    <p class="lt-muted tags-hint" style="margin-top: 0.35rem;">
      Shown as a badge on this patch's page.
    </p>
  </div>

  <!-- AI work (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md,
       decision 6): said by this patch's admins and shown as a badge on its
       page and cards. An unclaimed patch carries no declaration; whoever
       claims it answers. -->
  {#if node?.status !== 'unclaimed'}
    <div class="links-section">
      <AIWorkQuestion value={node?.ai_work ?? null} disabled={savingAiWork} onchange={saveAiWork} />
    </div>
  {/if}

  <!-- The image and its description save together, unlike every other field
       here. They are only valid as a pair (docs/adr/007), so two separate
       inline edits would force you to write the description first and refuse
       the address until you had — backwards, and unexplained at the point of
       refusal. -->
  <div class="image-section">
    <span class="image-label">Image</span>
    <input class="lt-field" type="url" bind:value={imageUrl} disabled={savingImage} placeholder="https://..." />
    {#if imageUrl.trim()}
      <input class="lt-field" type="text" bind:value={imageAlt} disabled={savingImage} placeholder="Describe the image" />
      <AIUseQuestion bind:value={imageAi} legend="Was AI used to make this image?" disabled={savingImage} />
    {/if}
    <p class="image-hint lt-muted">
      Link a picture you already have online. Patchwork points at it and never
      keeps a copy, so it stays yours.
    </p>
    {#if imageError}<p class="image-error">{imageError}</p>{/if}
    {#if imageDirty}
      <button class="lt-btn lt-btn-sm lt-btn-primary" onclick={saveImage} disabled={savingImage}>
        {savingImage ? 'Saving...' : 'Save image'}
      </button>
    {/if}
  </div>

  <!-- Links section. The editor shows the buttons the way the patch's
       page draws them, so what an admin arranges is what a visitor gets
       (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md). Tapping a
       button opens its two fields in place. Reordering is its own mode:
       it is the rare act, and keeping its arrows out of the ordinary rows
       leaves each row one button. -->
  <div class="links-section">
    <div class="links-header links-header-row">
      <span class="links-label">Links</span>
      {#if links.length > 1 && !addingLink}
        <button
          type="button"
          class="lt-btn lt-btn-sm"
          class:lt-btn-secondary={!reordering}
          class:lt-btn-primary={reordering}
          aria-pressed={reordering}
          onclick={() => { reordering = !reordering; }}
        >{reordering ? 'Done' : 'Reorder'}</button>
      {/if}
    </div>
    {#snippet linkForm()}
      <div class="link-form">
        <label class="lt-label" for="link-label">Label</label>
        <input
          id="link-label"
          type="text"
          class="lt-field link-input"
          maxlength={MAX_LINK_LABEL}
          bind:value={newLinkLabel}
        />
        <label class="lt-label" for="link-url">Address</label>
        <input
          id="link-url"
          type="url"
          class="lt-field link-input"
          placeholder="https://..."
          bind:value={newLinkUrl}
        />
        <div class="link-form-actions">
          <button type="button" class="lt-btn lt-btn-primary lt-btn-sm" onclick={addLink} disabled={savingLinks || !newLinkUrl.trim()}>
            {savingLinks ? 'Saving...' : 'Save'}
          </button>
          <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={cancelLinkForm} disabled={savingLinks}>
            Cancel
          </button>
          {#if editingLink >= 0}
            <span class="link-form-remove">
              <ConfirmAction
                label="Remove"
                confirmLabel="Remove"
                variant="danger"
                disabled={savingLinks}
                onConfirm={() => removeLink(editingLink)}
              />
            </span>
          {/if}
        </div>
      </div>
    {/snippet}

    {#if links.length > 0}
      <ul class="links-list">
        {#each links as link, i}
          <li class="links-item">
            {#if addingLink && editingLink === i}
              {@render linkForm()}
            {:else if reordering}
              <span class="lt-btn lt-btn-secondary link-preview link-preview-still">{link.label || linkHost(link.url)}</span>
              <button
                type="button"
                class="lt-btn lt-btn-secondary link-move"
                aria-label="Move {link.label || linkHost(link.url)} up"
                disabled={savingLinks || i === 0}
                onclick={() => moveLink(i, -1)}
              ><ArrowUp size={16} /></button>
              <button
                type="button"
                class="lt-btn lt-btn-secondary link-move"
                aria-label="Move {link.label || linkHost(link.url)} down"
                disabled={savingLinks || i === links.length - 1}
                onclick={() => moveLink(i, 1)}
              ><ArrowDown size={16} /></button>
            {:else}
              <button
                type="button"
                class="lt-btn lt-btn-secondary link-preview"
                aria-label="Edit {link.label || linkHost(link.url)}"
                disabled={savingLinks}
                onclick={() => startEditLink(i)}
              >
                <span class="link-preview-text">{link.label || linkHost(link.url)}</span>
                <PencilSimple size={16} class="link-preview-pencil" />
              </button>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}

    {#if addingLink && editingLink === -1}
      {@render linkForm()}
    {:else if !reordering && links.length < MAX_LINKS}
      <button type="button" class="link-add" onclick={startAddLink} disabled={savingLinks}>
        <Plus size={16} /> Add link
      </button>
    {/if}
  </div>

  <!-- The patch's own link, to put in a bio or on a flyer. Its last part
       is the patch's address, which can change; every old one keeps
       leading here (docs/adr/2026-12-07-a-patch-can-change-its-address.md). -->
  <div class="links-section">
    <div class="links-header links-header-row">
      <span class="links-label">Share link</span>
      {#if !editingSlug}
        <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={startSlugEdit}>Change</button>
      {/if}
    </div>
    {#if editingSlug}
      <form class="link-form" onsubmit={(e) => { e.preventDefault(); saveSlug(); }}>
        <label class="lt-label" for="patch-slug">Address</label>
        <div class="slug-row">
          <span class="slug-prefix" aria-hidden="true">{slugPrefix}</span>
          <input
            id="patch-slug"
            type="text"
            class="lt-field slug-input"
            maxlength="60"
            autocapitalize="off"
            autocomplete="off"
            spellcheck="false"
            aria-describedby="patch-slug-hint{slugError ? ' patch-slug-error' : ''}"
            bind:value={slugDraft}
            oninput={tidySlugDraft}
          />
        </div>
        <p id="patch-slug-hint" class="lt-muted slug-hint">
          Old links will still work.
        </p>
        {#if slugError}
          <p id="patch-slug-error" class="lt-error-text slug-hint" role="alert">{slugError}</p>
        {/if}
        <div class="link-form-actions">
          <button type="submit" class="lt-btn lt-btn-primary lt-btn-sm" disabled={savingSlug || !slugDraft.trim()}>
            {savingSlug ? 'Saving...' : 'Save'}
          </button>
          <button type="button" class="lt-btn lt-btn-secondary lt-btn-sm" onclick={cancelSlugEdit} disabled={savingSlug}>
            Cancel
          </button>
        </div>
      </form>
    {:else}
      <ShareLink {slug} patchName={node?.name || ''} />
    {/if}
  </div>

  <!-- The patch's events, for its own website. The framed page answers
       only for a public patch, so a private one is offered nothing. -->
  {#if currentVisibility === 'public'}
    <div class="links-section">
      <div class="links-header">
        <span class="links-label">Events on your website</span>
      </div>
      <EmbedSnippet {slug} {node} />
    </div>
  {/if}

  <!-- Tags section -->
  <div class="links-section">
    <div class="links-header">
      <span class="links-label">Tags</span>
    </div>
    <p class="lt-muted tags-hint">
      Tags help people find this patch, and the quilt places patches with
      shared tags near each other. The first tag decides the default motif.
      {#if !isInstanceAdmin()}
        Missing a word? Suggest it, and an admin decides whether it joins the
        quilt's tags.
      {/if}
    </p>
    <TagPicker
      bind:selected={tags}
      onSuggest={suggestTag}
      pending={pendingTags}
      onWithdraw={withdrawSuggestion}
      disabled={savingTags}
    />
    {#if tagsDirty}
      <div class="lt-actions tags-actions">
        <button class="lt-btn lt-btn-primary lt-btn-sm" onclick={saveTags} disabled={savingTags}>
          {savingTags ? 'Saving...' : 'Save tags'}
        </button>
        <button class="lt-btn lt-btn-secondary lt-btn-sm" onclick={resetTags} disabled={savingTags}>
          Cancel
        </button>
      </div>
    {/if}
  </div>

  <!-- Visibility. The old control was a bare Public/Private select, which
       named a state without saying what it does — and said nothing about the
       one thing admins asked: whether it covers the patch's documents too
       (it doesn't; charters carry their own switch, docs/adr/036). -->
  <div class="links-section">
    <div class="links-header">
      <span class="links-label">Visibility</span>
    </div>
    <p class="lt-muted tags-hint">
      Patch specific configuration. Events, members, and documents carry their own visibility.
    </p>
    <div class="choice-list">
      {#each visibilityOptions as opt}
        <label class="choice" class:selected={currentVisibility === opt.value}>
          <input
            type="radio"
            name="patch-visibility"
            value={opt.value}
            checked={currentVisibility === opt.value}
            disabled={savingVisibility}
            onchange={() => saveVisibility(opt.value)}
          />
          <span class="choice-text">
            <span class="choice-label">{opt.label}</span>
            <span class="lt-muted choice-desc">{opt.description}</span>
          </span>
        </label>
      {/each}
    </div>
    <p class="lt-muted tags-hint caveat">
      Either way, anyone holding a direct link can open this patch's page. Private
      keeps it from being found, not from being visited.
    </p>
  </div>

  <!-- Membership policy. Stated, not set — the control belongs to the rules
       (see MEMBERSHIP_POLICY_LABEL above). Sits under Visibility because
       the two are the questions admins ask together: who can see this, and
       who can get in. -->
  <div class="links-section">
    <div class="links-header">
      <span class="links-label">Membership policy</span>
    </div>
    {#if membershipPolicyLabel}
      <p class="lt-muted tags-hint">{membershipPolicyLabel}</p>
    {/if}
    {#if isPatchAdmin}
      <a
        class="policy-link"
        href="/patches/{slug}/governance/rules/propose"
        onclick={(e) => { e.preventDefault(); navigate(`/patches/${slug}/governance/rules/propose`); }}
      >Change membership policy</a>
      <p class="lt-muted tags-hint caveat">
        This is part of the patch's rules. Changing it applies immediately or
        goes to a vote, depending on the patch's decision method.
      </p>
    {:else}
      <p class="lt-muted tags-hint caveat">
        Changed in Governance, by an admin of this patch.
      </p>
    {/if}
  </div>

  <!-- Event suggestions section (docs/adr/026) -->
  <div class="links-section">
    <div class="links-header">
      <span class="links-label">Event suggestions</span>
    </div>
    <label class="lt-check toggle-row">
      <input
        type="checkbox"
        checked={node?.accept_event_suggestions === true}
        disabled={savingSuggestions}
        onchange={(e) => saveSuggestions(e.target.checked)}
      />
      <span>Let non-members suggest events to this patch</span>
    </label>
    <p class="lt-muted tags-hint" style="margin-top: 0.35rem;">
      Suggestions wait in your events queue until an admin approves them.
    </p>
  </div>

  {#if addedBy}
    <div class="links-section">
      <div class="links-header">
        <span class="links-label">Who added this patch</span>
      </div>
      <p class="lt-muted tags-hint">
        {addedBy.display_name || addedBy.username} added this patch to the quilt before it was claimed.
      </p>
      <label class="lt-check toggle-row">
        <input
          type="checkbox"
          checked={patch.value.addedByHidden === true}
          disabled={savingAddedBy}
          onchange={(e) => saveAddedByHidden(e.target.checked)}
        />
        <span>Hide this patch from their profile</span>
      </label>
    </div>
  {/if}

  <!-- We've moved (docs/adr/090). Last, because it is the one setting that
       is about leaving rather than about running the patch. -->
  <div class="links-section">
    <div class="links-header">
      <span class="links-label">We have moved</span>
    </div>
    <p class="lt-muted tags-hint">
      Point this patch at its new home. The page here keeps working and stays
      readable, with a banner saying where the patch went. New joins, new
      follows and event suggestions from outside are turned away and sent to
      the new address. Members and admins keep everything they had. Clear the
      field to undo it.
    </p>
    <input
      class="lt-field moved-input"
      type="url"
      bind:value={movedTo}
      disabled={savingMoved}
      placeholder="https://their-quilt.example.com/patches/gallery-row"
    />
    {#if movedError}<p class="image-error">{movedError}</p>{/if}
    {#if movedDirty}
      <div class="lt-actions tags-actions">
        <button
          class="lt-btn lt-btn-primary lt-btn-sm"
          onclick={() => saveMovedTo(movedTo.trim())}
          disabled={savingMoved}
        >{savingMoved ? 'Saving...' : 'Save'}</button>
        <button
          class="lt-btn lt-btn-secondary lt-btn-sm"
          onclick={() => { movedTo = node?.moved_to || ''; movedError = ''; }}
          disabled={savingMoved}
        >Cancel</button>
      </div>
    {/if}
  </div>

</div>

<style>
  .field-hint {
    margin: -0.5rem 0 1rem;
  }

  .zone-choice {
    margin: -0.5rem 0 1.25rem;
    padding: 0.85rem 1rem;
    border: 1px solid var(--color-border);
    border-radius: 4px;
    background: var(--color-surface);
  }

  .zone-choice-lead {
    margin: 0 0 0.75rem;
    font-size: 0.95rem;
  }

  .zone-choice-hint {
    margin: 0.75rem 0 0;
    font-size: 0.85rem;
  }

  .settings-info {
    max-width: var(--pw-measure-narrow);
  }

  .image-section {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    padding: 0.85rem 0;
    border-top: 1px solid var(--color-border);
  }

  .image-label {
    font-size: 0.82rem;
    font-weight: 500;
    color: var(--color-text-muted);
  }


  .image-hint {
    font-size: 0.78rem;
    line-height: 1.5;
    margin: 0;
  }

  .image-error {
    font-size: 0.8rem;
    color: var(--color-error);
    margin: 0;
  }

  .image-section .lt-btn {
    align-self: flex-start;
  }


  .moved-input {
    width: 100%;
  }

  .ai-section {
    padding: 0 0 0.6rem;
  }

  .links-section {
    padding: 0.6rem 0;
    border-top: 1px solid var(--color-border);
  }

  .links-header {
    margin-bottom: 0.4rem;
  }

  .links-label {
    font-size: 0.78rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--color-text-muted);
  }

  .links-header-row {
    min-height: var(--lt-target);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
  }

  .links-list {
    list-style: none;
    padding: 0;
    margin: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .links-item {
    display: flex;
    align-items: stretch;
    gap: 0.4rem;
  }

  /* The button as the patch's page draws it (PatchProfileGlimpses'
     .link-button), with a pencil at its end saying it opens. The text is
     centred in the whole button, so the pencil is placed, not flowed. */
  .link-preview {
    position: relative;
    flex: 1;
    min-width: 0;
    display: flex;
    justify-content: center;
    text-align: center;
    white-space: normal;
    overflow-wrap: anywhere;
    padding-left: 2.25rem;
    padding-right: 2.25rem;
  }

  .link-preview :global(.link-preview-pencil) {
    position: absolute;
    right: 0.75rem;
    top: 50%;
    transform: translateY(-50%);
    color: var(--color-text-muted);
  }

  /* In reorder mode the button is a picture of itself. */
  .link-preview-still {
    cursor: default;
    padding-left: 0.75rem;
    padding-right: 0.75rem;
  }

  .link-move {
    flex: none;
    padding-left: 0.7rem;
    padding-right: 0.7rem;
  }

  .link-add {
    display: flex;
    width: 100%;
    align-items: center;
    justify-content: center;
    gap: 0.35rem;
    margin-top: 0.5rem;
    min-height: var(--lt-target);
    padding: 0.5rem 0.75rem;
    font: inherit;
    font-weight: 600;
    color: var(--color-text-muted);
    background: none;
    border: 1.5px dashed var(--color-border);
    border-radius: var(--radius);
    cursor: pointer;
  }

  .link-add:hover:not(:disabled) {
    color: var(--color-text);
    border-color: var(--color-text-muted);
  }

  .link-form {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    padding: 0.75rem;
    border: 1px solid var(--color-text-muted);
    border-radius: var(--radius);
  }

  .links-list + .link-form {
    margin-top: 0.5rem;
  }

  .link-form .lt-label {
    margin: 0;
  }

  .link-form .lt-label:not(:first-child) {
    margin-top: 0.35rem;
  }

  .link-form-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }

  .link-form-remove {
    margin-left: auto;
  }

  .link-input {
    width: 100%;
  }

  /* The address field reads as the link it makes: the fixed part of the
     share link, then the part being typed. On a phone the prefix stacks
     above the field rather than squeezing it. */
  .slug-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.25rem 0.4rem;
  }

  .slug-prefix {
    font-weight: 600;
    color: var(--color-text-muted);
    overflow-wrap: anywhere;
  }

  .slug-input {
    flex: 1 1 12rem;
    min-width: 0;
    font-weight: 600;
  }

  .slug-hint {
    margin: 0.25rem 0 0;
    font-size: 0.85rem;
  }


  .toggle-row {
    font-size: 0.88rem;
  }

  .toggle-row input {
    accent-color: var(--color-primary);
  }

  .choice-list {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    margin-top: 0.5rem;
  }

  .choice {
    display: flex;
    gap: 0.55rem;
    align-items: flex-start;
    padding: 0.55rem 0.65rem;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    cursor: pointer;
    transition: border-color 150ms ease, background 150ms ease;
  }

  .choice:hover {
    border-color: var(--color-primary);
  }

  .choice.selected {
    border-color: var(--color-primary);
    background: color-mix(in srgb, var(--color-primary) 6%, transparent);
  }

  .choice input {
    margin-top: 0.2rem;
    flex-shrink: 0;
  }

  .choice-text {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
  }

  .choice-label {
    font-size: 0.9rem;
    font-weight: 500;
  }

  .choice-desc {
    font-size: 0.8rem;
    line-height: 1.45;
  }

  .caveat {
    margin-top: 0.5rem;
  }

  .policy-link {
    font-size: 0.85rem;
    font-weight: 500;
  }

  .tags-hint {
    font-size: 0.8rem;
    margin-bottom: 0.5rem;
  }

  .tags-actions {
    margin-top: 0.5rem;
  }

  /* The address, timezone and map marker are sub-fields of one Location
     section, so their labels step down from the section's own. */
  .location-section :global(.lt-inline-edit) {
    padding: 0.4rem 0;
    border-top: none;
  }

  .location-section :global(.lt-inline-edit-head > .lt-eyebrow),
  .sub-label {
    font-size: 0.82rem;
    font-weight: 500;
    text-transform: none;
    letter-spacing: normal;
    color: var(--color-text-muted);
  }

  /* The field after the section gets the same rule the fields draw between
     themselves; without it the section just runs into Website. */
  .location-section + :global(.lt-inline-edit) {
    border-top: 1px solid var(--color-border);
  }

  .location-section .field-hint {
    margin: -0.25rem 0 0.75rem;
  }

  .map-block {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    padding-top: 0.4rem;
  }

  .map-block .tags-hint,
  .map-block .location-state,
  .map-block .location-actions {
    margin: 0;
  }

  .location-state {
    font-size: 0.88rem;
    margin: 0 0 0.15rem;
  }

  .location-coords {
    font-variant-numeric: tabular-nums;
    color: var(--color-text-muted);
  }

  .location-actions {
    margin-top: 0.5rem;
  }

</style>
