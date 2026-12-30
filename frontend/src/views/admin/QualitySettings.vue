<template>
  <form class="space-y-5" @submit.prevent="save">
    <section class="panel">
      <div class="bar">
        <h2>检测与调度</h2>
        <button type="button" @click="reset">撤销未保存修改</button>
      </div>
      <div class="fields">
        <label
          >运行模式<select v-model="config.Mode">
            <option value="off">关闭</option>
            <option value="observe">仅检测</option>
            <option value="auto">自动管理</option>
          </select></label
        >
        <label
          >异常停调范围<select v-model="config.Scope">
            <option value="model">仅异常模型</option>
            <option value="account">整个账号</option>
          </select></label
        >
        <label
          >指纹检测间隔（分钟）<input
            v-model.number="config.Fingerprint"
            type="number"
            min="0"
            list="frequencies"
            required
        /></label>
        <label
          >鹈鹕测试间隔（分钟）<input
            v-model.number="config.Pelican"
            type="number"
            min="0"
            list="frequencies"
            required
        /></label>
      </div>
      <p v-if="config.Mode === 'auto'" class="warn">
        自动调度只看 Dubias 指纹。明确不匹配时按范围停调，连续通过指定次数后解除指纹限制。鹈鹕分数只用于对比作品，低分或评分失败都不影响调度。
      </p>
      <p v-else>
        {{
          config.Mode === 'off'
            ? '关闭后不发起检测。'
            : '仅检测会消耗账号额度、记录结果并更新展示，不自动改变调度。'
        }}
        切出自动管理会解除自动质量限制，保留人工停调。
      </p>
      <datalist id="frequencies">
        <option value="60">1 小时</option>
        <option value="180">3 小时</option>
        <option value="0">关闭定时</option>
      </datalist>
    </section>
    <section class="panel">
      <div class="bar">
        <h2>模型与用户端展示</h2>
        <button type="button" @click="addModel">
          ＋ 添加模型
        </button>
      </div>
      <p>按照下方顺序展示。定时检测或「检测全部」整轮结束后，每个模型仅发布一份指纹有效的最高分作品。单号、所选账号和异常复检不自动展示。每个模型最多显示最近 10 条，作品 48 小时后清除。</p>
      <datalist id="quality-bank-models">
        <option v-for="name in bank" :key="name" :value="name" />
      </datalist>
      <div v-for="(m, i) in config.Models" :key="m.ruleKey" class="line">
        <label>请求模型<input v-model.trim="m.Model" list="quality-bank-models" placeholder="gpt-5.4" required /></label>
        <label>展示名称<input v-model.trim="m.Label" :placeholder="m.Model || '沿用模型名'" /></label>
        <label
          >推理强度<select v-model="m.Effort">
            <option value="">上游默认</option>
            <option v-for="v in efforts" :key="v">{{ v }}</option>
          </select></label
        >
        <label class="check"><input v-model="m.Public" type="checkbox" /> 用户可见</label>
        <button
          type="button"
          :disabled="!i"
          @click="config.Models.splice(i - 1, 0, ...config.Models.splice(i, 1))"
        >
          上移
        </button>
        <button type="button" :disabled="config.Models.length === 1" @click="config.Models.splice(i, 1)">
          移除
        </button>
        <details class="w-full">
          <summary>专用提示词{{ m.Prompt ? ' · 已自定义' : '' }}</summary>
          <textarea v-model="m.Prompt" placeholder="留空时沿用通用测试提示词" rows="3" />
        </details>
      </div>
      <label class="mt-4">通用鹈鹕测试提示词<textarea v-model="config.Prompt" rows="3" required /></label>
      <p>更改提示词或推理强度后，评分历史将用新版本号区分。每轮固定使用三档原始基准，每档再随机选一份可用的上传作品。由其他指纹合格的账号对照同一组参考画面评分。</p>
    </section>
    <section class="panel" aria-labelledby="quality-order-title">
      <div class="bar">
        <h2 id="quality-order-title">模型强弱顺序</h2>
        <div class="actions">
          <button
            v-if="!config.FingerprintOrder.length && detectedModels.length >= 2"
            type="button"
            @click="config.FingerprintOrder = [...detectedModels]"
          >按上方顺序填入</button>
          <select aria-label="添加指纹库模型" :disabled="!available.length" @change="addRank">
            <option value="">＋ 从指纹库添加</option>
            <option v-for="name in available" :key="name" :value="name">{{ name }}</option>
          </select>
        </div>
      </div>
      <p>从强到弱排列，仅影响 Dubias 判定。两个模型都在列表中时，识别到排名更靠前的模型也算通过。仍需 3 份有效样本，置信度至少 {{ config.Confidence }}%。低于门槛时显示最相似的模型和排序关系，维持原调度。</p>
      <p v-if="!config.FingerprintOrder.length">当前严格匹配。添加至少两个模型可开启向上兼容，用户端展示顺序保持不变。</p>
      <ol v-else class="mt-3 divide-y divide-gray-200 dark:divide-dark-700">
        <li v-for="(name, i) in config.FingerprintOrder" :key="name" class="bar py-2">
          <div class="actions min-w-0">
            <span class="w-6 text-center tabular-nums" :class="{ ok: i === 0 }">{{ i + 1 }}</span>
            <strong class="break-all">{{ name }}</strong>
            <small v-if="i === 0" class="ok">最强</small>
          </div>
          <div class="actions">
            <button type="button" :aria-label="'上移 ' + name" :disabled="!i" @click="moveRank(i, -1)">上移</button>
            <button type="button" :aria-label="'下移 ' + name" :disabled="i === config.FingerprintOrder.length - 1" @click="moveRank(i, 1)">下移</button>
            <button type="button" :aria-label="'移除 ' + name" @click="config.FingerprintOrder.splice(i, 1)">移除</button>
          </div>
        </li>
      </ol>
      <p v-if="config.FingerprintOrder.length === 1" class="warn">再添加一个模型，或移除这项以恢复严格匹配。</p>
      <p v-else-if="config.FingerprintOrder.length > 1">
        请求 {{ config.FingerprintOrder[1] }} 时，识别为 {{ config.FingerprintOrder[0] }} 可通过。反向不通过。
        保存会重新判定仍有效的指纹不匹配结果，不改写检测历史。
      </p>
    </section>
    <section class="panel">
      <div class="bar">
        <h2>账号与分组规则</h2>
        <button type="button" @click="addRule">＋ 添加规则</button>
      </div>
      <p>
        账号优先，其次为第一个匹配的分组，其他账号沿用全局设置。间隔可选 60、180 或自定义分钟，0
        关闭定时。已停调的模型继续复检。
      </p>
      <div v-for="(r, i) in config.Rules" :key="i" class="line">
        <label
          >应用范围<select
            :value="r.Account ? 'a' + r.Account : r.Group ? 'g' + r.Group : ''"
            required
            @change="scope(r, $event)"
          >
            <option value="">选择账号或分组</option>
            <optgroup label="账号">
              <option v-for="a in data.Accounts" :key="a.ID" :value="'a' + a.ID">
                #{{ a.ID }} {{ a.Name }}
              </option>
            </optgroup>
            <optgroup label="分组">
              <option v-for="(name, id) in groups" :key="id" :value="'g' + id">{{ name }}</option>
            </optgroup>
          </select></label
        >
        <label
          >指纹间隔<input v-model.number="r.Fingerprint" required type="number" min="0" list="frequencies"
        /></label>
        <label
          >鹈鹕间隔<input v-model.number="r.Pelican" required type="number" min="0" list="frequencies"
        /></label>
        <label class="check"><input v-model="r.Disabled" type="checkbox" /> 不检测</label>
        <button type="button" @click="config.Rules.splice(i, 1)">移除</button>
        <div class="flex w-full flex-wrap gap-4">
          适用模型（不选即全部）
          <label v-for="m in config.Models" :key="m.ruleKey" class="check"
            ><input v-model="r.Models" type="checkbox" :value="m.ruleKey" /> {{ m.Model }}</label
          >
        </div>
      </div>
    </section>
    <section v-for="section in sections" :key="section.title" class="panel">
      <h2>{{ section.title }}</h2>
      <div class="fields">
        <label v-for="[key, title] in section.fields" :key="key"
          >{{ title }}<input v-model.number="config[key]" required type="number" min="0"
        /></label>
      </div>
      <p>{{ section.note }}</p>
    </section>
    <div class="panel sticky bottom-3 z-10 flex flex-wrap items-center justify-between gap-3 shadow-md">
      <span>保存后按新门槛复核仍有效的指纹。保留检测历史，旧批次中尚未完成的结果将失效。</span>
      <button class="primary" :disabled="busy || config.FingerprintOrder.length === 1" type="submit">保存设置</button>
    </div>
  </form>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { QualityConfig, QualityData, Rule } from '@/api/quality'

