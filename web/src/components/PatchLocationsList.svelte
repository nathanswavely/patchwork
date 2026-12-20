<script>
  // Every location a patch has written down, in the order it keeps them,
  // none of them the main one
  // (docs/adr/2026-12-12-no-location-is-the-main-one.md). One that has only
  // a marker has nothing to read and is left to the map.
  let { locations = [] } = $props();
</script>

{#if locations.length > 0}
  <ul class="about-locations">
    {#each locations as location}
      <li class="about-address lt-muted">
        {#if location.label}<span class="about-location-name">{location.label}</span>{' '}{/if}{location.address}
      </li>
    {/each}
  </ul>
{/if}

<style>
  .about-locations {
    list-style: none;
    padding: 0;
    margin: 0.5rem 0 0;
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
  }

  .about-address {
    font-size: 0.85rem;
    overflow-wrap: anywhere;
  }

  .about-location-name {
    font-weight: 600;
    color: var(--color-text);
  }
</style>
