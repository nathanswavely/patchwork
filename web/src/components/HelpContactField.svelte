<script>
  // The "how to reach you" line of Lend a hand, wherever a person gives one
  // (docs/adr/2026-12-27-a-volunteer-says-how-to-reach-them.md): free text,
  // and once it reads as a phone number, whether they take a call or a text.
  // `email` is the signed-in person's own address, offered as a fill-in that
  // shows the address before it is used.
  import { MAX_CONTACT, looksLikePhone } from '../lib/helpContact.js';

  let {
    label = '',
    value = $bindable(''),
    call = $bindable(false),
    text = $bindable(false),
    email = '',
    hint = '',
    disabled = false,
  } = $props();

  let phone = $derived(looksLikePhone(value));
  let offerEmail = $derived(!!email && String(value || '').trim() !== email);

  function useEmail() {
    value = email;
  }
</script>

<div class="contact">
  <label class="lt-label">
    {label}
    <input type="text" class="lt-field" maxlength={MAX_CONTACT} placeholder="Phone or email" {disabled} bind:value />
  </label>
  {#if phone}
    <div class="ways">
      <label class="lt-check">
        <input type="checkbox" {disabled} bind:checked={call} />
        <span>Call me</span>
      </label>
      <label class="lt-check">
        <input type="checkbox" {disabled} bind:checked={text} />
        <span>Text me</span>
      </label>
    </div>
  {/if}
  {#if offerEmail}
    <button type="button" class="lt-btn lt-btn-link use-email" {disabled} onclick={useEmail}>
      Use my account email, {email}
    </button>
  {/if}
  {#if hint}<p class="lt-hint">{hint}</p>{/if}
</div>

<style>
  .contact {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }

  .ways {
    display: flex;
    flex-wrap: wrap;
    gap: 0 1.25rem;
  }

  .use-email {
    align-self: flex-start;
    text-align: left;
    overflow-wrap: anywhere;
  }
</style>
