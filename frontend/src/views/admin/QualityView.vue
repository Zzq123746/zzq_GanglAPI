<template>
  <AppLayout>
    <main class="quality min-w-0 space-y-5 pb-12">
      <header class="bar">
        <div>
          <h1 class="text-2xl font-bold tracking-tight">账号质量监测</h1>
          <p v-if="data">
            {{ modes[data.Config.Mode] }} · {{ data.Activity }} · {{ data.Queue }} 项手动任务排队
            · 当前指纹门槛 {{ data.Config.Confidence }}%
          </p>
        </div>
        <div class="actions">
          <div v-if="data" class="flex items-center gap-2 pr-2">
            <span id="quality-visibility-label">用户端降智监测</span>
            <Toggle
              :model-value="data.GalleryEnabled"
              :disabled="busy"
              aria-labelledby="quality-visibility-label"
              aria-describedby="quality-visibility-state"
              @update:model-value="setVisibility"
            />
            <span id="quality-visibility-state" class="text-xs" :class="{ ok: data.GalleryEnabled }">
              {{ data.GalleryEnabled ? '已开启' : '已关闭' }}
            </span>
          </div>
          <button :disabled="busy" @click="load()">刷新</button>
          <button class="primary" @click="tab = '设置'">监测设置</button>
        </div>
      </header>
      <div v-if="message" class="panel" role="status" :class="{ danger: failed }">{{ message }}</div>
      <template v-if="data">
        <div v-if="data.Breaker" class="bar panel warn">
          <span>批量误停保护已触发。新增停调已暂停，请复核异常记录。</span>
          <button :disabled="busy" @click="action({ Action: 'resume' })">解除保护</button>
        </div>
        <section class="panel metrics">
          <div v-for="[name, count, hint] in metrics" :key="name">
            <span>{{ name }}</span
            ><strong>{{ count }}</strong
            ><small>{{ hint }}</small>
          </div>
        </section>
        <div v-if="data.Cycle" class="cycle bar" role="status">
          <strong>{{ origins[data.Cycle.Origin] }} · {{ data.Cycle.Batch.slice(0, 8) }}</strong>
          <span>已处理 {{ data.Cycle.Completed }} / {{ data.Cycle.Planned }}</span>
          <progress :value="data.Cycle.Completed" :max="data.Cycle.Planned" aria-label="鹈鹕任务进度" />
          <span>已评分 {{ data.Cycle.Graded }} · 跳过 {{ data.Cycle.Skipped }} · 未计分 {{ data.Cycle.Completed - data.Cycle.Graded - data.Cycle.Skipped }}</span>
          <span>{{ data.Cycle.Origin === 'spot' ? '仅后台记录' : '整轮结束后按模型发布最高分' }}</span>
        </div>
        <nav class="actions tabs">
          <button v-for="item in tabs" :key="item" :aria-pressed="tab === item" @click="tab = item">
            {{ item }}
          </button>
        </nav>
        <QualitySettings v-if="tab === '设置'" :data="data" :busy="busy" @save="save" />
        <section v-else-if="tab === '参考作品'" class="panel">
          <div class="bar">
            <h2>三档参考作品</h2>
            <div class="actions">
              <select v-model="grade">
                <option v-for="(name, key) in grades" :key="key" :value="key">{{ name }}</option>
              </select>
              <label class="upload"
                >＋ 上传模板<input
                  hidden
                  type="file"
                  accept="video/mp4"
                  :disabled="busy"
                  @change="upload($event, grade)"
              /></label>
            </div>
          </div>
          <p>
            每轮固定使用三档原始基准，每档有上传作品时再随机抽取一份。整轮共用同一组参考画面，新增、替换和删除从下一轮起生效。自定义 MP4 限
            24 MB、1 至 60 秒。
          </p>
          <div class="previews">
            <article v-for="v in data.Templates" :key="v.ID + '-' + uploadVersion">
              <QualityVideo :id="v.ID" admin template-video />
              <div class="space-y-2 p-4">
                <strong>{{ grades[v.Grade] }}</strong>
                <p class="break-all">{{ referenceName(v) }}</p>
                <div v-if="v.ID > 0" class="actions">
                  <label class="upload"
                    >替换<input type="file" hidden accept="video/mp4" @change="upload($event, v.Grade, v.ID)"
                  /></label>
                  <button @click="action({ Action: 'remove_template', ID: v.ID }, '删除该自定义模板？')">
                    删除
                  </button>
                </div>
              </div>
            </article>
          </div>
        </section>
        <section v-else-if="tab === '账号检测'" class="panel">
          <div class="bar">
            <div class="actions">
              <input v-model.trim="search" placeholder="搜索账号或 ID" />
              <select v-model="model">
                <option value="">全部模型</option>
                <option v-for="m in data.Config.Models" :key="m.Model">{{ m.Model }}</option>
              </select>
              <select v-model="status">
                <option value="">全部状态</option>
                <option>已停调</option>
                <option>正常</option>
                <option>未停调</option>
                <option>未检测</option>
                <option>原有限制</option>
              </select>
            </div>
            <div class="actions">
              <select v-model="runKind">
                <option value="">完整检测</option>
                <option value="fingerprint">仅指纹</option>
                <option value="pelican">仅鹈鹕</option>
              </select>
              <button
                class="primary"
                :disabled="busy || !targets.length || data.Config.Mode === 'off'"
                @click="run(targets, model, !selected.length && !search.trim() && !status)"
              >
                {{ selected.length ? '检测所选' : search.trim() || status ? '检测筛选结果' : '检测全部' }}（{{ targets.length }}）
              </button>
            </div>
          </div>
          <p v-if="data.Config.Mode === 'off'">监测已关闭。在设置中选择「仅检测」可先观察结果。</p>
          <p v-else>
            全池正常可用账号不足 3 个时，暂停指纹和鹈鹕测试，手动任务保留排队。额度不足、冷却中或没有空闲并发的账号会推迟检测。
            仅定时检测和「检测全部」参与自动展示，整轮结束后每个模型只发布指纹有效的最高分作品。
          </p>
          <div class="scroll">
            <table class="monitor-table">
              <thead>
                <tr>
                  <th>
                    <input
                      type="checkbox"
                      aria-label="全选当前账号"
                      :checked="allSelected"
                      @change="selectAll"
                    />
                  </th>
                  <th>账号 / 模型</th>
                  <th>调度状态</th>
                  <th>Dubias 指纹</th>
                  <th>鹈鹕评分</th>
                  <th>下次计划 / 进度</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="r in rows" :key="r.a.ID + '-' + r.model">
                  <td>
                    <input
                      v-model="selected"
                      type="checkbox"
                      :disabled="r.disabled"
                      :value="r.a.ID"
                      :aria-label="r.a.Name"
                    />
                  </td>
                  <td>
                    <button class="link" @click="detail(r.a.ID, r.model)">
                      #{{ r.a.ID }} {{ r.a.Name }}
                    </button>
                    <small>{{ r.model }} · {{ r.frequency }}</small>
                    <small v-if="r.a.Remaining >= 0">剩余额度约 {{ r.a.Remaining }}%</small>
                  </td>
                  <td>
                    <b :class="tone(r.status)">{{ r.status }}</b>
                    <small v-if="r.statusNote" class="warn">{{ r.statusNote }}</small>
                    <small v-for="h in r.holds" :key="h.Kind + h.Model"
                      >{{ h.Wide ? '全账号' : '单模型' }} · {{ kinds[h.Kind] }}
                      {{ h.Model === '*' ? '' : h.Model }}
                      {{ h.Kind === 'manual' ? '' : '恢复 ' + h.Good + '/' + data.Config.Recover }}</small
                    >
                  </td>
                  <td>
                    <b :class="tone(label(r.fp))">{{ label(r.fp) }}</b>
                    <template v-if="r.fp">
                      <small v-if="r.fp.Prediction">{{ fingerprintCandidate(r.fp) }}</small>
                      <small v-if="r.fp.Prediction || r.fp.Verdict === 'uncertain'">{{ fingerprintEvidence(r.fp) }}</small>
                      <small v-if="!r.fp.Prediction || r.fp.Verdict === 'uncertain'">{{ r.fp.Reason }}</small>
                    </template>
                    <small>{{ time(r.fp?.Created) }}</small>
                    <small v-if="r.fp?.GradeUntil && !r.holds.some(h => h.Blocked)">
                      指纹有效至 {{ time(r.fp.GradeUntil) }}
                    </small>
                  </td>
                  <td v-if="r.skipArt">
                    <b class="warn">{{ r.fp?.Verdict === 'mismatch' || r.holds.length || r.art?.Verdict === 'skipped' ? '已跳过' : '等待指纹' }}</b>
                    <small>{{ r.skipArt }}</small>
                  </td>
                  <td v-else>
                    <b :class="tone(label(r.art))">{{ label(r.art) }}</b>
                    <small v-if="r.art?.Verdict === 'graded'"
                      >{{ r.art.Score }} 分</small
                    >
                    <small v-else>{{ r.art?.Reason }}</small>
                    <small v-if="r.art?.GradeRetry">{{ r.art.GradeRetry }} · 重评 #{{ r.art.Judge }}</small>
                    <small
                      v-if="r.art?.Verdict === 'graded'"
                      title="同模型同一版本，历史为个人此前 7 天均分，分组为同组其他账号最近一次评分的均值"
                      >历史 {{ r.art.Baseline?.toFixed(1) ?? '—' }} · 同组 {{ r.peer }}</small
                    >
                    <small>{{ time(r.art?.Created) }}</small>
                  </td>
                  <td>
                    <small>{{ r.recheck ? '指纹复检' : '指纹' }} {{ r.fpPlan }}</small>
                    <small v-if="r.fp?.Delay" class="warn">{{ r.fp.Delay }} {{ r.fp.ProbingSince ? time(r.fp.ProbingSince) : '' }}</small>
                    <small>鹈鹕 {{ r.artPlan }}</small>
                  </td>
                  <td>
                    <div class="actions">
                      <button
                        :disabled="busy || data.Config.Mode === 'off' || r.disabled || (!!r.skipArt && runKind === 'pelican')"
                        @click="run([r.a.ID], r.model)"
                      >
                        立即检测
                      </button>
                      <select
                        aria-label="调度操作"
                        :disabled="busy"
                        @change="manage($event, r.a.ID, r.model)"
                      >
                        <option value="">管理</option>
                        <option value="hold">停此模型</option>
                        <option value="wide">停整个账号</option>
                        <option value="release">解除此模型限制</option>
                        <option value="all">解除账号全部质量限制</option>
                      </select>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-if="!rows.length" class="empty">没有符合条件的 OpenAI 账号。</p>
        </section>
        <section v-else class="panel">
          <div class="bar">
            <div class="actions">
              <select v-model.number="filter.account">
                <option :value="0">全部账号</option>
                <option v-for="a in data.Accounts" :key="a.ID" :value="a.ID">#{{ a.ID }} {{ a.Name }}</option>
              </select>
              <select v-model="filter.model">
                <option value="">全部模型</option>
                <option v-for="name in models" :key="name">{{ name }}</option>
              </select>
              <select v-if="tab === '检测记录'" v-model="filter.kind">
                <option value="">全部检测</option>
                <option v-for="k in ['fingerprint', 'pelican', 'exam']" :key="k" :value="k">
                  {{ kinds[k] }}
                </option>
              </select>
            </div>
            <div class="actions">
              <button
                v-for="d in tab === '鹈鹕作品' ? [1, 2] : [1, 7, 30]"
                :key="d"
                :aria-pressed="filter.days === d"
                @click="filter.days = d"
              >
                {{ d <= 2 ? d * 24 + ' 小时' : d + ' 天' }}
              </button>
            </div>
          </div>
          <template v-if="tab === '检测记录'">
            <div class="trend" v-if="data.Trend.length">
              <div
                v-for="point in data.Trend"
                :key="point.Day"
                :title="
                  time(point.Day) +
                  ' · 共 ' +
                  point.Total +
                  ' 次 · 指纹异常 ' +
                  point.Mismatch +
                  ' · 明显错误 ' +
                  point.Broken +
                  ' · 均分 ' +
                  point.Average.toFixed(1)
                "
              >
                <i :style="{ height: (100 * (point.Broken + point.Mismatch)) / peak + '%' }" />
                <i :style="{ height: (100 * (point.Total - point.Broken - point.Mismatch)) / peak + '%' }" />
              </div>
            </div>
            <p>
              检测 {{ totals.count }} 次 · 指纹不匹配 {{ totals.mismatch }} 次 · 明显错误
              {{ totals.broken }} 次 · 鹈鹕均分 {{ totals.avg }}。红色表示不匹配或明显错误，悬停查看时段数据。
            </p>
            <div class="scroll">
              <table>
                <thead>
                  <tr>
                    <th>完成时间 / 批次</th>
                    <th>账号 / 模型</th>
                    <th>项目</th>
                    <th>结果</th>
                    <th>判定依据</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="r in data.History" :key="r.ID">
                    <td>
                      {{ time(r.Created) }}
                      <small v-if="r.Planned">计划 {{ time(r.Planned) }}</small>
                      <small v-if="r.Started">开始 {{ time(r.Started) }}</small>
                      <small>批次 {{ r.Batch.slice(0, 8) }}</small>
                    </td>
                    <td>
                      #{{ r.Account }} {{ names.get(r.Account) }}<small>{{ r.Model }}</small>
                    </td>
                    <td>
                      {{ kinds[r.Kind] }}<small>{{ r.Version }}</small>
                    </td>
                    <td>
                      <b :class="tone(label(r))">{{ label(r) }}</b>
                      <template v-if="r.Kind === 'fingerprint'">
                        <small v-if="r.Prediction">{{ r.Expected }} → {{ fingerprintCandidate(r) }}</small>
                        <small v-if="r.Prediction || r.Verdict === 'uncertain'">{{ fingerprintEvidence(r) }}</small>
                      </template>
                      <small v-if="r.Judge || r.Verdict === 'graded'">
                        <template v-if="r.Verdict === 'graded'">{{ r.Score }} 分 · </template>
                        {{ judgeLabel(r) }}
                      </small>
                      <small v-if="r.Kind === 'exam'">{{ r.Parts?.join(' / ') }}</small>
                    </td>
                    <td class="notes">
                      {{ r.Reason }}<small>{{ r.Evidence }}</small>
                      <details v-if="r.Checks?.length" class="mt-2">
                        <summary>评分细节</summary>
                        <QualityGradeChecks :result="r" />
                      </details>
                      <small v-if="r.HasWork">{{ publicationLabel(r) }}</small>
                      <small v-if="r.GradeRetry">{{ r.GradeRetry }}</small>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </template>
          <template v-else>
            <p>
              只对指纹有效的作品排名，分数不影响调度。作品存放在数据库，48 小时后自动删除，检测分数单独保留。当前占用
              {{ (data.Bytes / 1048576).toFixed(1) }} MB。
            </p>
            <div class="previews">
              <article v-for="r in works" :key="r.ID">
                <QualityVideo
                  v-if="r.Video" :key="r.NativePlayback ? 'native' : 'legacy'"
                  :ref="el => trackPlayer(r.ID, el)" :id="r.ID" admin
                />
                <div class="space-y-3 p-4">
                  <div class="bar">
                    <strong>{{ r.Model }} · #{{ r.Account }}</strong
                    ><b :class="tone(label(r))">{{ label(r) }} {{ r.Verdict === 'graded' ? r.Score : '' }}</b>
                  </div>
                  <small
                    >{{ time(r.Created) }} · {{ publicationLabel(r) }} · 批次 {{ r.Batch.slice(0, 8) }} · {{ r.Version }}</small
                  >
                  <p>{{ r.Reason }}</p>
                  <small v-if="r.GradeRetry">{{ r.GradeRetry }}</small>
                  <small v-if="r.Judge && !r.Parts">{{ judgeLabel(r) }}</small>
                  <details v-if="r.Parts">
                    <summary>评分明细 · {{ judgeLabel(r) }}</summary>
                    <p>{{ r.Evidence }}</p>
                    <QualityGradeChecks
                      v-if="r.Checks?.length" :result="r" :playable="r.Video"
                      @seek="players.get(r.ID)?.reviewFrame($event)"
                    />
                    <div v-else>
                      <div v-for="(score, i) in r.Parts" :key="i" class="bar">
                        {{ r.References?.length ? rubric[i] : parts[i] }}
                        <b>{{ score }} / {{ r.References?.length ? maxima[i] : limits[i] }}</b>
                      </div>
                    </div>
                    <div v-if="r.References?.length" class="references">
                      <strong>本轮对照作品</strong>
                      <small v-for="(ref, i) in r.References" :key="ref.ID">
                        图 {{ i + 1 }} · {{ grades[ref.Grade] }} · {{ referenceName(ref) }}
                      </small>
                    </div>
                  </details>
                  <div class="actions">
                    <button
                      v-if="r.Published || (r.Verdict === 'graded' && r.Video && ['manual', 'winner'].includes(r.Selection || 'manual'))"
                      @click="action({ Action: r.Published ? 'hide' : 'publish', ID: r.ID })"
                    >
                      {{ r.Published ? '隐藏' : '展示' }}
                    </button>
                    <button @click="download(r.ID)">下载 HTML</button>
                    <button
                      @click="
                        action({ Action: 'delete', ID: r.ID }, '永久删除这份作品及其视频、封面和源码？')
                      "
                    >
                      删除
                    </button>
                  </div>
                </div>
              </article>
            </div>
          </template>
          <p v-if="tab === '检测记录' ? !data.History.length : !works.length" class="empty">
            当前条件下暂无记录
          </p>
          <div class="actions mt-4">
            <button :disabled="!pages.length" @click="pages.pop()">上一页</button>
            <button
              :disabled="data.History.length < 100"
              @click="pages.push(data.History[data.History.length - 1].ID)"
            >
              下一页
            </button>
          </div>
        </section>
      </template>
    </main>
  </AppLayout>
