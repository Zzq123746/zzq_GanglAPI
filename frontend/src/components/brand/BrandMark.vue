<template>
  <img v-if="customLogo" :src="customLogo" class="brand-mark" alt="" />
  <span v-else class="brand-mark brand-mark-default" aria-hidden="true"></span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { sanitizeUrl } from '@/utils/url'

const props = defineProps<{ src?: string }>()
const customLogo = computed(() => {
  const url = sanitizeUrl(props.src || '', { allowRelative: true, allowDataUrl: true })
  if (!url) return ''
  try {
    const parsed = new URL(url, window.location.origin)
    const isDefault = parsed.origin === window.location.origin
      && /^\/(?:logo(?:-home)?|brand-mark)\.svg$/.test(parsed.pathname)
    return isDefault ? '' : url
  } catch {
    return url
  }
})
</script>

<style scoped>
.brand-mark { display: inline-block; width: var(--brand-mark-size, 32px); height: var(--brand-mark-size, 32px); flex-shrink: 0; object-fit: contain; vertical-align: middle; }
.brand-mark-default {
  background: linear-gradient(145deg, var(--brand-start), var(--brand-mid) 48%, var(--brand-end));
  -webkit-mask: url('/brand-mark.svg') center / contain no-repeat;
  mask: url('/brand-mark.svg') center / contain no-repeat;
}
</style>
