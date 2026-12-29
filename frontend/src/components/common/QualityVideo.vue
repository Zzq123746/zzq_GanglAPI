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
    <button
      v-if="failed"
      type="button"
      class="absolute inset-0 grid place-items-center bg-black/55 text-sm text-white"
      @click="retry"
    >
      {{ t('nav.qualityError') }} · {{ t('common.listLoad.retry') }}
    </button>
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
function retry() {
  failed.value = false
  if (video.value?.error && src.value) {
    URL.revokeObjectURL(src.value)
    src.value = undefined
  }
  void sync()
}
function play() {
  if (visible && !document.hidden && src.value && video.value) {
    const player = video.value
    player.muted = true
    void player.play().then(() => {
      failed.value = false
    }).catch((error) => {
      if (error?.name !== 'AbortError' && visible && !document.hidden && !abort.signal.aborted)
        failed.value = true
    })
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
    if (!props.templateVideo && !poster.value) {
      // A missing thumbnail must not prevent loading a valid recording.
      const thumbnail = await qualityMedia(props.id, 'poster', !!props.admin, abort.signal).catch(() => undefined)
      if (abort.signal.aborted) {
        if (thumbnail) URL.revokeObjectURL(thumbnail)
        return
      }
      poster.value = thumbnail
    }
    if (!visible || document.hidden || abort.signal.aborted) return
    const url = await qualityMedia(
      props.id,
      props.templateVideo ? 'template' : 'video',
      !!props.admin,
      abort.signal
    )
    if (abort.signal.aborted) {
      URL.revokeObjectURL(url)
      return
    }
    src.value = url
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
