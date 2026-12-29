<template>
  <AppLayout>
    <div class="min-w-0 pb-10 text-gray-900 dark:text-gray-100">
      <div v-if="!rows.length" class="grid min-h-64 place-items-center text-sm text-gray-500" role="status">
        <button v-if="failed" class="underline" @click="load">
          {{ t('nav.qualityError') }} · {{ t('common.listLoad.retry') }}
        </button>
        <span v-else>{{ t(loading ? 'common.loading' : 'nav.qualityEmpty') }}</span>
      </div>
      <section v-for="row in rows" :key="row.Works[0].ID" class="mb-9 min-w-0">
        <header class="mb-5 flex items-center gap-3.5">
          <span
            class="grid h-14 w-14 place-items-center rounded-[18px] border border-gray-200 bg-gray-100 dark:border-dark-600 dark:bg-dark-700"
          >
            <PlatformIcon platform="openai" size="lg" class="scale-[1.35]" />
          </span>
          <div class="min-w-0">
            <h2 class="break-words font-mono text-xl font-semibold tracking-tight">{{ row.Name }}</h2>
            <p class="mt-1 text-sm text-gray-600 dark:text-gray-400">OpenAI · {{ t('nav.qualityNewest') }}</p>
          </div>
        </header>
        <div class="strip flex snap-x gap-5 overflow-x-auto pb-5" tabindex="0" :aria-label="row.Name">
          <article
            v-for="work in row.Works"
            :key="work.ID"
            class="work shrink-0 snap-start overflow-hidden rounded-[20px] border border-gray-200 bg-white dark:border-dark-600 dark:bg-dark-800"
          >
            <QualityVideo :key="work.NativePlayback ? 'native' : 'legacy'" :id="work.ID" />
            <div class="px-5 py-4">
              <div class="flex items-center justify-between gap-2">
                <strong class="truncate font-mono text-base font-normal">{{ row.Name }}</strong>
                <span
                  class="shrink-0 rounded-full border border-gray-200 bg-gray-100 px-2.5 py-1 text-xs text-gray-600 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-300"
                  >{{ t('nav.qualityDone') }}</span
                >
              </div>
              <time
                :datetime="work.Created"
                class="mt-3 block text-sm tabular-nums text-gray-600 dark:text-gray-400"
                >{{ qualityTime(work.Created) }}</time
              >
            </div>
          </article>
        </div>
      </section>
    </div>
  </AppLayout>
</template>
<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useAppStore } from '@/stores/app'
import { useI18n } from 'vue-i18n'
import apiClient from '@/api/client'
import { qualityTime, type QualityRow } from '@/api/quality'
import AppLayout from '@/components/layout/AppLayout.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import QualityVideo from '@/components/common/QualityVideo.vue'

const { t } = useI18n()
const router = useRouter()
const appStore = useAppStore()
const rows = ref<QualityRow[]>([])
const failed = ref(false)
const loading = ref(true)
let timer: number
let closed = false
function leaveGallery() {
  if (closed) return
  closed = true
  rows.value = []
  void router.replace('/dashboard')
}
watch(
  () => appStore.cachedPublicSettings?.quality_gallery_enabled,
  (enabled) => {
    if (enabled === false) leaveGallery()
  }
)
async function load() {
  if (closed || document.hidden) return
  try {
    const { data } = await apiClient.get<QualityRow[]>('/quality')
    if (closed) return
    rows.value = data
    failed.value = false
  } catch (error) {
    if (closed) return
    if ((error as { status?: number })?.status === 404) {
      leaveGallery()
      void appStore.fetchPublicSettings(true)
      return
    }
    failed.value = true
  } finally {
    loading.value = false
  }
}
onMounted(() => {
  void load()
  timer = window.setInterval(load, 60000)
  document.addEventListener('visibilitychange', load)
})
onUnmounted(() => {
  closed = true
  window.clearInterval(timer)
  document.removeEventListener('visibilitychange', load)
})
</script>
<style scoped>
.strip {
  scrollbar-color: #969696 transparent;
  overscroll-behavior-x: contain;
}
.work {
  width: min(88%, clamp(328px, 27vw, 424px));
  box-shadow: 0 7px 19px rgb(0 0 0 / 0.045);
}
</style>
