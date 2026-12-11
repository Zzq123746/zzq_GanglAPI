<template>
  <div class="mb-4 flex flex-wrap items-center justify-between gap-3 rounded-lg bg-primary-50 p-3 dark:bg-primary-900/20">
    <div class="flex flex-wrap items-center gap-2">
      <span v-if="allResultsSelected" class="text-sm font-medium text-primary-900 dark:text-primary-100">
        {{ t('admin.accounts.bulkActions.selectedAll', { count: selectedIds.length }) }}
      </span>
      <span v-else-if="selectedIds.length > 0" class="text-sm font-medium text-primary-900 dark:text-primary-100">
        {{ t('admin.accounts.bulkActions.selected', { count: selectedIds.length }) }}
      </span>
      <span v-else class="text-sm font-medium text-primary-900 dark:text-primary-100">
        {{ t('admin.accounts.bulkEdit.title') }}
      </span>
      <template v-if="selectedIds.length > 0">
        <button
          @click="$emit('select-page')"
          class="text-xs font-medium text-primary-700 hover:text-primary-800 dark:text-primary-300 dark:hover:text-primary-200"
        >
          {{ t('admin.accounts.bulkActions.selectCurrentPage') }}
        </button>
      </template>
      <template v-if="!allResultsSelected && totalResults > selectedIds.length">
        <span v-if="selectedIds.length > 0" class="text-gray-300 dark:text-primary-800">•</span>
        <button
          :disabled="selectingAll"
          @click="$emit('select-all-results')"
          class="text-xs font-medium text-primary-700 hover:text-primary-800 disabled:cursor-not-allowed disabled:opacity-60 dark:text-primary-300 dark:hover:text-primary-200"
        >
          {{
            selectingAll
              ? t('admin.accounts.bulkActions.selectingAll')
              : t('admin.accounts.bulkActions.selectAllResults', { count: totalResults })
          }}
        </button>
      </template>
      <template v-if="selectedIds.length > 0">
        <span class="text-gray-300 dark:text-primary-800">•</span>
        <button
          @click="$emit('clear')"
          class="text-xs font-medium text-primary-700 hover:text-primary-800 dark:text-primary-300 dark:hover:text-primary-200"
        >
          {{ t('admin.accounts.bulkActions.clear') }}
        </button>
      </template>
    </div>
    <div v-if="availability" class="flex flex-wrap items-center gap-[7.6px]" role="group" :aria-label="t('admin.accounts.allStatus')">
      <button
        v-for="(category, key) in categories"
        :key="key"
        type="button"
        :aria-pressed="category.status === selectedStatus"
        :class="category.color"
        class="inline-flex h-[38px] items-center gap-[5.7px] whitespace-nowrap rounded-full border px-[11.4px] text-[13.3px] font-semibold transition-shadow hover:shadow-sm focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 aria-pressed:border-current aria-pressed:ring-1 aria-pressed:ring-current"
        @click="$emit('filter-status', category.status)"
      >
        <Icon :name="category.icon" size="sm" class="!h-[15.2px] !w-[15.2px]" :stroke-width="2" aria-hidden="true" />
        <span>{{ t('admin.accounts.availability.' + key) }}</span>
        <span class="text-[17.1px] font-bold leading-none tabular-nums text-gray-900 dark:text-white">{{ availability[key] }}</span>
      </button>
    </div>
    <div class="flex flex-wrap gap-2">
      <template v-if="selectedIds.length > 0">
        <button @click="$emit('delete')" class="btn btn-danger btn-sm">{{ t('admin.accounts.bulkActions.delete') }}</button>
        <button @click="$emit('reset-status')" class="btn btn-secondary btn-sm">{{ t('admin.accounts.bulkActions.resetStatus') }}</button>
        <button @click="$emit('refresh-token')" class="btn btn-secondary btn-sm">{{ t('admin.accounts.bulkActions.refreshToken') }}</button>
        <button @click="$emit('probe-upstream-billing')" class="btn btn-secondary btn-sm">{{ t('admin.accounts.bulkActions.probeUpstreamBilling') }}</button>
        <button @click="$emit('toggle-schedulable', true)" class="btn btn-success btn-sm">{{ t('admin.accounts.bulkActions.enableScheduling') }}</button>
        <button @click="$emit('toggle-schedulable', false)" class="btn btn-warning btn-sm">{{ t('admin.accounts.bulkActions.disableScheduling') }}</button>
        <button @click="$emit('edit-selected')" class="btn btn-primary btn-sm">{{ t('admin.accounts.bulkActions.edit') }}</button>
      </template>
      <button @click="$emit('edit-filtered')" class="btn btn-primary btn-sm">
        {{ t('admin.accounts.bulkEdit.submit') }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { AccountAvailability } from '@/api/admin/accounts'

import Icon from '@/components/icons/Icon.vue'

const categories = {
  available: { status: 'available', icon: 'checkCircle', color: 'border-emerald-300 bg-emerald-50 text-emerald-800 dark:border-[#007950] dark:bg-[#03281b] dark:text-[#62e5ae]' },
  paused_503: { status: 'paused_503', icon: 'pause', color: 'border-violet-300 bg-violet-50 text-violet-800 dark:border-[#743bc1] dark:bg-[#210942] dark:text-[#c59aff]' },
  rate_limited: { status: 'availability_rate_limited', icon: 'hourglass', color: 'border-amber-300 bg-amber-50 text-amber-800 dark:border-[#966b19] dark:bg-[#372004] dark:text-[#ffc153]' },
  errors: { status: 'error', icon: 'xCircle', color: 'border-red-300 bg-red-50 text-red-800 dark:border-[#a92a40] dark:bg-[#350b13] dark:text-[#ff8793]' },
  unschedulable: { status: 'unschedulable', icon: 'ban', color: 'border-slate-300 bg-slate-50 text-slate-800 dark:border-slate-600 dark:bg-[#171e29] dark:text-[#d6deea]' },
  total: { status: '', icon: 'layers', color: 'border-sky-300 bg-sky-50 text-sky-800 dark:border-[#1177a1] dark:bg-[#04283f] dark:text-[#65c8f3]' },
} as const satisfies Record<keyof AccountAvailability, { status: string; icon: InstanceType<typeof Icon>['$props']['name']; color: string }>

defineProps<{
  selectedStatus?: string
  availability?: AccountAvailability | null
  selectedIds: number[]
  totalResults: number
  selectingAll: boolean
  allResultsSelected: boolean
}>()

defineEmits([
  'delete',
  'edit-selected',
  'edit-filtered',
  'filter-status',
  'clear',
  'select-page',
  'select-all-results',
  'toggle-schedulable',
  'reset-status',
  'refresh-token',
  'probe-upstream-billing'
])

const { t } = useI18n()
</script>
