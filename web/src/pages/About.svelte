<script>
  /**
   * The About page (CONTEXT.md "About page", docs/adr/040): public
   * orientation at /about — what this quilt is and how a Patchwork works.
   * Orientation, not disclosure: it hands off to the Label (via LabelGist)
   * for who runs the quilt and what it costs, rather than restating it.
   *
   * Reached from the "What is Patchwork?" affordance in the global bar and
   * the intro card, so its most likely first reader is anonymous.
   *
   * The prose here ships in the binary and is the same on every quilt, so
   * it speaks for the project rather than for any one instance; the only
   * instance-authored text on the page is the description slot under "What
   * is this?" and the Label gist. Two consequences: nothing may promise
   * what a given instance does (a sweep, a review process), and nothing may
   * assert what the platform does not enforce (docs/adr/049).
   *
   * The page is an opening paragraph and a list of questions that open on
   * click. Each idea is stated once and the page that owns it is linked:
   * the lining, the Label, the governance page, the AI page, the privacy
   * policy.
   *
   * The "unclaimed" and "endorsed" questions exist because no other surface
   * carries a listing's provenance: a visitor meeting an unclaimed patch
   * cold reads the quilt as a roster of groups that opted in, and concludes
   * the quilt vouches for every tile on it. The claims are load-bearing:
   * unclaimed patches carry no lining and no members (docs/adr/039),
   * claiming adopts the lining at setup (docs/adr/030), and dissent marks
   * a patch rather than banning it (docs/adr/037).
   */
  import { navigate } from '../stores/router.svelte.js';
  import { isLoggedIn, isAuthChecked } from '../stores/auth.svelte.js';
  import {
    getInstanceName, getInstanceDescription, getInstanceIconUrl,
    getInstanceStats, isInstanceLoaded, getInviteOnly,
  } from '../stores/quilt.svelte.js';
  import QuiltCanvas from '../components/QuiltCanvas.svelte';
  import LabelGist from '../components/LabelGist.svelte';

  // The canonical project repo (README.md's clone instructions point at
  // "<this-repo>" rather than a fixed URL; the go.mod module path is the
  // closest thing to a canonical address, so that's the fallback).
  const REPO_URL = 'https://github.com/nathanswavely/patchwork';

  let instanceName = $derived(getInstanceName());
  let instanceDescription = $derived(getInstanceDescription());
  let statsLoaded = $derived(isInstanceLoaded());
  let hasPatches = $derived((getInstanceStats().node_count || 0) > 0);
  // A quilt that takes new accounts by invitation only offers sign-in, not
  // signup (docs/adr/2026-12-04-a-quilt-can-take-new-accounts-by-invitation-only.md).
  let inviteOnly = $derived(getInviteOnly());

  function goLogin(e) {
    e.preventDefault();
    navigate('/login');
  }
  function goLining(e) {
    e.preventDefault();
    navigate('/lining');
  }
  function goGovernance(e) {
    e.preventDefault();
    navigate('/governance');
  }
  function goAi(e) {
    e.preventDefault();
    navigate('/ai');
  }
  function goPrivacy(e) {
    e.preventDefault();
    navigate('/privacy');
  }
  function goLabel(e) {
    e.preventDefault();
    navigate('/label');
  }
</script>

<svelte:head>
  <title>About | {instanceName}</title>
</svelte:head>

