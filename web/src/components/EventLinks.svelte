<script>
  // Event links (docs/adr/032), which the page calls co-hosts
  // (docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-share-the-pen.md):
  // the "Hosted by" line names the owning patch and every confirmed co-host
  // as equals, for everyone; the handshake controls only appear for admins
  // who can act. Cross-quilt mentions are doorways, plain external links.
  import { LinkSimple, ArrowSquareOut, X, Check } from 'phosphor-svelte';
  import { api } from '../lib/api.js';
  import { navigate } from '../stores/router.svelte.js';
  import { isAdmin, isTrustedContributor, getTrustedPatches } from '../stores/auth.svelte.js';
  import { getMembershipRoles, getMemberships } from '../stores/memberships.svelte.js';
  import { getSubmissionsEnabled } from '../stores/quilt.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';
  import { patchPickerProvider } from '../lib/finderProviders.js';
  import { parsePatchLink } from '../lib/patchLink.js';
  import WorkspaceSearch from './WorkspaceSearch.svelte';
  import SeriesCoHosts from './SeriesCoHosts.svelte';

  // `trailing` renders after the hosts on the same line: the event page's
  // pills (community-submitted, the tier chip) belong beside who hosts it.
  let { event, onChanged, trailing } = $props();

  let links = $derived(event?.links || []);
  let mentions = $derived(event?.mentions || []);
  let confirmed = $derived(links.filter((l) => l.status === 'confirmed'));
  let pending = $derived(links.filter((l) => l.status === 'pending'));

  // Everyone the line names, in order: the owner, the confirmed co-hosts in
  // the order they were linked, then cross-quilt mentions. Which one holds
  // the row is not said here; it shows in who gets Delete.
  let hosts = $derived([
    ...(event?.node_name ? [{ kind: 'owner', key: 'owner', slug: event.node_slug, name: event.node_name }] : []),
    ...confirmed.map((l) => ({ kind: 'link', key: l.id, slug: l.node_slug, name: l.node_name, link: l })),
    ...mentions.map((m) => ({ kind: 'mention', key: m.id, slug: m.slug, name: m.name || m.slug, mention: m })),
  ]);

  // "A and B", "A, B, and C": the serial comma, because a band called
  // "Nick Cove and The Wandering" in a list without it reads as two bands.
  function separator(i, n) {
    if (i === 0) return ' ';
    if (i === n - 1) return n === 2 ? ' and ' : ', and ';
    return ', ';
  }

  // The unclaimed patches a per-patch trust grant reaches, by slug. The
  // session lists them (auth/me `trusted_patches`) because no membership
  // can: an unclaimed patch admits nobody.
  let trustedSlugs = $derived(new Set(getTrustedPatches().map((p) => p.slug)));

  // Mirrors the server's userSpeaksForNode. Standing attaches to the
  // patch, not the event: instance admins everywhere, patch admins on
  // their own, and a trusted contributor on any patch while it is
  // unclaimed (docs/adr/057) — at either scope of the grant
  // (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-
  // calendar). The quilt-wide flag is on the signed-in user; a per-patch
  // grant is not, so it is read from wherever the payload in hand states
  // it: `viewerTrusted` is the event's own answer for its own patch, and
  // `trustedSlugs` is the session's list for everything else. The status
  // check comes first and is not optional: on a claimed patch the grant
  // is worth nothing, on either side of the handshake. Keeping this in
  // step with the server is what stops the UI offering a control the API
  // will 403.
  function speaksFor(slug, status, viewerTrusted = false) {
    if (isAdmin()) return true;
    if (getMembershipRoles().get(slug) === 'admin') return true;
    if (status !== 'unclaimed') return false;
    return viewerTrusted || isTrustedContributor() || trustedSlugs.has(slug);
  }

  let ownerAdmin = $derived(
    speaksFor(event?.node_slug, event?.node_status, event?.viewer_trusted === true)
  );
  // Patches this person speaks for, minus the owner — the ones they could
  // request a link for from this side of the handshake: the patches they
  // admin, then the unclaimed patches a per-patch grant reaches, which no
  // membership lists. Carries the name, because a slug is not what anyone
  // calls their patch.
  let spokenForPatches = $derived.by(() => {
    const out = [];
    const seen = new Set();
    for (const m of getMemberships()) {
      if (m.role === 'admin' && m.status === 'active' && m.node_slug !== event?.node_slug) {
        out.push({ slug: m.node_slug, label: m.node_name || m.node_slug });
        seen.add(m.node_slug);
      }
    }
    for (const p of getTrustedPatches()) {
      if (p.slug !== event?.node_slug && !seen.has(p.slug)) {
        out.push({ slug: p.slug, label: p.name || p.slug });
      }
    }
    return out;
  });
  // A quilt-wide trusted contributor may propose any unclaimed patch onto
  // this event, so their reach isn't enumerable from memberships alone and
  // needs the picker. A per-patch grant is enumerable — it is the list
  // above — so it gets buttons like an admin's own patches do.
  let reachesBeyondOwn = $derived(ownerAdmin || isTrustedContributor());
  // Co-hosting is for public events
  // (docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-share-the-pen.md):
  // a confirmed link never widens who may read an event, so on a followers
  // or members event the co-host's admins could not read what they host.
  // The offer goes; links the event already has keep showing.
  let isPublic = $derived((event?.visibility || 'public') === 'public');
  let canAct = $derived(isPublic && (reachesBeyondOwn || spokenForPatches.length > 0));

  let adding = $state(false);
  let busy = $state(false);
  // The chosen target, held before it is submitted. The picker cannot
  // submit on select the way the aggregator's does: absorption is a human
  // choice made *between* choosing a patch and requesting the link
  // (docs/adr/032), so there has to be a moment where a target is chosen
  // and nothing has been written yet. The pasted-link path lands here too.
  //   { kind: 'patch',   slug, name }
  //   { kind: 'mention', host, slug, target }
  let staged = $state(null);
  // Duplicate absorption is a human choice in the flow (docs/adr/032):
  // when the acting admin speaks for the linked side, their patch's
  // same-week events are offered as optional replacements.
  let duplicates = $state([]);
  let absorbId = $state('');
  let confirmingNode = $state('');

  // Patches already spoken for on this event, by slug: the owner (which
  // the server refuses outright) and anything linked or pending.
  let takenSlugs = $derived.by(() => {
    const m = new Map();
    for (const l of links) m.set(l.node_slug, l.status);
    return m;
  });

  // The picker's corpus. Owner-side, every public patch is a legitimate
  // proposal. Otherwise only the patches this person may speak for, since
  // the server refuses the rest — a corpus that offers what will 403 is
  // worse than a short one. The owning patch is omitted rather than shown
  // refused: it isn't a rejected candidate, it's the subject of the
  // sentence. Already-linked patches ARE shown refused, with the reason —
  // that answers the question someone is asking when they search for a
  // patch whose chip they can't see (a pending link is invisible to
  // everyone but the two sides).
  function linkPatchProvider() {
    return patchPickerProvider((n) => {
      if (n.slug === event?.node_slug) return null;
      if (!ownerAdmin && !speaksFor(n.slug, n.status)) return null;
      const taken = takenSlugs.get(n.slug);
      return {
        type: n.status === 'unclaimed' ? 'Unclaimed patches' : 'Patches',
        sublabel: taken === 'confirmed'
          ? 'already linked'
          : taken === 'pending'
            ? 'link already requested'
            : n.description
              ? n.description.slice(0, 60)
              : '',
        disabled: !!taken,
      };
    });
  }

  // A pasted patch URL means "this one", not a search for its characters
  // — the same reading SocialShell gives it for the follow path
  // (docs/adr/024). Unlike that one it never acts: it stages, because
  // naming a public co-host is not something a paste should do
  // behind your back. A local URL stages as an ordinary link proposal,
  // never a consent-free mention (docs/adr/032), and it reaches patches
  // the listing won't enumerate — holding the URL is how a private patch
  // was legitimately found (docs/adr/033).
  function recognizePatchLink(value) {
    const parsed = parsePatchLink(value);
    if (!parsed) return false;
    const { host, slug } = parsed;
    const target = value.trim();
    if (host === location.host) {
      if (slug === event?.node_slug) {
        showToast('That is this event\u2019s own patch', 'error');
        return true;
      }
      stagePatch({ slug, label: slug });
    } else if (ownerAdmin) {
      staged = { kind: 'mention', host, slug, target };
    } else {
      showToast('Only this patch\u2019s admins can add a mention', 'error');
    }
    return true;
  }

  function stagePatch(item) {
    staged = { kind: 'patch', slug: item.slug, name: item.label };
    loadDuplicates(item.slug);
    // A pasted link arrives as a slug with no name — GetNode serves a
    // private patch by slug, so this is also how one gets a readable
    // chip. Best-effort: the slug already staged is a working label.
    if (item.label === item.slug) {
      api(`nodes/${item.slug}`)
        .then((n) => {
          if (n?.name && staged?.slug === item.slug) staged = { ...staged, name: n.name };
        })
        .catch(() => {});
    }
  }

  function suggestPatch(q) {
    navigate(`/submit?name=${encodeURIComponent(q)}`);
  }

  function resetAdd() {
    adding = false;
    staged = null;
    duplicates = [];
    absorbId = '';
  }

  async function loadDuplicates(slug) {
    duplicates = [];
    absorbId = '';
    if (!slug || !event?.starts_at || getMembershipRoles().get(slug) !== 'admin') return;
    try {
      const day = event.starts_at.slice(0, 10);
      const from = `${day}T00:00:00Z`;
      const to = new Date(new Date(`${day}T00:00:00Z`).getTime() + 2 * 86400000)
        .toISOString().slice(0, 19) + 'Z';
      const res = await api(`events?node_slug=${encodeURIComponent(slug)}&from=${from}&to=${to}`);
      duplicates = (res.items || []).filter((e) => e.id !== event.id && e.node_slug === slug);
    } catch {}
  }

  async function submitLink() {
    if (!staged || busy) return;
    busy = true;
    try {
      const body = { target: staged.kind === 'mention' ? staged.target : staged.slug };
      if (absorbId) body.absorb_event_id = absorbId;
      const res = await api(`events/${event.id}/links`, { method: 'POST', body });
      showToast(res?.host ? 'Mention added' : res?.status === 'confirmed' ? 'Co-host added' : 'Request sent');
      resetAdd();
      onChanged?.();
    } catch (e) {
      showToast(e.data?.error || e.message || 'Failed to request link', 'error');
    } finally {
      busy = false;
    }
  }

  // The linked side of a row, by the same rule as the owner side: the
  // server gates both on userSpeaksForNode, so a trusted contributor
  // confirms or removes for an unclaimed linked patch too (docs/adr/057).
  // The row carries its patch's status for exactly this.
  function speaksForLinked(l) {
    return speaksFor(l.node_slug, l.node_status);
  }

  function canConfirm(l) {
    // The side that didn't initiate confirms.
    if (l.initiated_by === 'owner') return speaksForLinked(l);
    return ownerAdmin;
  }

  function canRemove(l) {
    return ownerAdmin || speaksForLinked(l);
  }

  async function startConfirm(l) {
    confirmingNode = l.node_id;
    // Absorption is the linked side's call — offered only when this
    // confirmer speaks for the linked patch.
    if (l.initiated_by === 'owner') await loadDuplicates(l.node_slug);
  }

  async function confirmLink(l) {
    busy = true;
    try {
      const body = absorbId ? { absorb_event_id: absorbId } : {};
      await api(`events/${event.id}/links/${l.node_id}/confirm`, { method: 'POST', body });
      showToast(`${l.node_name} is a co-host`);
      confirmingNode = '';
      duplicates = [];
      absorbId = '';
      onChanged?.();
    } catch (e) {
      showToast(e.message || 'Failed to confirm link', 'error');
    } finally {
      busy = false;
    }
  }

  async function removeLink(l) {
    try {
      await api(`events/${event.id}/links/${l.node_id}`, { method: 'DELETE' });
      showToast(l.status === 'pending' ? 'Request removed' : `Removed ${l.node_name}`);
      onChanged?.();
    } catch (e) {
      showToast(e.message || 'Failed to remove link', 'error');
    }
  }

  async function removeMention(m) {
    try {
      await api(`events/${event.id}/mentions/${m.id}`, { method: 'DELETE' });
      onChanged?.();
    } catch (e) {
      showToast(e.message || 'Failed to remove mention', 'error');
    }
  }
