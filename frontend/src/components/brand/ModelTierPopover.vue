<template>
  <button ref="trigger" type="button" class="tier-trigger" :aria-expanded="open" aria-haspopup="dialog" :aria-controls="open ? id : undefined" @click="toggle">
    <svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M3 21h6v-7h6V7h6M5 11V3M2 6l3-3 3 3" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" /></svg>
    {{ t('homeModels.billing.tiered') }}
  </button>
  <Teleport to="body">
    <div v-if="open" :id="id" ref="panel" class="tier-popover" :style="position" role="dialog" :aria-labelledby="`${id}-title`" @focusout="onFocusOut">
      <header>
        <h3 :id="`${id}-title`" class="sr-only">{{ model }} · {{ t('homeModels.tierPopupTitle') }}</h3>
        <span class="tier-unit" :title="t('homeModels.tierStandardPrices')">{{ t(`experience.modelUnit_${quote.unit}`) }}</span>
        <button ref="closeButton" type="button" class="tier-close" :aria-label="t('common.close')" @click="close(true)"><Icon name="x" size="sm" /></button>
      </header>
      <div class="tier-table-scroll" tabindex="0" :aria-label="t('homeModels.tierPopupTitle')">
        <table>
          <thead><tr><th scope="col">{{ t('homeModels.contextRange') }}</th><th v-for="column in columns" :key="column" scope="col">{{ t(`experience.modelPrice_${column}`) }}</th></tr></thead>
          <tbody>
            <tr v-for="(tier, index) in quote.tiers" :key="index">
              <th scope="row">{{ homeModelContextRange(tier.minTokens, tier.maxTokens) }}</th>
              <td v-for="column in columns" :key="column">{{ tier.rows.find(row => row.key === column)?.price ?? '—' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <p class="tier-explanation">{{ t(quote.basis === 'marginal' ? 'homeModels.tierMarginal' : 'homeModels.tierWholeRequest') }}</p>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useId } from 'vue'
import { onClickOutside, useEventListener } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { homeModelContextRange, type HomeModelPriceSummary } from '@/utils/homeModelPricing'

const props = defineProps<{ model: string; quote: HomeModelPriceSummary }>()
const emit = defineEmits<{ 'open-change': [open: boolean] }>()
const { t } = useI18n()
const id = `model-tier-${useId()}`
const open = ref(false)
const trigger = ref<HTMLButtonElement>()
const panel = ref<HTMLElement>()
const closeButton = ref<HTMLButtonElement>()
const position = ref({ left: '0px', top: '0px', visibility: 'hidden' as 'hidden' | 'visible' })
const columns = computed(() => props.quote.rows.map(row => row.key))

function close(restoreFocus = false) {
  if (!open.value) return
  open.value = false
  emit('open-change', false)
  if (restoreFocus) trigger.value?.focus({ preventScroll: true })
}
function place() {
  if (!open.value || !trigger.value || !panel.value) return
  const anchor = trigger.value.getBoundingClientRect()
  const box = panel.value.getBoundingClientRect()
  if (anchor.bottom < 0 || anchor.top > window.innerHeight) { close(); return }
  const left = Math.max(12, Math.min(anchor.left, window.innerWidth - box.width - 12))
  const proposedTop = anchor.top >= box.height + 22 ? anchor.top - box.height - 10 : anchor.bottom + 10
  const top = Math.max(12, Math.min(proposedTop, window.innerHeight - box.height - 12))
  position.value = { left: `${left}px`, top: `${top}px`, visibility: 'visible' }
}
async function toggle() {
  if (open.value) { close(); return }
  position.value.visibility = 'hidden'
  open.value = true
  emit('open-change', true)
  await nextTick()
  if (!open.value) return
  place()
  // place() changes visibility through Vue. Focus only after that style is
  // applied; otherwise the browser ignores focus on the still-hidden panel.
  await nextTick()
  if (!open.value) return
  closeButton.value?.focus({ preventScroll: true })
}
function onFocusOut(event: FocusEvent) {
  const next = event.relatedTarget as Node | null
  if (next && !panel.value?.contains(next) && !trigger.value?.contains(next)) close()
}
onClickOutside(panel, () => close(), { ignore: [trigger] })
useEventListener(window, 'keydown', event => {
  if (open.value && event.key === 'Escape') { event.preventDefault(); close(true) }
})
useEventListener(window, 'resize', place, { passive: true })
useEventListener(window, 'scroll', place, { capture: true, passive: true })
onBeforeUnmount(() => { if (open.value) emit('open-change', false) })
</script>

<style scoped>
.tier-trigger { display: inline-flex; align-items: center; gap: 5px; padding: 3px 9px; border: 1px solid var(--card-rule, #34445c); border-radius: 20px; background: none; color: var(--card-ink, #192e49); font-size: 12px; line-height: 1.5; font-family: var(--experience-caption-font); cursor: pointer; transition: border-color .18s, background .18s; }
.tier-trigger svg { width: 18px; height: 18px; flex-shrink: 0; color: var(--landing-accent, #87b0ed); }
.tier-trigger:hover, .tier-trigger[aria-expanded='true'] { border-color: var(--landing-accent); background: var(--card-badge); }
.tier-popover { position: fixed; z-index: 1100; width: min(480px, calc(100vw - 24px)); max-height: calc(100dvh - 24px); overflow: auto; padding: 10px 12px; border: 1px solid #b6c9e2; border-radius: 12px; background: #f6f9ff; color: #192e49; box-shadow: 0 20px 60px #03122e33; font: 400 13px/1.6 var(--experience-caption-font); font-style: normal; }
.dark .tier-popover { color: #edf3fd; background: #101c2f; border-color: #425975; box-shadow: 0 20px 65px #0009; }
.tier-popover header { display: flex; justify-content: space-between; align-items: center; gap: 12px; margin-bottom: 6px; }
.tier-close { display: grid; place-items: center; flex-shrink: 0; width: 26px; height: 26px; border-radius: 6px; }
.tier-close:hover { background: #7898c226; }
.tier-unit { font-size: 11px; opacity: .75; }
.tier-table-scroll { overflow-x: auto; border: 1px solid #8aa4c640; border-radius: 9px; }
.tier-popover table { width: 100%; border-collapse: collapse; white-space: nowrap; font-variant-numeric: tabular-nums; }
.tier-popover th, .tier-popover td { padding: 8px 10px; text-align: right; }
.tier-popover th:first-child { text-align: left; }
.tier-popover thead { background: #7399cd17; }
.tier-popover thead th { font-size: 12px; font-weight: 500; }
.tier-popover tbody th { font-size: 12px; font-weight: 400; }
.tier-popover tbody td { font-size: 14px; font-weight: 600; }
.tier-popover tbody tr + tr { border-top: 1px solid #8aa4c640; }
.tier-explanation { margin-top: 7px; opacity: .75; font-size: 11px; }
.tier-popover :focus-visible, .tier-trigger:focus-visible { outline: 2px solid #87b0ed; outline-offset: 3px; }
@media (prefers-reduced-motion: reduce) { .tier-trigger { transition: none; } }
</style>
