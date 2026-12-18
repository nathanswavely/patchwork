<script>
  // Patch Settings, Help. The section is the component; this page hands it
  // the patch the settings shell is open on.
  import { getContext } from 'svelte';
  import HelpSettings from '../components/HelpSettings.svelte';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
</script>

<!-- Keyed on the patch: going straight from one patch's Help settings to
     another's starts the section again, so no draft made for the first can
     be saved onto the second. -->
{#key slug}
  <HelpSettings {slug} />
{/key}
