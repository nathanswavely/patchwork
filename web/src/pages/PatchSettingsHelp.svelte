<script>
  // Patch Settings, Help. The section is the component; this page hands it
  // the patch the settings shell is open on, and the help type the address
  // names when it is one's own page (/settings/help/:kind).
  import { getContext } from 'svelte';
  import { getParams } from '../stores/router.svelte.js';
  import HelpSettings from '../components/HelpSettings.svelte';

  const patch = getContext('patch');
  let slug = $derived(patch.value.slug);
  let kindId = $derived(getParams().kind || '');
</script>

<HelpSettings {slug} {kindId} />
