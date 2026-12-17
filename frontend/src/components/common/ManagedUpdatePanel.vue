<template>
  <div class="space-y-3">
    <p class="text-xs leading-5 text-gray-500 dark:text-dark-300">{{ t('version.managedSource') }}</p>
    <div v-if="busy" class="rounded-lg border border-blue-200 bg-blue-50 p-3 text-sm dark:border-blue-800 dark:bg-blue-950/30" role="status">
      <div class="flex items-center gap-2"><Icon name="refresh" size="sm" class="animate-spin" />{{ status?.message || t('version.updating') }}</div>
      <p v-if="reconnecting" class="mt-2 text-xs">{{ t('version.managedReconnecting') }}</p>
    </div>
    <p v-else-if="status?.state === 'succeeded'" class="text-sm text-green-600 dark:text-green-400" role="status">{{ status.message }}</p>
    <p v-else-if="status?.state === 'failed'" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ status.message }}</p>
    <p v-if="error" class="text-sm text-red-600 dark:text-red-400" role="alert">{{ error }}</p>
    <button v-if="info?.has_update && !busy" type="button" class="btn btn-primary w-full" :disabled="submitting" @click="startUpdate">
      <Icon name="download" size="sm" />{{ submitting ? t('version.updating') : t('version.updateNow') }}
    </button>
    <button v-if="status?.state === 'succeeded'" type="button" class="btn btn-primary w-full" @click="reload">{{ t('version.managedReload') }}</button>
    <button v-if="!busy" type="button" class="btn btn-secondary w-full" @click="refresh">{{ t('version.refresh') }}</button>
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