const props = defineProps<{ data: QualityData; busy: boolean }>()
const emit = defineEmits<{ save: [config: QualityConfig, revision: number] }>()
const copy = () => {
  const c = JSON.parse(JSON.stringify(props.data.Config)) as QualityConfig
  return { ...c, FingerprintOrder: c.FingerprintOrder ?? [], Models: c.Models.map(m => ({ ...m, ruleKey: m.Model })) }
}
const config = ref(copy())
let nextModel = 0
function addModel() {
  config.value.Models.push({ ruleKey: '\0new' + nextModel++, Model: '', Label: '', Prompt: '', Effort: '', Public: false })
}
// An editable model name must not leave invisible selections in account rules.
function save() {
  const { Models, Rules, ...settings } = config.value
  const names = new Map(Models.map(m => [m.ruleKey, m.Model]))
  emit('save', {
    ...settings,
    Models: Models.map(({ Model, Label, Prompt, Effort, Public }) => ({ Model, Label, Prompt, Effort, Public })),
    Rules: Rules.map(r => ({ ...r, Models: r.Models.flatMap(key => names.get(key) ?? []) }))
  }, revision.value)
}
const bank = computed(() => [...(props.data.BankModels || [])].sort())
const detectedModels = computed(() => config.value.Models.map(m => m.Model).filter(m => bank.value.includes(m)))
const available = computed(() => bank.value.filter(name => !config.value.FingerprintOrder.includes(name)))
function addRank(event: Event) {
  const select = event.target as HTMLSelectElement
  if (select.value) config.value.FingerprintOrder.push(select.value)
  select.value = ''
}
function moveRank(i: number, delta: number) {
  const order = config.value.FingerprintOrder
  order.splice(i + delta, 0, ...order.splice(i, 1))
}
const revision = ref(props.data.Revision)
const efforts = ['none', 'low', 'medium', 'high', 'xhigh']
const groups = computed(() => {
  const options = { ...props.data.Groups }
  for (const a of props.data.Accounts) for (const id of a.Groups || []) options[id] ||= '分组 #' + id
  return options
})
function reset() {
  config.value = copy()
  revision.value = props.data.Revision
}
watch(() => props.data.Revision, reset)
function scope(rule: Rule, e: Event) {
  const val = (e.target as HTMLSelectElement).value
  rule.Group = val.startsWith('g') ? Number(val.slice(1)) : 0
  rule.Account = val.startsWith('a') ? Number(val.slice(1)) : 0
}
function addRule() {
  config.value.Rules.push({
    Account: 0,
    Group: 0,
    Models: [],
    Fingerprint: config.value.Fingerprint,
    Pelican: config.value.Pelican,
    Disabled: false
  })
}
const sections = [
  {
    title: '判定与恢复',
    fields: [
      ['Confidence', '指纹置信度阈值（%）'],
      ['Retry', '首次复检（分钟）'],
      ['Recheck', '后续复检（分钟）'],
      ['Recover', '恢复所需连续指纹匹配次数'],
      ['Breaker', '批量误停保护（%）']
    ],
    note: '复检间隔从上次检测完成时计算。到期复检优先于常规指纹，不用等动画或评分完成。账号池至少 5 个时，5 分钟内新增停调比例超过阈值会暂停新增自动停调。填 0 关闭批量保护。'
  },
  {
    title: '并发、预算与负载',
    fields: [
      ['Parallel', '指纹并发'],
      ['Generation', '作品并发'],
      ['Rendering', '渲染并发（最多 4）'],
      ['Grading', '评分并发'],
      ['Timeout', '单次请求超时（秒）'],
      ['Limit', '每日请求上限'],
      ['Reserve', '预留额度（%）'],
      ['Slow', '降低并发（%）'],
      ['Busy', '仅测指纹（%）'],
      ['Critical', '暂停检测（%）']
    ],
    note: '负载阈值需逐级升高。每轮指纹通常消耗 3 次请求，另计作品生成和评分。额度或业务负载恢复后再检测。'
  }
] as const
</script>
