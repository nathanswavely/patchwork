<!-- The quilt's own nav icon: a pinwheel block, drawn on Phosphor's grid in
     its duotone weight (256 box, 16 stroke, round joins, 20% tint) so it
     sits beside the set's icons. Phosphor has no quilt, and its four
     squares did not look like one. -->
<script>
  let { size = 22 } = $props();
</script>

<svg
  xmlns="http://www.w3.org/2000/svg"
  width={size}
  height={size}
  viewBox="0 0 256 256"
  fill="currentColor"
  aria-hidden="true"
>
  <path d="M40,40H128V128ZM216,40V128H128ZM216,216H128V128ZM40,216V128H128Z" opacity="0.2" />
  <g fill="none" stroke="currentColor" stroke-width="16" stroke-linecap="round" stroke-linejoin="round">
    <rect x="40" y="40" width="176" height="176" rx="8" />
    <path d="M128,40V216M40,128H216M40,40L216,216M216,40L40,216" />
  </g>
</svg>