</template>

<script setup lang="ts">
import { type ComponentPublicInstance, computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import QualityVideo from '@/components/common/QualityVideo.vue'
import Toggle from '@/components/common/Toggle.vue'
import { useAppStore } from '@/stores/app'
import QualitySettings from './QualitySettings.vue'
import QualityGradeChecks from './QualityGradeChecks.vue'
import apiClient from '@/api/client'
import {
  qualityTime as time,
  qualityMedia,
  type Entry,
  type QualityConfig,
  type QualityData,
  type QualityResult
} from '@/api/quality'

const players = new Map<number, InstanceType<typeof QualityVideo>>()
function trackPlayer(id: number, el: Element | ComponentPublicInstance | null) {
  if (el) players.set(id, el as InstanceType<typeof QualityVideo>)
  else players.delete(id)
}

const appStore = useAppStore()
const tabs = ['账号检测', '检测记录', '鹈鹕作品', '参考作品', '设置']
const tab = ref(tabs[0])
const kinds: Record<string, string> = {
  fingerprint: 'Dubias 指纹',
  pelican: '鹈鹕测试',
  exam: '历史评分考核',
  manual: '人工停调'
}
const modes: Record<string, string> = { off: '关闭', observe: '仅检测', auto: '自动管理' }
const grades: Record<string, string> = {
  excellent: '优秀 · 90–100',
  average: '一般 · 60–79',
  broken: '明显错误 · 0–39'
}
const origins: Record<string, string> = { scheduled: '定时检测', all: '检测全部', spot: '单号或所选检测' }
const rubric = ['鹈鹕形态及身体结构', '自行车结构', '骑行姿势', '双脚与踏板联动', '车轮旋转及协调', '动画流畅性', '画面美观及细节', '整体完成度']
const maxima = [15, 15, 15, 20, 10, 10, 10, 5]
function referenceName(v: { ID: number; Title: string }) {
  return v.ID < 0 ? '原始基准' : '#' + v.ID + ' ' + v.Title
}
const parts = [
  '页面呈现',
  '鹈鹕形态',
  '自行车结构',
  '骑行姿势',
  '踏板联动',
  '车轮运动',
  '整体协调',
  '画面完整'
]
const limits = [10, 15, 15, 15, 20, 10, 10, 5]
const grade = ref('excellent')
const uploadVersion = ref(0)
const data = ref<QualityData>()
const message = ref('')
const busy = ref(false)
const failed = ref(false)
const search = ref('')
const model = ref('')
const status = ref('')
const selected = ref<number[]>([])
const runKind = ref('')
const pages = ref<number[]>([])
const filter = reactive({ model: '', account: 0, kind: '', days: 1 })
const names = computed(() => new Map(data.value?.Accounts.map((a) => [a.ID, a.Name])))
const models = computed(() => [
  ...new Set([
    ...(data.value?.Config.Models.map((m) => m.Model) || []),
    ...(data.value?.States.map((s) => s.Model).filter((m) => m !== '*') || [])
  ])
])
const works = computed(() => data.value?.History.filter((v) => v.HasWork) || [])
const peak = computed(() => Math.max(1, ...(data.value?.Trend.map((p) => p.Total) || [])))
const totals = computed(() => {
  let count = 0,
    mismatch = 0,
    broken = 0,
    sum = 0,
    n = 0
  for (const p of data.value?.Trend || []) {
    count += p.Total
    mismatch += p.Mismatch
    broken += p.Broken
    sum += p.Graded * p.Average
    n += p.Graded
  }
  return { count, mismatch, broken, avg: n ? (sum / n).toFixed(1) : '—' }
})
function publicationLabel(r: Entry) {
  if (r.Selection === 'cancelled') return '批次已取消 · 未发布'
  if (r.Selection === 'ineligible') return '当前指纹或调度限制 · 已隐藏'
  if (r.Published) return r.Selection === 'winner' ? '本轮最高分 · 已发布' : '已发布'
  if (r.Selection === 'pending') return '整轮未结束 · 未发布'
  if (r.Selection === 'winner') return '本轮最高分 · 已隐藏'
  if (r.Selection === 'other') return '未入选'
  return '未发布'
}
function judgeLabel(r: QualityResult) {
  return (r.GradeRetry ? '重评账号' : '评分账号') + ' #' + r.Judge + (r.JudgeModel ? ' · ' + r.JudgeModel : '')
}
function fingerprintCandidate(r: QualityResult) {
  if (r.Verdict !== 'uncertain') return r.Prediction
  const relation = {
    same: '与期望模型相同',
    upgrade: '按排序可向上兼容',
    weaker: '排序更低，不向上兼容',
    unranked: '未同时列入排序，不向上兼容'
  }
  return '最像 ' + r.Prediction + (r.Comparison ? ' · ' + relation[r.Comparison] : '')
}
function fingerprintEvidence(r: QualityResult) {
  const items = [r.Valid + '/3']
  if (r.Prediction && (r.Comparison || r.Confidence > 0)) {
    const rounded = r.Confidence.toFixed(1)
    const value = r.Threshold && r.Confidence < r.Threshold && Number(rounded) >= r.Threshold
      ? '低于 ' + r.Threshold
      : rounded
    items.unshift('置信度 ' + value + '%')
  }
  items.push(r.Threshold ? '门槛 ' + r.Threshold + '%' : '当时门槛未记录')
  return items.join(' · ')
}
function label(r?: QualityResult) {
  if (!r) return '未检测'
  if (r.Kind === 'pelican' && r.Judge && r.Verdict === 'error') return '评分未完成'
  if (r.Verdict === 'uncertain' && r.Comparison && r.Threshold && r.Confidence < r.Threshold)
    return '低于门槛'
  if (r.Verdict === 'match' && r.Upgraded) return '向上兼容'
  if (r.Verdict === 'graded')
    return r.Score >= 90
      ? '优秀'
      : r.Score >= 80
        ? '良好'
        : r.Score >= 60
          ? '一般'
          : r.Score >= 40
            ? '较差'
            : '明显错误'
  const labels: Record<string, string> = {
    match: '匹配',
    mismatch: '不匹配',
    failed: '考核未通过',
    passed: '考核通过',
    error: '检测失败',
    unsupported: '未收录',
    uncertain: '待复核',
    waiting: '无可用评分账号',
    skipped: '已跳过'
  }
  return labels[r.Verdict] || r.Verdict
}
function tone(text: string) {
  if (['不匹配', '明显错误', '已停调', '考核未通过'].includes(text)) return 'danger'
  if (['较差', '一般', '未停调', '待复核', '检测失败', '评分未完成', '低于门槛'].includes(text)) return 'warn'
  return ['匹配', '向上兼容', '优秀', '良好', '正常', '考核通过'].includes(text) ? 'ok' : ''
}
const metrics = computed(() => {
  const d = data.value!
  const paused = d.States.filter((s) => s.Blocked)
  return [
    ['OpenAI 账号', d.Accounts.length, '含原有调度限制'],
    ['质量停调', new Set(paused.map((v) => v.Account)).size, paused.length + ' 个停调原因'],
    ['指纹不匹配', d.States.filter((v) => v.Verdict === 'mismatch').length, '最新检测结果'],
    ['明显错误', d.States.filter((v) => v.Verdict === 'graded' && v.Score < 40).length, '最新鹈鹕评分'],
    ['今日请求', d.Requests, '上限 ' + d.Config.Limit + ' 次']
  ] as const
})
const rows = computed(() => {
  const d = data.value
  if (!d) return []
  const byID = new Map<number, typeof d.States>()
  for (const state of d.States) {
    if (!byID.has(state.Account)) byID.set(state.Account, [])
    byID.get(state.Account)?.push(state)
  }
  return d.Accounts.filter((a) =>
    ('#' + a.ID + ' ' + a.Name).toLowerCase().includes(search.value.toLowerCase())
  )
    .flatMap((a) => {
      const rule =
        d.Config.Rules.find((r) => r.Account === a.ID) ||
        d.Config.Rules.find((r) => r.Group && a.Groups?.includes(r.Group))
      const states = byID.get(a.ID) || []
      const list = rule?.Models?.length ? rule.Models : d.Config.Models.map((m) => m.Model)
      const held = states.filter((s) => s.Blocked || s.Reduced)
      const all = new Set([...list, ...held.map((s) => s.Model).filter((m) => m !== '*')])
      return [...all]
        .filter((m) => !model.value || model.value === m)
        .map((m) => {
          const fp = states.find((s) => s.Model === m && s.Kind === 'fingerprint')
          const art = states.find((s) => s.Model === m && s.Kind === 'pelican')
          const holds = held.filter((s) => s.Model === m || s.Wide)
          const disabled = !!rule?.Disabled || !list.includes(m)
          const heldNow = holds.some((h) => h.Blocked)
          const recheck = !!fp && (fp.Blocked || ['error', 'uncertain', 'mismatch'].includes(fp.Verdict))
          const expired = Date.parse(fp?.GradeUntil || fp?.Next || '') <= Date.now()
          const skipArt = fp?.Verdict === 'mismatch' ? '指纹不匹配'
            : heldNow ? '停调尚未解除'
              : fp?.Verdict !== 'match' ? '等待指纹通过'
                : expired ? '指纹已过期' : ''
          const current = heldNow ? '已停调'
            : !a.Available ? '原有限制'
              : disabled ? '不检测'
                : !fp?.Verdict ? '未检测'
                  : recheck || skipArt ? '未停调' : '正常'
          let statusNote = ''
          if (current === '未停调') {
            statusNote = fp?.Verdict === 'mismatch'
              ? fp.Reason?.includes('批量保护') ? '触发批量保护，未新增停调'
                : d.Config.Mode === 'observe' ? '仅检测模式' : '无生效的指纹停调'
              : recheck ? '等待指纹复检' : skipArt
          }
          const fpPlan = disabled || (!fp?.Blocked && (rule?.Fingerprint ?? d.Config.Fingerprint) === 0)
            ? '定时关闭' : time(fp?.Next)
          const artPlan = disabled || (rule?.Pelican ?? d.Config.Pelican) === 0
            ? '定时关闭' : skipArt ? '等待指纹恢复' : time(art?.Next)
          const interval = (v: number) => (!v ? '关闭' : v % 60 === 0 ? v / 60 + 'h' : v + 'min')
          const frequency = disabled
            ? '不检测'
            : interval(rule?.Fingerprint ?? d.Config.Fingerprint) +
              ' / ' +
              interval(rule?.Pelican ?? d.Config.Pelican)
          const peers =
            art?.Verdict === 'graded'
              ? d.Accounts.filter((p) => p.ID !== a.ID && p.Groups?.some((id) => a.Groups?.includes(id)))
                  .map(
                    (p) =>
                      byID
                        .get(p.ID)
                        ?.find(
                          (s) =>
                            s.Model === m &&
                            s.Kind === 'pelican' &&
                            s.Verdict === 'graded' &&
                            s.Version === art.Version
                        )?.Score
                  )
                  .filter((n): n is number => n != null)
              : []
          const peer = peers.length ? (peers.reduce((sum, v) => sum + v, 0) / peers.length).toFixed(1) : '—'
          return { a, model: m, fp, art, skipArt, recheck, statusNote, fpPlan, artPlan, holds, status: current, disabled, frequency, peer }
        })
    })
    .filter((r) => !status.value || r.status === status.value)
})
const ids = computed(() => [...new Set(rows.value.filter((r) => !r.disabled).map((r) => r.a.ID))])
const targets = computed(() =>
  ids.value.filter((id) => !selected.value.length || selected.value.includes(id))
)
const allSelected = computed(
  () => ids.value.length > 0 && ids.value.every((id) => selected.value.includes(id))
)
function selectAll() {
  selected.value = allSelected.value ? [] : ids.value
}
function detail(id: number, m: string) {
  filter.account = id
  filter.model = m
  filter.kind = ''
  tab.value = '检测记录'
}
let seq = 0
function report(e: unknown) {
  failed.value = true
  message.value = (e as Error)?.message || '操作失败，请重试'
}
async function load() {
  const version = ++seq
  const params = {
    ...filter,
    days: tab.value === '鹈鹕作品' ? filter.days : filter.days,
    kind: tab.value === '鹈鹕作品' ? 'pelican' : filter.kind,
    before: pages.value[pages.value.length - 1] || 0
  }
  try {
    const result = await apiClient.get<QualityData>('/admin/quality', { params })
    if (version === seq) {
      data.value = result.data
      if (failed.value) message.value = ''
      failed.value = false
    }
  } catch (e) {
    if (version === seq) report(e)
  }
}
async function setVisibility(enabled: boolean) {
  if (busy.value || !data.value) return
  busy.value = true
  ++seq // Ignore any dashboard read that started before this change.
  try {
    const result = await apiClient.put<{ enabled: boolean }>('/admin/quality/visibility', { enabled })
    data.value.GalleryEnabled = result.data.enabled
    failed.value = false
    message.value = result.data.enabled
      ? '用户端降智监测已开启，仅展示标记为「用户可见」的模型。'
      : '已隐藏用户端入口并关闭作品访问，后台监测不受影响。'
    if (appStore.cachedPublicSettings) appStore.cachedPublicSettings.quality_gallery_enabled = result.data.enabled
    await appStore.fetchPublicSettings(true)
  } catch (error) {
    report(error)
  } finally {
    busy.value = false
  }
}
async function action(body: object, confirmation = '', put = false) {
  if (busy.value || (confirmation && !window.confirm(confirmation))) return
  busy.value = true
  try {
    await apiClient.request({
      url: '/admin/quality',
      method: put ? 'put' : 'post',
      data: body,
      headers: body instanceof FormData ? { 'Content-Type': 'multipart/form-data' } : {},
      timeout: 65000
    })
    failed.value = false
    message.value = put
      ? '设置已保存。'
      : (body as { Action?: string }).Action === 'run'
        ? '任务已加入检测队列。'
        : '操作成功。'
    if (body instanceof FormData) uploadVersion.value++
    await load()
  } catch (e) {
    report(e)
  } finally {
    busy.value = false
  }
}
function save(config: QualityConfig, revision: number) {
  const confirmation =
    config.Mode === 'auto'
      ? '启用自动管理后，明确异常的模型将停止调度。确认保存？'
      : data.value?.Config.Mode === 'auto'
        ? '确认退出自动管理并解除自动质量限制？'
        : ''
  void action({ Config: config, Revision: revision }, confirmation, true)
}
function run(accounts: number[], m: string, all = false) {
  void action(
    { Action: 'run', Accounts: accounts, Model: m, Kind: runKind.value, All: all },
    accounts.length > 1 ? '确认消耗额度检测 ' + accounts.length + ' 个账号？' : ''
  )
}
function manage(event: Event, id: number, m: string) {
  const el = event.target as HTMLSelectElement
  const op = el.value
  const text = el.selectedOptions[0].text
  el.value = ''
  if (!op) return
  void action(
    {
      Action: ['release', 'all'].includes(op) ? 'release' : 'hold',
      Accounts: [id],
      Model: op === 'all' ? '' : m,
      Wide: op === 'wide'
    },
    '#' + id + ' · ' + m + ' · ' + text + '？'
  )
}
async function download(id: number) {
  try {
    const link = document.createElement('a')
    link.href = await qualityMedia(id, 'html', true)
    link.download = 'pelican-' + id + '.html'
    link.click()
    window.setTimeout(() => URL.revokeObjectURL(link.href), 5000)
  } catch (e) {
    report(e)
  }
}
function upload(e: Event, g: string, id?: number) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  input.value = ''
  const form = new FormData()
  form.append('file', file)
  form.append('grade', g)
  if (id) form.append('id', String(id))
  void action(form)
}
watch(tab, () => {
  if (tab.value === '鹈鹕作品') filter.days = 2
  else if (filter.days === 2) filter.days = 1
})
watch(
  [filter, tab],
  () => {
    pages.value = []
    message.value = ''
    void load()
  },
  { deep: true }
)
watch(
  () => pages.value.length,
  () => void load()
)
watch([search, model, status], () => {
  selected.value = []
})
let timer: number
onMounted(() => {
  void load()
  timer = window.setInterval(() => {
    if (!document.hidden && !busy.value && tab.value !== '设置' && !pages.value.length) void load()
  }, 30000)
})
onUnmounted(() => window.clearInterval(timer))
</script>

