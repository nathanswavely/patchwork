<script>
  import { marked } from 'marked';
  import DOMPurify from 'dompurify';

  import { linkMentionsInHtml } from '../lib/mentions.js';

  // `mentions` is the array the API sends beside a notice, reply or comment
  // body: the people that body really links. Without it "@name" is text.
  let { content = '', mentions = [] } = $props();

  marked.setOptions({ breaks: true, gfm: true });

  let html = $derived(
    content ? linkMentionsInHtml(DOMPurify.sanitize(marked.parse(content)), mentions) : '',
  );
</script>

<!-- Governance prose (the charter, proposal bodies, legal documents) at
     full body size, read at length at a proper measure (docs/adr/038).
     Liquid Textile's .lt-prose was lifted from the rules this used to
     carry; its rules sit at zero specificity, so a surface that tightens
     its own paragraphs (a comment, a preview pane) still wins. -->
<div class="lt-prose">
  {@html html}
</div>

<style>
  .lt-prose :global(a.mention) {
    font-weight: 600;
    text-decoration: none;
    padding: 0 0.15em;
    border-radius: 0.25em;
    background: color-mix(in srgb, var(--color-primary) 14%, transparent);
  }

  .lt-prose :global(a.mention:hover) {
    text-decoration: underline;
  }
</style>
