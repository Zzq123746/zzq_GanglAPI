<template><div class="site-markdown markdown-body" v-html="html"></div></template>

<script setup lang="ts">
import { computed } from 'vue'
import { renderSiteMarkdown } from '@/utils/siteContent'
import '@/styles/announcement-markdown.css'
const props = defineProps<{ content: string }>()
const html = computed(() => renderSiteMarkdown(props.content))
</script>

<style scoped>
.site-markdown { min-width: 0; overflow-wrap: anywhere; }
.site-markdown :deep(> :first-child) { margin-top: 0; }
.site-markdown :deep(> :last-child) { margin-bottom: 0; }
.site-markdown :deep(.site-table-scroll) { max-width: 100%; overflow-x: auto; margin-bottom: 20px; }
.site-markdown :deep(table) { width: 100%; min-width: 450px; margin-bottom: 0; }
.site-markdown :deep(pre) { max-width: 100%; white-space: pre; }
.site-markdown :deep(pre code) { background: transparent; padding: 0; border-radius: 0; color: inherit; }
/* Document headings use spacing for separation. */
.site-markdown :deep(:is(h1, h2, h3, h4, h5, h6)) { border-bottom: 0; padding-bottom: 0; }
.site-markdown :deep(mark) { color: inherit; background: transparent; }
.site-markdown :deep(:is(.highlight-gray)) { color: var(--doc-gray); }
.site-markdown :deep(:is(.highlight-gray_background)) { background-color: color-mix(in srgb, var(--doc-gray) 20%, transparent); }
.site-markdown :deep(:is(.highlight-brown)) { color: var(--doc-brown); }
.site-markdown :deep(:is(.highlight-brown_background)) { background-color: color-mix(in srgb, var(--doc-brown) 20%, transparent); }
.site-markdown :deep(:is(.highlight-orange)) { color: var(--doc-orange); }
.site-markdown :deep(:is(.highlight-orange_background)) { background-color: color-mix(in srgb, var(--doc-orange) 20%, transparent); }
.site-markdown :deep(:is(.highlight-yellow)) { color: var(--doc-yellow); }
.site-markdown :deep(:is(.highlight-yellow_background)) { background-color: color-mix(in srgb, var(--doc-yellow) 20%, transparent); }
.site-markdown :deep(:is(.highlight-green, .highlight-teal)) { color: var(--doc-green); }
.site-markdown :deep(:is(.highlight-green_background, .highlight-teal_background)) { background-color: color-mix(in srgb, var(--doc-green) 20%, transparent); }
.site-markdown :deep(:is(.highlight-blue)) { color: var(--doc-blue); }
.site-markdown :deep(:is(.highlight-blue_background)) { background-color: color-mix(in srgb, var(--doc-blue) 20%, transparent); }
.site-markdown :deep(:is(.highlight-purple)) { color: var(--doc-purple); }
.site-markdown :deep(:is(.highlight-purple_background)) { background-color: color-mix(in srgb, var(--doc-purple) 20%, transparent); }
.site-markdown :deep(:is(.highlight-pink)) { color: var(--doc-pink); }
.site-markdown :deep(:is(.highlight-pink_background)) { background-color: color-mix(in srgb, var(--doc-pink) 20%, transparent); }
.site-markdown :deep(:is(.highlight-red)) { color: var(--doc-red); }
.site-markdown :deep(:is(.highlight-red_background)) { background-color: color-mix(in srgb, var(--doc-red) 20%, transparent); }
.site-markdown {
  --doc-gray: #62676f;
  --doc-brown: #845637;
  --doc-orange: #a14a08;
  --doc-yellow: #806000;
  --doc-green: #20704f;
  --doc-blue: #235fa0;
  --doc-purple: #7445a0;
  --doc-pink: #9a3875;
  --doc-red: #b33532;
}
.dark .site-markdown {
  --doc-gray: #aeb4bf;
  --doc-brown: #d7a57d;
  --doc-orange: #ffae76;
  --doc-yellow: #ebc766;
  --doc-green: #82d2ab;
  --doc-blue: #91c2ff;
  --doc-purple: #c5a1eb;
  --doc-pink: #ec9ec8;
  --doc-red: #ff918a;
}
.site-markdown :deep([class^="highlight-"] :where(strong, em, a):not([class])) { color: inherit; }
</style>