<style>
.quality {
  --line: #e1e6ea;
  --paper: white;
  --hint: #617082;
  --fg: #192838;
  --accent: #087866;
  --soft: #e7f7f2;
  color: var(--fg);
  font-size: 14px;
  font-variant-numeric: tabular-nums;
}
.dark .quality {
  --line: #334155;
  --paper: #141e2e;
  --hint: #a0aec0;
  --fg: #eef4f8;
  --accent: #55dbbe;
  --soft: #173d3a;
}
.quality .panel {
  padding: 20px;
  border: 1px solid var(--line);
  background: var(--paper);
  border-radius: 16px;
  min-width: 0;
}
.quality .bar,
.quality .actions,
.quality .line {
  display: flex;
  gap: 10px;
  align-items: center;
  flex-wrap: wrap;
}
.quality .bar {
  justify-content: space-between;
}
.quality .cycle {
  padding: 0 4px;
  font-size: 13px;
  color: var(--hint);
}
.quality .cycle strong {
  color: var(--fg);
}
.quality .cycle progress {
  flex: 1 1 120px;
  height: 8px;
  appearance: none;
  border: 0;
  border-radius: 4px;
  overflow: hidden;
  background-color: var(--line);
  accent-color: var(--accent);
}
.quality .cycle progress::-webkit-progress-bar {
  background-color: var(--line);
}
.quality .cycle progress::-webkit-progress-value {
  background-color: var(--accent);
}
.quality .cycle progress::-moz-progress-bar {
  background-color: var(--accent);
}
.quality .references {
  padding: 10px 0;
  overflow-wrap: anywhere;
  border-block: 1px solid var(--line);
}
.quality .metrics {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
  gap: 20px;
}
.quality .metrics strong {
  display: block;
  font:
    600 29px/1.5 ui-monospace,
    monospace;
}
.quality .metrics div {
  border-left: 3px solid var(--line);
  padding-left: 16px;
}
.quality .metrics div:first-child {
  border-color: var(--accent);
}
.quality h2 {
  font-weight: 650;
  font-size: 17px;
}
.quality small,
.quality p {
  display: block;
  color: var(--hint);
  line-height: 1.65;
  font-size: 13px;
  margin: 5px 0 0;
}
.quality .fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 205px), 1fr));
  gap: 16px;
  margin: 16px 0;
}
.quality .line {
  padding: 16px 0;
  border-bottom: 1px solid var(--line);
  align-items: end;
}
.quality .line label:not(.check) {
  flex: 1 1 135px;
}
.quality label:not(.check, .upload) {
  display: grid;
  gap: 6px;
}
.quality .check {
  display: flex;
  align-items: center;
  gap: 7px;
  min-height: 36px;
}
.quality button:not([role='switch']),
.quality .upload,
.quality input:not([type='checkbox'], [type='file']),
.quality select,
.quality textarea {
  max-width: 100%;
  min-width: 0;
  padding: 8px 12px;
  line-height: 1.4;
  background: var(--paper);
  border: 1px solid var(--line);
  border-radius: 9px;
  font-size: 13px;
  color: inherit;
}
.quality input[type='checkbox'] {
  accent-color: #087866;
}
.quality textarea {
  width: 100%;
}
.quality button,
.quality summary,
.quality .upload {
  cursor: pointer;
}
.quality button:disabled {
  opacity: 0.5;
  cursor: default;
}
.quality .primary {
  color: white;
  background: #087866;
  border-color: #087866;
}
.quality .tabs {
  gap: 4px;
  border-bottom: 1px solid var(--line);
  padding-bottom: 10px;
}
.quality .tabs button,
.quality .link {
  border: 0;
  background: none;
  font-size: 14px;
  font-weight: 550;
}
.quality .link {
  padding: 0;
  color: var(--accent);
}
.quality button[aria-pressed='true'],
.quality button:not([role='switch']):enabled:hover,
.quality .upload:hover {
  background: var(--soft);
  color: var(--accent);
}
.quality .scroll {
  overflow: auto;
  margin-top: 18px;
}
.quality table {
  width: 100%;
  text-align: left;
  white-space: nowrap;
}
.quality td,
.quality th {
  padding: 13px 14px;
  border-bottom: 1px solid var(--line);
}
.quality th {
  color: var(--hint);
  font-size: 12px;
  font-weight: 600;
}
.quality .monitor-table {
  table-layout: fixed;
  min-width: 950px;
  white-space: normal;
  overflow-wrap: anywhere;
}
.quality .monitor-table :is(th, td) {
  padding-inline: clamp(6px, 0.6vw, 14px);
}
.quality .monitor-table th:first-child {
  width: 38px;
}
.quality .monitor-table th:nth-child(2) {
  width: 18%;
}
.quality .monitor-table th:nth-child(3) {
  width: 14%;
}
.quality .monitor-table th:nth-child(4) {
  width: 21%;
}
.quality .monitor-table th:nth-child(5) {
  width: 16%;
}
.quality .monitor-table th:last-child {
  width: 155px;
}
.quality .monitor-table .link {
  text-align: left;
}
.quality .monitor-table .actions > * {
  width: 100%;
}
.quality .notes {
  white-space: normal;
  min-width: 260px;
  overflow-wrap: anywhere;
}
.quality .ok {
  color: var(--accent);
}
.quality .danger {
  color: #dc4141;
}
.quality .warn {
  color: #b6740b;
}
.quality .previews {
  margin-top: 20px;
  display: grid;
  gap: 16px;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 330px), 1fr));
}
.quality article {
  border: 1px solid var(--line);
  border-radius: 14px;
  overflow: hidden;
}
.quality .empty {
  padding: 52px 0;
  text-align: center;
}
.quality .trend {
  height: 120px;
  margin: 22px 0;
  border-bottom: 1px solid var(--line);
  display: flex;
  align-items: end;
  gap: 5px;
}
.quality .trend div {
  flex: 1;
  max-width: 50px;
  height: 100%;
  display: flex;
  flex-direction: column;
  justify-content: end;
}
.quality .trend i {
  background: var(--accent);
}
.quality .trend i:first-child {
  background: #e26b62;
}
@media (max-width: 640px) {
  .quality .panel {
    padding: 14px;
  }
  .quality .metrics {
    grid-template-columns: 1fr 1fr;
    gap: 12px;
  }
  .quality .metrics div {
    padding-left: 9px;
  }
}
</style>
