<script>
  import { navigate } from '../stores/router.svelte.js';
  import { showToast } from '../stores/toast.svelte.js';

  let { slug, node, currentVisibility, isPatchAdmin, onSaveField } = $props();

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
  let savingVisibility = $state(false);

  async function saveVisibility(value) {
    if (value === currentVisibility) return;
    savingVisibility = true;
    try {
      await onSaveField('visibility', value);
    } catch (e) {
      showToast(e.message || 'Failed to save visibility', 'error');
    } finally {
      savingVisibility = false;
    }
  }
</script>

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

<style>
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
</style>
