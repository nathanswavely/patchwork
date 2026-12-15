<script>
  import { getContext } from 'svelte';
  import { api } from '../lib/api.js';
  import { showToast } from '../stores/toast.svelte.js';
  import SegmentedControl from './SegmentedControl.svelte';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let node = $derived(patch.value.node);

  // Who appears in the patch's public member list (docs/adr/095). A patch
  // can be findable without being enumerable, and this is where the group
  // says so once instead of asking every member to hide themselves one at
  // a time. It only ever subtracts: a member who hid stays hidden at
  // 'everyone' (docs/adr/006), and nothing here can put them back.
  //
  // Defaulted to the closed value here as well as on the server
  // (docs/adr/2026-09-18-the-default-should-match-the-assumption.md): a
  // fallback of 'everyone' would show a patch its roster was public during
  // the moment before the node payload lands, which is the exact false
  // reassurance this whole change exists to remove.
  let publicList = $state('nobody');
  // The sibling control, over the patch's deliberation rather than its
  // roster. Two options, not three: a nomination names its subject in its
  // own title, so there is nothing coherent between open and closed.
  let publicRecord = $state('nobody');
  let hydrated = false;
  $effect(() => {
    if (node && !hydrated) {
      publicList = node.public_member_list || 'nobody';
      publicRecord = node.public_governance_record || 'nobody';
      hydrated = true;
    }
  });

  async function setPublicRecord(v) {
    const prev = publicRecord;
    publicRecord = v;
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body: { public_governance_record: v } });
      showToast({
        everyone: 'Anyone can read the proposals and decisions here, and follow them in a feed',
        nobody: 'Proposals and decisions are no longer public',
      }[v], 'success');
      patch.value.reload();
    } catch (e) {
      publicRecord = prev;
      showToast(e.message || 'Failed to save', 'error');
    }
  }

  async function setPublicList(v) {
    const prev = publicList;
    publicList = v;
    try {
      await api(`nodes/${slug}`, { method: 'PATCH', body: { public_member_list: v } });
      showToast({
        everyone: 'Anyone can see who is in this patch',
        admins: 'Only admins are listed publicly now',
        nobody: 'The member list is no longer public',
      }[v], 'success');
      patch.value.reload();
    } catch (e) {
      publicList = prev;
      showToast(e.message || 'Failed to save', 'error');
    }
  }
</script>

<section class="members-section">
  <h3 class="section-heading">Public member list</h3>
  <div class="setting-row">
    <div class="setting-info">
      <!-- Two things the control cannot show on its face, and each of
           them changes whether an admin's choice does what they think. The
           count one matters most against the "Nobody" label, which would
           otherwise read as hiding the number too (docs/adr/095). -->
      <span class="setting-desc lt-muted">
        Who a visitor sees listed. Admins and members always see everyone. The member count stays public either way.
      </span>
    </div>
    <SegmentedControl
      options={[
        { value: 'everyone', label: 'Everyone' },
        { value: 'admins', label: 'Admins only' },
        { value: 'nobody', label: 'Nobody' },
      ]}
      value={publicList}
      label="Who appears in the public member list"
      onchange={setPublicList}
    />
  </div>
</section>

<section class="members-section">
  <h3 class="section-heading">Public governance record</h3>
  <div class="setting-row">
    <div class="setting-info">
      <!-- Two sentences, matching the roster control beside it. A third
           once named charters as out of scope; cut, because the control
           sits under Members rather than Documents and the word
           "proposals" is doing that work already. -->
      <span class="setting-desc lt-muted">
        Who can read the proposals here, the discussion under them, and decisions recorded from meetings. Admins and members always can. Everyone else can also follow the proposals in a feed; copies others have already fetched stay with them if you close it later.
      </span>
    </div>
    <SegmentedControl
      options={[
        { value: 'everyone', label: 'Everyone' },
        { value: 'nobody', label: 'Members only' },
      ]}
      value={publicRecord}
      label="Who can read the governance record"
      onchange={setPublicRecord}
    />
  </div>
</section>

<style>
  /* The list control sits above the roster it governs: stacked, because the
     sentence explaining it is longer than a row can hold beside a control. */
  .setting-row {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.6rem;
  }
  .setting-info { display: flex; flex-direction: column; gap: 0.1rem; }
  .setting-desc { font-size: 0.8rem; max-width: 42rem; }

  .members-section {
    margin-bottom: 2rem;
  }

  .section-heading {
    font-size: 0.9rem;
    font-weight: 600;
    margin-bottom: 0.75rem;
    color: var(--color-text);
  }
</style>
