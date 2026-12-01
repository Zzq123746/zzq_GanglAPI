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
</style>
