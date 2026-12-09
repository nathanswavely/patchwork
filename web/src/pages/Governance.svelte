<script>
  /**
   * The governance page (CONTEXT.md "Governance page", docs/adr/068): the
   * public explanation of how a patch decides things, reached from About's
   * "How does it work?" section.
   *
   * The second and last explaining surface admitted by docs/adr/068, which
   * amends docs/adr/040's "single standing prose surface". It exists
   * because governance is permission-gated — canSeeGovernance hides every
   * governance surface from non-members — so ADR 040's UI-carries-training
   * mechanism cannot reach the reader who is deciding whether to join.
   *
   * Project-owned and fixed, the lining's model (docs/adr/037) rather than
   * the legal documents' (docs/adr/028): a description of what the
   * software does is the project's claim, and an instance that could edit
   * it could narrate behavior it does not control (docs/adr/049).
   *
   * The spine is the three axes a patch configures — who decides, how a
   * decision is made, who leads — never a tour of features. Each axis is
   * folded: a visitor deciding whether to join needs the standfirst, and
   * the mechanics are one click down. The reasons for the mechanics live in
   * the ADRs, not on the page. Feature tours
   * grow a section per release; axes are enumerated in code, which is what
   * lets governance-page.test.js pin this prose to them. Every value in
   * DECISION_OPTIONS (StructuredRulesEditor.svelte) and in the leadership
   * models map (GovernanceOverview.svelte) must be named here or that test
   * fails. Patch governance only: the quilt's own accountability lives on
   * the Label.
   */
  import { navigate } from '../stores/router.svelte.js';
  import { getInstanceName } from '../stores/quilt.svelte.js';

  let instanceName = $derived(getInstanceName());

  function go(path) {
    return (e) => { e.preventDefault(); navigate(path); };
  }
</script>

<svelte:head>
  <title>How governance works | {instanceName}</title>
</svelte:head>

<div class="governance-page lt-fade-in">
  <header class="gov-header">
    <h1>How governance works</h1>
    <p class="gov-standfirst">
      Every patch runs itself. A band never has to think about any of
      this, and a coalition of forty people can hold real votes with a
      real record. Either way, the members can read what was decided.
    </p>
  </header>

  <section class="gov-section">
    <p>
      A patch makes three choices: who gets a say, how a decision is made,
      and who leads. Open any of them for the detail.
    </p>

    <details class="lt-fold">
      <summary><h2>Who gets a say</h2></summary>
      <p>
        A patch's admins and members. A patch can ask that someone has
        been a member for a while first.
      </p>
      <p>
        Followers have no vote. A patch can let them read its proposals
        and comment on them.
      </p>
    </details>

    <details class="lt-fold">
      <summary><h2>How a decision gets made</h2></summary>
      <p>
        <strong>An admin decides.</strong> The change is made at once and
        goes into the patch's history, where members can see it. Most
        small patches work this way.
      </p>
      <p>
        <strong>The patch votes.</strong> A proposal opens for voting
        when it is raised, with discussion alongside. What carries it
        is the patch's own setting: a majority, a two-thirds
        supermajority, or full consensus. A vote finishes under the rules
        it started with, even if the patch changes its rules meanwhile.
      </p>
      <p>
        <strong>The decision happens elsewhere.</strong> Some
        communities decide at a meeting. A patch can say so, and then
        record what was decided as an attestation. Patchwork cannot check
        that record. It shows who entered it, in public, and a mistake is
        corrected by a later record, never by editing.
      </p>
    </details>

    <details class="lt-fold">
      <summary><h2>Who leads</h2></summary>
      <p>
        Admins run a patch. How someone becomes one is up to the patch.
      </p>
      <p>
        <strong>A maintainer</strong> keeps the patch and names their own
        successor.
      </p>
      <p>
        <strong>Meritocratic</strong> patches work the way open source
        projects do: admins nominate an active member, and the members
        confirm.
      </p>
      <p>
        <strong>Elected</strong> patches have seats with terms and hold
        elections on a calendar. Members approve as many candidates as
        they like, and the most approved take the seats. A term running
        out never removes anyone: the holder serves until a successor is
        elected.
      </p>
    </details>
  </section>

  <section class="gov-section">
    <p>
      Every patch begins by adopting
      <a href="/lining" onclick={go('/lining')}>the lining</a>. It can
      write its own charters on top. Charters are the community's own
      words, and they can promise things no software enforces. This page
      only describes what Patchwork itself does.
    </p>
    <p class="gov-aside">
      This is about how the patches here govern themselves. For who runs
      this quilt and what it costs to keep on, read
      <a href="/label" onclick={go('/label')}>the Label</a>.
    </p>
  </section>
</div>

<style>
  .governance-page {
    max-width: var(--pw-measure);
    margin: 0 auto;
    padding: 32px 0 64px;
  }

  .gov-header {
    margin-bottom: 32px;
  }

  .gov-header h1 {
    margin: 0 0 12px;
    font-size: 1.5rem;
  }

  .gov-standfirst {
    margin: 0;
    line-height: 1.6;
    color: var(--color-text-muted);
  }

  .gov-section {
    margin-bottom: 28px;
  }

  .gov-section h2 {
    font-size: 1.05rem;
    margin: 0 0 10px;
  }

  .gov-section summary h2 {
    margin: 0;
  }

  .gov-section details {
    border-bottom: 1px solid var(--color-border);
  }

  .gov-section details:first-of-type {
    border-top: 1px solid var(--color-border);
  }

  .gov-section details p:last-child {
    margin-bottom: 14px;
  }

  .gov-section p {
    margin: 0 0 10px;
    line-height: 1.6;
  }

  .gov-section a {
    color: var(--color-primary);
  }

  .gov-aside {
    margin-top: 16px;
    padding-top: 12px;
    border-top: 1px solid var(--color-border);
    font-size: 0.9rem;
    color: var(--color-text-muted);
  }
</style>
