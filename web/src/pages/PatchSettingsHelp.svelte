<script>
  // Patch Settings, Help. The section is the component; this page hands it
  // the patch the settings shell is open on.
  import { getContext } from 'svelte';
  import HelpSettings from '../components/HelpSettings.svelte';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
</script>

<HelpSettings {slug} />
