<script>
  import { api } from '../lib/api.js';
  import MarkdownRenderer from './MarkdownRenderer.svelte';

  // The fourth step of PatchForm: governance template, membership policy and
  // the lining. State the form submits is bound; the rest lives here.
  let {
    template = $bindable(),
    membershipPolicy = $bindable(),
    policyAnswered = $bindable(),
    policySeeded,
    submitting,
    onPreview,
  } = $props();

  const membershipPolicies = [
    { id: 'invite_only', name: 'Invite only', desc: 'Only people an admin invites can join.' },
    { id: 'approval_required', name: 'Approval required', desc: 'Anyone can ask to join; an admin approves each request.' },
    { id: 'open', name: 'Open', desc: 'Anyone can join without approval.' },
  ];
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
</script>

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
            <button type="button" class="preview-link" onclick={(e) => { e.preventDefault(); e.stopPropagation(); onPreview(t.id); }}>Preview</button>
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

<style>
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    flex: 1;
  }

  .field-hint {
    margin-bottom: 0.5rem;
  }

  /* The policy and template cards sit inside a field and took its label's
     type through .field label; they keep it. */
  .policy-card,
  .template-card {
    font-size: 0.85rem;
    font-weight: 500;
    color: var(--color-text-muted);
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
</style>
