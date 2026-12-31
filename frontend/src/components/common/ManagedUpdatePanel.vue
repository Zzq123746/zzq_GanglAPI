<template>
  <div class="space-y-3">
    <dl class="space-y-2.5 text-sm text-gray-500 dark:text-dark-300">
      <div v-for="row in versions" :key="row.label" class="flex items-baseline justify-between gap-2">
        <dt>{{ t(row.label) }}</dt>
        <dd class="font-semibold tabular-nums text-gray-900 dark:text-white">{{ row.value || '—' }}</dd>
      </div>
    </dl>
    <p v-if="status?.resource_alert" role="alert" class="rounded-lg border border-amber-300 bg-amber-50 p-3 text-sm leading-5 text-amber-900 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200">
      {{ status.resource_alert }}
      <a class="block font-medium underline" href="/admin/vps">{{ t('nav.vpsResources') }}</a>
    </p>
    <section v-if="sync" class="rounded-lg border border-gray-200 bg-gray-50 p-3 text-xs dark:border-dark-600 dark:bg-dark-900/60">
      <div class="flex items-center justify-between gap-2">
        <strong :role="attention ? 'alert' : 'status'" class="flex items-center gap-1.5 text-sm"
          :class="attention ? 'text-amber-800 dark:text-amber-300' : 'text-primary-700 dark:text-primary-300'">
          <span class="h-2 w-2 shrink-0 rounded-full bg-current"></span>
          {{ t('version.sync.' + sync.phase) }}
        </strong>
        <a :href="runURL" class="shrink-0 text-gray-600 underline underline-offset-2 dark:text-dark-300" target="_blank" rel="noopener noreferrer">{{ t('version.details') }} ↗</a>
      </div>
      <ol v-if="step >= 0" class="mt-3 grid grid-cols-4 gap-1 text-center">
        <li v-for="(item, index) in steps" :key="item" :aria-current="index === step ? 'step' : undefined"
          :class="index <= step ? 'font-medium text-primary-700 dark:text-primary-300' : 'text-gray-500 dark:text-dark-400'">
          <span class="mb-1.5 block h-1 rounded-full" :class="index < step ? 'bg-primary-500' : index === step ? 'bg-primary-400 motion-safe:animate-pulse' : 'bg-gray-200 dark:bg-dark-600'"></span>
          {{ t('version.steps.' + item) }}
        </li>
      </ol>
      <div class="mt-3 space-y-1 text-gray-500 dark:text-dark-300">
        <p class="flex justify-between gap-2">{{ t('version.cloudAt') }} <time>{{ formatTime(sync.cloud_at) }}</time></p>
        <p class="flex justify-between gap-2">{{ t('version.checkedAt') }} <time>{{ formatTime(sync.checked_at) }}</time></p>
        <p v-if="status?.watchdog" :class="{ 'text-amber-800 dark:text-amber-300': status.watchdog === 'failed' }">{{ t('version.watchdog.' + status.watchdog) }}</p>
      </div>
    </section>
    <p v-if="info?.has_update && !busy" class="text-xs leading-5 text-gray-500 dark:text-dark-300">{{ t('version.managedSource') }}</p>
    <div v-if="busy" class="rounded-lg border border-blue-200 bg-blue-50 p-3 text-sm dark:border-blue-800 dark:bg-blue-950/30" role="status">
      <div class="flex items-center gap-2"><Icon name="refresh" size="sm" class="animate-spin" />{{ status?.message || t('version.updating') }}</div>
      <p v-if="reconnecting" class="mt-2 text-xs">{{ t('version.managedReconnecting') }}</p>
    </div>
    <p v-else-if="status?.state === 'succeeded' && !info?.has_update" class="text-sm text-green-600 dark:text-green-400" role="status">{{ status.message }}</p>
    <p v-else-if="status?.state === 'failed'" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ status.message }}</p>
    <p v-if="status?.state === 'failed' && status.backup_ready" class="text-xs leading-5 text-gray-600 dark:text-dark-300">{{ t('version.recoveryReady') }} <code class="break-all">{{ status.operation_id }}</code></p>
    <p v-if="error" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
    <button v-if="info?.has_update && !busy" type="button" class="btn btn-primary w-full" :disabled="submitting" @click="startUpdate">
      <Icon name="download" size="sm" />{{ submitting ? t('version.updating') : t('version.updateNow') }}
    </button>
    <button v-if="status?.state === 'succeeded' && !info?.has_update" type="button" class="btn btn-primary w-full" @click="reload">{{ t('version.managedReload') }}</button>
    <p v-if="info && !info.has_update && status?.state === 'idle' && sync?.phase === 'ready'" class="text-center text-sm text-gray-600 dark:text-dark-300">{{ t('version.upToDate') }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { checkUpdates, performUpdate, type ManagedUpdateStatus, type VersionInfo } from '@/api/admin/system'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{ initial?: ManagedUpdateStatus }>()
const emit = defineEmits<{ checked: [info: VersionInfo] }>()
const { t } = useI18n()
const info = ref<VersionInfo | null>(null)
const status = ref(props.initial)
const sync = computed(() => info.value?.managed_update?.sync ?? props.initial?.sync)
const versions = computed(() => [
  { label: 'version.currentVersion', value: displayVersion(info.value?.current_version || props.initial?.current_version) },
  { label: 'version.official', value: sync.value?.official_version },
  { label: 'version.published', value: displayVersion(info.value?.managed_update?.latest_version || info.value?.latest_version || props.initial?.latest_version) }
])
const steps = ['sync', 'test', 'build', 'release']
const step = computed(() => {
  switch (sync.value?.phase) {
    case 'detected': case 'syncing': return 0
    case 'testing': case 'merging': return 1
    case 'building': return 2
    case 'ready': return 4
    default: return -1
  }
})
const attention = computed(() => step.value < 0 && sync.value?.phase !== 'checking')
const runURL = computed(() => {
  const id = sync.value?.run_id
  return 'https://github.com/Zzq123746/zzq_GanglAPI/actions' + (id && Number.isSafeInteger(id) && id > 0 ? '/runs/' + id : '')
})
function displayVersion(value?: string) { return value ? 'v' + value.replace(/^v/, '') : '' }
function formatTime(value?: string) {
  if (!value || !Number.isFinite(Date.parse(value))) return '—'
  return new Intl.DateTimeFormat(undefined, { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(new Date(value))
}
const submitting = ref(false)
const error = ref('')
const reconnecting = ref(false)
const busy = computed(() => submitting.value || ['queued', 'running'].includes(status.value?.state || ''))
let timer: ReturnType<typeof setInterval> | undefined
let pending = false
let disposed = false
async function refresh() {
  if (pending || disposed) return
  pending = true
  try {
    const result = await checkUpdates(true)
    if (disposed) return
    info.value = result
    emit('checked', result)
    if (status.value?.state !== 'queued' || result.managed_update?.state !== 'idle') {
      status.value = result.managed_update
    }
    reconnecting.value = false
    error.value = ''
  } catch (err) {
    if (!disposed) {
      if (busy.value) reconnecting.value = true
      else error.value = (err as { message?: string }).message || t('version.managedUnavailable')
    }
  } finally {
    pending = false
  }
}
async function startUpdate() {
  if (busy.value) return
  submitting.value = true
  error.value = ''
  try {
    const result = await performUpdate()
    if (!disposed) {
      status.value = result.managed_update
      if (!result.managed_update) await refresh()
    }
  } catch (err) {
    if (!disposed) error.value = (err as { message?: string }).message || t('version.updateFailed')
  } finally {
    submitting.value = false
  }
}
function reload() { window.location.reload() }
onMounted(() => {
  void refresh()
  timer = setInterval(() => { void refresh() }, 2000)
})
onBeforeUnmount(() => { disposed = true; clearInterval(timer) })
</script>
