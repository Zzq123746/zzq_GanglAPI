<template>
  <BaseDialog :show="true" :title="t('admin.scheduledTests.probeTitle')" @close="emit('close')">
    <form class="space-y-4" @submit.prevent="save">
      <label class="flex items-center justify-between gap-3">
        <span>{{ t('admin.scheduledTests.probeEnable') }}</span>
        <Toggle v-model="settings.enabled" :disabled="!loaded || saving" />
      </label>
      <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.scheduledTests.probeHelp') }}</p>
      <label class="block text-sm">
        {{ t('admin.scheduledTests.probeCron') }}
        <input v-model.trim="settings.recovery_cron" class="input mt-1 font-mono" required maxlength="100" :disabled="!loaded || saving" />
      </label>
      <label class="block text-sm">
        {{ t('admin.scheduledTests.recoverySuccesses') }}
        <input v-model.number="settings.recovery_successes" type="number" min="1" max="100" step="1"
          class="input mt-1" required :disabled="!loaded || saving" />
      </label>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
      <div class="flex justify-end gap-2">
        <button type="button" class="btn btn-secondary" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button class="btn btn-primary" :disabled="!loaded || saving">{{ t('common.save') }}</button>
      </div>
    </form>
  </BaseDialog>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Toggle from '@/components/common/Toggle.vue'
import { getProbeSettings, saveProbeSettings } from '@/api/admin/scheduledTests'

const { t } = useI18n()
const emit = defineEmits<{ close: []; saved: [] }>()
const settings = ref({ enabled: false, recovery_cron: '*/30 * * * *', recovery_successes: 5 })
const loaded = ref(false)
const saving = ref(false)
const error = ref('')

onMounted(async () => {
  try {
    settings.value = await getProbeSettings()
    loaded.value = true
  } catch {
    error.value = t('admin.scheduledTests.probeLoadError')
  }
})

async function save() {
  if (saving.value || !loaded.value) return
  saving.value = true
  error.value = ''
  try {
    await saveProbeSettings(settings.value)
    emit('saved')
    emit('close')
  } catch {
    error.value = t('admin.scheduledTests.probeSaveError')
  } finally {
    saving.value = false
  }
}
</script>