</script>

<div class="event-links">
  {#if hosts.length}
    <div class="host-row">
      <!-- One sentence, so it is written with no whitespace between tags:
           the separators are expressions, and any newline inside a name's
           span renders as a space before the comma after it. -->
      <span class="hosts">Hosted by{#each hosts as h, i (h.key)}{separator(i, hosts.length)}<span class="host"
          >{#if h.kind === 'mention'}<a
              class="host-link"
              href="https://{h.mention.host}/patches/{h.slug}"
              target="_blank"
              rel="noopener noreferrer"
            >{h.name}<ArrowSquareOut size={11} /></a><span class="mention-host">{' '}{h.mention.host}</span
            >{#if ownerAdmin}<button class="host-remove" title="Remove mention" onclick={() => removeMention(h.mention)}
              ><X size={11} /></button
            >{/if}{:else}<a
              class="host-link"
              href="/patches/{h.slug}"
              onclick={(e) => { e.preventDefault(); navigate(`/patches/${h.slug}`); }}
            >{h.name}</a
            >{#if h.kind === 'link' && canRemove(h.link)}<button class="host-remove" title={event.series_id ? `Remove ${h.name} as a co-host of this date` : `Remove ${h.name} as a co-host`} onclick={() => removeLink(h.link)}
              ><X size={11} /></button
            >{/if}{/if}</span
        >{/each}</span>
      {@render trailing?.()}
    </div>
  {/if}

    {#each pending as l (l.id)}
      <div class="pending-row">
        <span class="lt-muted">
          <!-- Said from where the reader stands: the side that confirms is
               being asked, the side that asked is waiting. -->
          {#if l.initiated_by === 'owner'}
            {#if canConfirm(l)}
              <strong>{event.node_name}</strong> asked <strong>{l.node_name}</strong> to co-host this event
            {:else}
              Waiting for <strong>{l.node_name}</strong> to confirm as a co-host
            {/if}
          {:else if canConfirm(l)}
            <strong>{l.node_name}</strong> asked to co-host this event
          {:else}
            Waiting for <strong>{event.node_name}</strong> to confirm <strong>{l.node_name}</strong> as a co-host
          {/if}
        </span>
        {#if canConfirm(l)}
          {#if confirmingNode === l.node_id}
            {#if duplicates.length}
              <select bind:value={absorbId} data-density="compact" class="lt-field absorb-select">
                <option value="">Keep all my events</option>
                {#each duplicates as d (d.id)}
                  <option value={d.id}>Replace "{d.title}"</option>
                {/each}
              </select>
            {/if}
            <button class="lt-btn lt-btn-sm" disabled={busy} onclick={() => confirmLink(l)}>
              <Check size={13} /> Confirm
            </button>
          {:else}
            <button class="lt-btn lt-btn-sm" onclick={() => startConfirm(l)}>Review</button>
          {/if}
        {/if}
        {#if canRemove(l)}
          <button class="lt-btn lt-btn-sm lt-btn-secondary" onclick={() => removeLink(l)}>Remove</button>
        {/if}
      </div>
    {/each}

    <!-- On a date of a repeating event: the co-hosts of every date, for
         the two sides of each. -->
    <SeriesCoHosts {event} mayAsk={ownerAdmin || spokenForPatches.length > 0} {onChanged} />

    {#if canAct}
      {#if adding}
        <div class="add-row">
          {#if staged}
            <span class="lt-chip lt-chip-pending staged">
              {#if staged.kind === 'mention'}
                <ArrowSquareOut size={12} />
                {staged.slug}
                <span class="mention-host">{staged.host}</span>
              {:else}
                {staged.name}
              {/if}
              <button class="lt-chip-remove" title="Choose a different patch" onclick={() => { staged = null; duplicates = []; absorbId = ''; }}>
                <X size={11} />
              </button>
            </span>
            {#if duplicates.length}
              <select bind:value={absorbId} data-density="compact" class="lt-field absorb-select">
                <option value="">Keep all my events</option>
                {#each duplicates as d (d.id)}
                  <option value={d.id}>Replace "{d.title}"</option>
                {/each}
              </select>
            {/if}
            <button class="lt-btn lt-btn-sm" disabled={busy} onclick={submitLink}>
              {staged.kind === 'mention' ? 'Add mention' : 'Request'}
            </button>
          {:else if reachesBeyondOwn}
            <div class="picker-slot">
              <WorkspaceSearch
                variant="picker"
                placeholder="Find a patch…"
                provider={linkPatchProvider}
                onSelect={stagePatch}
                intercept={recognizePatchLink}
                suggestLabel={(q) => `Suggest “${q}” as a patch`}
                onSuggest={getSubmissionsEnabled() ? suggestPatch : null}
              />
            </div>
          {:else}
            <!-- Not owner-side: the only patches this person may put on
                 someone else's event are the ones they admin or hold a
                 per-patch trust grant on. That is a handful of known
                 names, so it is buttons — a search field over two items,
                 which reveals nothing until you type, would hide the
                 whole choice behind a guess. -->
            {#each spokenForPatches as patch (patch.slug)}
              <button
                class="lt-btn lt-btn-sm lt-btn-secondary"
                disabled={busy || takenSlugs.has(patch.slug)}
                onclick={() => stagePatch(patch)}
              >
                {patch.label}{#if takenSlugs.get(patch.slug) === 'pending'}{' (requested)'}{:else if takenSlugs.get(patch.slug) === 'confirmed'}{' (co-host)'}{/if}
              </button>
            {/each}
          {/if}
          <button class="lt-btn lt-btn-sm lt-btn-secondary" onclick={resetAdd}>Cancel</button>
        </div>
      {:else}
        <button class="link-btn" onclick={() => (adding = true)}>
          <LinkSimple size={13} weight="duotone" />
          Add a co-host
        </button>
      {/if}
    {/if}
</div>

<style>
  .event-links {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    margin-bottom: 1.25rem;
  }

  .host-row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  .hosts {
    font-size: 0.9rem;
    color: var(--color-text-muted);
  }

  .host {
    white-space: nowrap;
  }

  .host-link {
    display: inline-flex;
    align-items: center;
    gap: 0.2rem;
    font-weight: 600;
    color: var(--color-primary);
    text-decoration: none;
    white-space: normal;
  }

  .host-link:hover {
    text-decoration: underline;
  }

  .host-remove {
    display: inline-flex;
    align-items: center;
    margin-left: 0.15rem;
    padding: 0;
    border: none;
    background: none;
    color: var(--color-text-muted);
    cursor: pointer;
    vertical-align: middle;
  }

  .host-remove:hover {
    color: var(--color-error);
  }

  .lt-chip {
    cursor: default;
    color: var(--color-text);
  }

  .mention-host {
    font-size: 0.72rem;
    color: var(--color-text-muted);
  }

  .lt-chip-remove:hover {
    color: var(--color-error);
  }

  .pending-row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    flex-wrap: wrap;
    padding: 0.5rem 0.75rem;
    border: 1px dashed var(--color-border);
    border-radius: var(--radius);
    font-size: 0.85rem;
  }

  .pending-row .lt-muted {
    color: var(--color-text-muted);
  }

  .add-row {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    flex-wrap: wrap;
  }

  /* Sized to the dropdown, not to the row. The picker variant anchors its
     panel to the field's right edge and gives it a 26rem floor, so a field
     allowed to fill the row leaves the panel visibly detached from the box
     that opened it. Matching the two makes them read as one control. */
  .picker-slot {
    flex: 0 1 min(26rem, 100%);
    min-width: 220px;
    position: relative;
  }

  /* A staged target reads as the chip it is about to become, so the
     confirm step shows the shape of its own outcome. */
  .staged {
    color: var(--color-text);
    font-weight: 600;
  }

  /* min-width fits "Keep all my events", so choosing a replacement does
     not shove Confirm along (Chromium's styled select is as wide as the
     choice showing); a long title still widens it, up to the max. */
  .absorb-select {
    min-width: 12em;
    max-width: 240px;
  }

  .link-btn {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    align-self: flex-start;
    border: none;
    background: none;
    padding: 0;
    font-size: 0.8rem;
    color: var(--color-text-muted);
    cursor: pointer;
  }

  .link-btn:hover {
    color: var(--color-primary);
  }
</style>