<div class="about-page lt-fade-in">
  <!-- Hero: a live miniature of this instance's real quilt (docs/adr/040)
       — no fake imagery standing in for identity. Falls back to the
       instance's own icon when there's nothing to place yet. -->
  <div class="about-hero">
    {#if statsLoaded && hasPatches}
      <div class="hero-quilt">
        <QuiltCanvas interactive={false} showLabels={false} />
      </div>
    {:else if statsLoaded}
      <div class="hero-quilt hero-fallback">
        {#if getInstanceIconUrl()}
          <img src={getInstanceIconUrl()} alt="" width="64" height="64" />
        {:else}
          <svg width="64" height="64" viewBox="0 0 24 24" fill="none">
            <rect x="2" y="2" width="9" height="9" rx="1" stroke="currentColor" stroke-width="1.5"/>
            <rect x="13" y="2" width="9" height="9" rx="1" stroke="currentColor" stroke-width="1.5"/>
            <rect x="2" y="13" width="9" height="9" rx="1" stroke="currentColor" stroke-width="1.5"/>
            <rect x="13" y="13" width="9" height="9" rx="1" stroke="currentColor" stroke-width="1.5"/>
          </svg>
        {/if}
      </div>
    {:else}
      <div class="hero-quilt hero-loading"></div>
    {/if}
    <h1>What is {instanceName}?</h1>
  </div>

  <section class="about-section">
    <p>
      A Patchwork is a hyper-local place to find what is happening near
      you and the people making it happen, without relying on billionaire
      owned, algorithm powered social media. No ads and no monetization
      strategy. It is open source, and anyone can host one.
    </p>
    <!-- The instance's own words, and the only place on this page a quilt
         speaks for itself. Attributed rather than blended into the prose
         around it: the paragraph above is the project's claim, this is the
         instance's, and a reader should be able to tell which is which.
         Renders nothing when unset. -->
    {#if instanceDescription}
      <p class="instance-intro">This instance describes itself as:</p>
      <p class="instance-desc">{instanceDescription}</p>
    {/if}
  </section>

  <!-- Questions that open on click. One answer per question, and each
       idea is explained here once: the lining, the Label, the governance
       page and the AI page own their subjects and are linked, never
       restated. The first question is open because it is the one a cold
       reader arrives with. -->
  <section class="about-section about-faq">
    <h2>Questions</h2>

    <details class="lt-fold" open>
      <summary><h3>How am I supposed to use this?</h3></summary>
      <p>
        Look around. The quilt, the map and the events list all show the
        same groups and what they have coming up, and you need no account
        to read them. When you find a group you care about, follow it, and
        its events gather in your own personal quilt and calendar.
      </p>
    </details>

    <details class="lt-fold">
      <summary><h3>What is a patch?</h3></summary>
      <p>
        Every community, group, or entity on the quilt is a patch. It
        could be a music venue, a food bank, a local union chapter, an
        artist, a coalition, a band... you get the picture. Every patch is
        equal in its ability to use the features of the platform and to be
        found.
      </p>
      <p>
        Patches are arranged on the quilt near other patches that share
        members, followers, and events.
      </p>
    </details>

    <details class="lt-fold">
      <summary><h3>What is the difference between following and joining?</h3></summary>
      <p>
        Follow a patch to see its events in your own personal quilt.
        Anyone can follow, and it asks nothing of you.
      </p>
      <p>
        Join a patch as a member to be involved in what is not public: its
        noticeboard, its members-only events, and a vote where the patch
        holds votes. You join from the patch's own page. Some patches let
        anyone in, some approve each request, and some are by invitation.
      </p>
    </details>

    <details class="lt-fold">
      <summary><h3>What does "unclaimed" mean?</h3></summary>
      <p>
        Patches are created either by their owner or as "unclaimed" by an
        admin or a community suggestion. An unclaimed patch is a listing
        nobody from the group runs yet, so it has events to follow and no
        members to join. Its owner can claim it and verify that it is
        theirs.
      </p>
    </details>

    <details class="lt-fold">
      <summary><h3>Is everything on the quilt endorsed by it?</h3></summary>
      <p>
        No. Patch presence on this quilt does not indicate an endorsement
        by this Patchwork or the people who run it. It only means the
        person, place, or group exists and that somebody recorded it, like
        a modern phone book. Nothing reaches your personal quilt except
        the patches you choose to follow, and anything that has no
        business being here at all can be reported to the admins.
      </p>
    </details>

    <details class="lt-fold">
      <summary><h3>Why would a patch need governance?</h3></summary>
      <p>
        Most never will. A band just runs itself. A larger group can elect
        leaders, vote on policies, and keep its charters where every
        member can read what was decided and how.
        <a href="/governance" onclick={goGovernance}>How governance works</a>
        has the rest.
      </p>
    </details>

    <details class="lt-fold">
      <summary><h3>What rules does everyone agree to?</h3></summary>
      <p>
        <a href="/lining" onclick={goLining}>The lining</a>. It is the
        baseline commitment Patchwork expects, and every patch adopts it
        when it is created or claimed. A patch that changes its copy is
        not banned, but the change is public and the patch is marked.
      </p>
      <p>
        Patchwork was designed to be a community building tool, and it has
        intentional biases towards the values held by its contributors.
        Neighbors with differing values are welcome to use the tools, but
        the admins will enforce the rules or remove people and patches if
        a significant breach occurs.
      </p>
    </details>

    <details class="lt-fold">
      <summary><h3>What about ads, my data, and AI?</h3></summary>
      <p>
        No ads, and no data collection beyond what the platform needs to
        function. No algorithm decides what you should see. The
        <a href="/privacy" onclick={goPrivacy}>privacy policy</a> lists
        what is kept, and
        <a href="/ai" onclick={goAi}>Patchwork and AI</a> says where AI is
        used here and how posts made with it are labelled.
      </p>
    </details>

    <details class="lt-fold">
      <summary><h3>Who runs this, and what if I don't like how?</h3></summary>
      <p>
        Community members run it.
        <a href="/label" onclick={goLabel}>The Label</a> says who they are
        and what it costs to keep going.
      </p>
      <p>
        Leaving is made intentionally easy. If this place is not for you,
        but you like some of it, take it with you and start another quilt.
      </p>
    </details>
  </section>

  <LabelGist />

  {#if isAuthChecked() && !isLoggedIn()}
    <section class="about-join">
      {#if inviteOnly}
        <p class="lt-muted">New accounts on {instanceName} are by invitation.</p>
        <a href="/login" class="lt-btn lt-btn-secondary" onclick={goLogin}>Sign in</a>
      {:else}
        <a href="/login" class="lt-btn lt-btn-primary" onclick={goLogin}>Join {instanceName}</a>
      {/if}
    </section>
  {/if}

  <footer class="about-footer">
    <a href={REPO_URL} target="_blank" rel="noopener">
      Patchwork is open source. Start your own quilt &rarr;
    </a>
  </footer>
</div>

<style>
  .about-page {
    max-width: var(--pw-measure);
    margin: 0 auto;
    padding: 32px 0 64px;
  }

  .about-hero {
    text-align: center;
    margin-bottom: 32px;
  }

  .hero-quilt {
    position: relative;
    height: 200px;
    border-radius: var(--radius);
    overflow: hidden;
    background: var(--color-bg);
    margin-bottom: 16px;
  }

  .hero-fallback,
  .hero-loading {
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--color-primary);
  }

  .hero-fallback img {
    object-fit: cover;
  }

  .about-hero h1 {
    margin: 0;
    font-size: 1.5rem;
  }

  .about-section {
    margin-bottom: 28px;
  }

  .about-section h2 {
    font-size: 1.05rem;
    margin: 0 0 10px;
  }

  .about-section p {
    margin: 0 0 10px;
    line-height: 1.6;
  }

  .about-section ul {
    margin: 0;
    padding-left: 1.25rem;
    line-height: 1.6;
  }

  .about-section li {
    margin-bottom: 8px;
  }

  .about-section a {
    color: var(--color-primary);
  }

  /* One ruled row per question. The question is an h3 at body size, so the
     list reads as questions and not as a column of headings. */
  .about-faq details {
    border-bottom: 1px solid var(--color-border);
  }

  .about-faq details:first-of-type {
    border-top: 1px solid var(--color-border);
  }

  .about-faq summary h3 {
    font-size: 1rem;
    font-weight: 600;
  }

  .about-faq details p:last-child {
    margin-bottom: 14px;
  }

  /* The instance speaking in its own voice, marked as a quotation so it
     never reads as more of the project's prose. Both selectors carry the
     section class so they outrank `.about-section p`'s margins rather than
     fighting them with !important. */
  .about-section .instance-intro {
    margin-bottom: 6px;
    color: var(--color-text-muted);
  }

  .about-section .instance-desc {
    margin: 0;
    padding-left: 12px;
    border-left: 3px solid var(--color-border);
    line-height: 1.6;
  }

  .about-join {
    margin: 28px 0;
    text-align: center;
  }

  .about-footer {
    margin-top: 40px;
    padding-top: 16px;
    border-top: 1px solid var(--color-border);
    font-size: 0.85rem;
    text-align: center;
  }

  .about-footer a {
    color: var(--color-text-muted);
  }
</style>
