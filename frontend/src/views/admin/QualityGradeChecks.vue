<template>
  <div class="evidence">
    <div v-if="result.ScoreLimit" class="cap">
      <strong>{{ capTitle }}</strong>
      <div>分项合计 {{ subtotal }} 分，最高计 {{ result.ScoreLimit }} 分，最终 {{ result.Score }} 分。</div>
    </div>
    <small v-if="canSeek">点击采样帧号，视频将暂停在对应画面。</small>
    <div v-for="check in result.Checks" :key="check.Name" class="item">
      <div class="bar">
        <strong>{{ check.Name }}</strong>
        <b :class="{ fault: check.Critical }">{{ check.Score }} / {{ check.Max }}</b>
      </div>
      <small><strong v-if="check.Critical" class="fault">整项失效 · </strong>{{ check.Finding }}</small>
      <div v-if="canSeek" class="frames">
        <span>采样帧</span>
        <button
          v-for="n in check.Frames" :key="n" type="button"
          :aria-label="check.Name + ' · 查看第 ' + n + ' 帧'"
          @click="seek(n)"
        >{{ n }}</button>
      </div>
      <small v-else>第 {{ check.Frames.join('、') }} 帧</small>
      <div v-if="check.Chain?.length" class="chain">
        <strong>链条检查</strong>
        <div v-for="frame in check.Chain" :key="frame.Frame" class="observation">
          <button
            v-if="canSeek"
            type="button"
            :aria-label="`链条检查 · 查看第 ${frame.Frame} 帧`"
            @click="seek(frame.Frame)"
          >第 {{ frame.Frame }} 帧</button>
          <span v-else>第 {{ frame.Frame }} 帧</span>
          <b :class="{ fault: frame.State === 'missing' || frame.State === 'broken' }">{{ chainLabels[frame.State] }}</b>
          <span>{{ frame.Finding }}</span>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { QualityChainFrame, QualityResult } from '@/api/quality'

const props = defineProps<{ result: QualityResult; playable?: boolean }>()
const emit = defineEmits<{ seek: [ms: number] }>()
const chainLabels: Record<QualityChainFrame['State'], string> = {
  connected: '连通', missing: '缺失', broken: '断开', unclear: '看不清'
}
const capTitle = computed(() => {
  if (props.result.Static) return '108 帧完全相同'
  const chain = props.result.Checks?.find(check => check.Chain?.length)?.Chain ?? []
  const defects = chain.filter(frame => frame.State === 'missing' || frame.State === 'broken')
  if (props.result.ScoreLimit === 79 && defects.length >= 2) return '多帧显示链条缺失或断开'
  return '关键项目失效'
})
const subtotal = computed(() => props.result.Parts?.reduce((total, value) => total + value, 0))
const canSeek = computed(() => props.playable && props.result.SampleMS?.length === 18)
function seek(n: number) {
  const ms = props.result.SampleMS?.[n - 1]
  if (ms !== undefined) emit('seek', ms)
}
</script>

<style scoped>
.evidence {
  margin-top: 10px;
  overflow-wrap: anywhere;
  white-space: normal;
  font-size: 13px;
}
.item {
  padding: 10px 0;
  border-top: 1px solid var(--line);
}
.evidence > small {
  margin-bottom: 8px;
}
.frames {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  margin-top: 6px;
  color: var(--hint);
  font-size: 12px;
}
.chain {
  margin-top: 10px;
  font-size: 12px;
}
.observation {
  display: grid;
  grid-template-columns: max-content 3em 1fr;
  align-items: baseline;
  gap: 8px;
  margin-top: 6px;
  color: var(--hint);
}
.observation > :first-child {
  min-width: 5em;
}
.evidence button {
  min-width: 30px;
  min-height: 28px;
  padding: 2px 7px;
  background: var(--soft);
  color: var(--accent);
  border-radius: 6px;
}
.evidence button:hover, .evidence button:focus-visible {
  outline: 1px solid var(--accent);
}
.cap {
  padding: 8px 10px;
  margin-bottom: 8px;
  border-left: 3px solid currentColor;
  background: var(--paper);
  line-height: 1.6;
}
.cap, .fault {
  color: #a04412;
}
.dark .cap, .dark .fault {
  color: #ffc586;
}
</style>
