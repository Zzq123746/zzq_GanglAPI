<template>
  <div ref="box" class="relative aspect-[3/2] w-full overflow-hidden bg-gray-100 dark:bg-dark-800">
    <video
      ref="video"
      :poster="poster"
      :src="src"
      class="h-full w-full object-contain"
      muted
      playsinline
      loop
      :controls="admin"
      disablepictureinpicture
      disableremoteplayback
      preload="none"
      @error="mediaError"
    />
    <div v-if="failed" class="absolute inset-0 grid place-items-center text-sm text-gray-500">
      {{ t('nav.qualityError') }}
    </div>
  </div>
</template>
<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { qualityMedia } from '@/api/quality'

const props = defineProps<{ id: number; admin?: boolean; templateVideo?: boolean }>()
const { t } = useI18n()
const box = ref<HTMLElement>()
const video = ref<HTMLVideoElement>()
const src = ref<string>()
const poster = ref<string>()
const failed = ref(false)
let visible = false
let loading = false
let observer: IntersectionObserver | undefined
const abort = new AbortController()
function mediaError() {
  if (src.value) failed.value = true
}
function play() {
  if (visible && !document.hidden && src.value && video.value) {
    video.value.muted = true
    void video.value.play().catch(() => {})
  }
}
async function sync() {
  if (!visible || document.hidden) {
    video.value?.pause()
    return
  }
  if (src.value) {
    play()
    return
  }
  if (loading || failed.value) return
  loading = true
  try {
    if (!props.templateVideo && !poster.value)
      poster.value = await qualityMedia(props.id, 'poster', !!props.admin, abort.signal)
    if (!visible || document.hidden || abort.signal.aborted) return
    src.value = await qualityMedia(
      props.id,
      props.templateVideo ? 'template' : 'video',
      !!props.admin,
      abort.signal
    )
    await nextTick()
    play()
  } catch {
    failed.value = !abort.signal.aborted
  } finally {
    loading = false
  }
}
onMounted(() => {
  observer = new IntersectionObserver(([entry]) => {
    visible = entry.isIntersecting
    void sync()
  })
  if (box.value) observer.observe(box.value)
  document.addEventListener('visibilitychange', sync)
})
onUnmounted(() => {
  abort.abort()
  observer?.disconnect()
  document.removeEventListener('visibilitychange', sync)
  for (const url of [src.value, poster.value]) if (url) URL.revokeObjectURL(url)
})
</script>
