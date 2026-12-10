<script>
  // One person named as a participant in a patch: the author of a comment, a
  // notice, a reply or a proposal, a voter, a candidate, a seat's holder.
  //
  // A name set for one patch is presentation and never a second identity
  // (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md), so
  // the name is always a link to the profile, and where the person goes by a
  // name of this patch's the handle sits beside it, as the two member lists
  // show it. A deleted account has no username: there is nowhere to point,
  // so the name is plain text.
  //
  // `plain` is for a name drawn inside something that is already a link (a
  // proposal's card in the list): a link within a link is not valid, and a
  // click would go two places. The handle still sits beside a patch name,
  // and the page the card opens carries the link.
  import { navigate } from '../stores/router.svelte.js';

  let { name = '', username = '', patchName = '', fallback = '', plain = false } = $props();

  let shown = $derived(name || username || fallback);
</script>

{#if username}{#if plain}{shown}{:else}<a
    class="person-name-link"
    href="/users/{username}"
    onclick={(e) => { e.preventDefault(); navigate(`/users/${username}`); }}
  >{shown}</a>{/if}{#if patchName}{' '}<span class="lt-muted person-name-handle">@{username}</span>{/if}{:else}{shown}{/if}

<style>
  .person-name-link {
    color: inherit;
    font-weight: inherit;
    text-decoration: none;
  }
  .person-name-link:hover,
  .person-name-link:focus-visible {
    text-decoration: underline;
  }
  .person-name-handle {
    font-weight: 400;
    font-size: 0.9em;
  }
</style>
