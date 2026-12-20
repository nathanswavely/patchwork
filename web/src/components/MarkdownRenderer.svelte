<script>
  import { marked } from 'marked';
  import DOMPurify from 'dompurify';

  import { linkMentionsInHtml, markUnnamed } from '../lib/mentions.js';

  // `mentions` is the array the API sends beside a notice, reply or comment
  // body: the people that body really links. Without it "@name" is text.
  // `unnamed` is the `unnamed_mentions` array beside the same body: where a
  // mention names nobody to this reader. It is drawn as a mention with no
  // link, and found by its place, never by its words.
  let { content = '', mentions = [], unnamed = [] } = $props();

  marked.setOptions({ breaks: true, gfm: true });

  let html = $derived.by(() => {
    if (!content) return '';
    const marks = markUnnamed(content, unnamed);
    return linkMentionsInHtml(DOMPurify.sanitize(marked.parse(marks.text)), mentions, marks.labels);
  });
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
  .lt-prose :global(.mention) {
    font-weight: 600;
    text-decoration: none;
    padding: 0 0.15em;
    border-radius: 0.25em;
    background: color-mix(in srgb, var(--color-primary) 14%, transparent);
  }

  /* Somebody was mentioned and the reader is not told who: the same chip,
     without the colour that says "a person you can open". */
  .lt-prose :global(.mention-unnamed) {
    color: var(--color-text-muted);
    background: color-mix(in srgb, var(--color-text-muted) 16%, transparent);
  }

  .lt-prose :global(a.mention:hover) {
    text-decoration: underline;
  }
</style>
