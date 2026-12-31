<template>
  <AppLayout>
    <main class="vps" :aria-busy="loading">
      <header class="spread">
        <div>
          <h1>VPS 资源</h1>
          <p>宿主机每 5 分钟检查一次<span v-if="report">，上次采集于 {{ stamp(report.checked_at) }}</span></p>
        </div>
        <button class="btn btn-secondary" :disabled="loading" @click="load">
          {{ loading ? '读取中…' : '刷新' }}
        </button>
      </header>
      <p v-if="failed" class="notice" role="alert">读取失败，请稍后刷新。{{ data ? '以下为上次读取的数据。' : '' }}</p>
      <p v-if="data && !report" class="notice" role="status">
        暂时没有宿主机数据，无法确认磁盘是否安全。请在 VPS 更新 GanglAPI 更新服务，确认 gangl-disk-guard.timer 正在运行。
      </p>
      <template v-if="report">
        <p v-if="data?.stale" class="notice" role="alert">
          采集已中断或超过 15 分钟未更新。以下为历史数据，请检查 VPS 上的 gangl-disk-guard.timer。
        </p>
        <section class="surface overview">
          <div class="storage">
            <div class="spread">
              <h2>{{ report.disks.length > 1 ? '空间最紧张的分区' : '磁盘空间' }}</h2>
              <strong :class="stale ? 'warning' : report.alert_level" role="status">
                {{ stale ? '数据待更新' : levelNames[report.alert_level] }}
              </strong>
            </div>
            <div v-for="disk in report.disks" :key="disk.roles.join()" class="disk">
              <div class="spread">
                <div>还剩 <b>{{ bytes(disk.free_bytes) }}</b><span> / 共 {{ bytes(disk.total_bytes) }}</span></div>
                <strong>已用 {{ disk.usage_percent }}%</strong>
              </div>
              <div class="track" aria-hidden="true">
                <i :style="{ width: disk.usage_percent + '%' }" :class="disk.usage_percent >= 90 ? 'critical' : disk.usage_percent >= 80 ? 'warning' : 'normal'" />
                <em v-for="tick in [85, 90]" :key="tick" :style="{ left: tick + '%' }" />
              </div>
              <p>{{ disk.roles.map(role => names[role] || role).join('、') }}{{ disk.roles.length > 1 ? ' 共用此分区' : '' }}</p>
            </div>
            <p v-if="report.summary" :class="report.alert_level">{{ report.summary }}</p>
            <div class="policy">
              <strong v-if="report.protection !== 'normal'" class="warning">
                {{ stale ? '上次保护状态' : '磁盘保护已生效' }} · {{ report.protection === 'paused' ? '已暂停质量检测、渠道自动探测及普通访问日志入库' : '已暂停鹈鹕作品生成和视频修复' }}
              </strong>
              <p v-else>磁盘用到 <strong>85%</strong> 时暂停鹈鹕生成，用到 <strong>90%</strong> 时再暂停指纹检测、渠道自动探测和普通访问日志入库。</p>
              <p>所有受监测分区降到 <strong>75% 以下</strong> 后自动恢复。过期清理始终运行。</p>
            </div>
          </div>
          <div class="host-clean">
            <h2>镜像与备份清理</h2>
            <strong :class="cleanupTone">{{ cleanupText }}</strong>
            <p v-if="report.cleanup.protected">另有 {{ report.cleanup.protected }} 份备份涉及恢复或无法确认完整性，已跳过。</p>
            <p v-if="report.last_cleanup">
              上次实际清理于 {{ stamp(report.last_cleanup.at) }}，删除 {{ removals(report.last_cleanup) }}。
            </p>
            <p v-else>暂未记录到实际删除。</p>
            <p class="rule">仅清理超过 {{ report.image_retention_days }} 天的本站闲置镜像。保留最近 {{ report.cleanup.backup_limit }} 份有效更新备份，另保留回滚和恢复所需文件。</p>
          </div>
        </section>

        <section class="surface details">
          <div>
            <h2>磁盘占用明细</h2>
            <dl>
              <div v-for="item in amounts" :key="item.label" class="spread">
                <dt>{{ item.label }} <span v-if="item.info">{{ item.info }}</span></dt>
                <dd>{{ item.amount }}</dd>
              </div>
            </dl>
            <p>数据库目录可能已包含 WAL，明细有重叠，请以顶部磁盘剩余空间为准。</p>
          </div>
          <div>
            <div class="spread">
              <h2>运行内存</h2>
              <strong v-if="report.memory.total_bytes && !stale" :class="report.memory.alert_level">
                {{ levelNames[report.memory.alert_level] }}
              </strong>
            </div>
            <template v-if="report.memory.total_bytes">
              <div class="ram">
                <div class="spread"><strong>当前可用</strong> <span>{{ bytes(report.memory.available_bytes) }} / {{ bytes(report.memory.total_bytes) }}</span></div>
                <div class="track" aria-hidden="true"><i :style="{width: (100 - 100 * report.memory.available_bytes / report.memory.total_bytes) + '%'}" :class="report.memory.alert_level" /></div>
                <p>内存已用 {{ Math.round(100 - 100 * report.memory.available_bytes / report.memory.total_bytes) }}%</p>
              </div>
              <div class="spread"><strong>交换空间（Swap）</strong>
                <span v-if="report.memory.swap_total_bytes">已用 {{ bytes(report.memory.swap_used_bytes) }} / {{ bytes(report.memory.swap_total_bytes) }}</span>
                <span v-else>未启用</span>
              </div>
              <p>内存不足时，系统可能使用磁盘上的交换空间。内存预警不会单独触发停检。</p>
            </template>
            <p v-else>未能读取内存用量。</p>
          </div>
        </section>
      </template>

      <section v-if="data" class="surface history">
        <h2>数据库自动清理</h2>
        <p>每次只清理已过期的内容。下表显示当前服务进程启动后的检查结果。</p>
        <table>
          <thead><tr><th>内容</th><th>保留多久</th><th>检查频率</th><th>上次检查</th><th>结果</th></tr></thead>
          <tbody>
            <tr v-for="row in checks" :key="row.name">
              <th scope="row">{{ row.name }}</th>
              <td data-key="保留多久">{{ row.period }}</td>
              <td data-key="检查频率">{{ row.frequency }}</td>
              <td data-key="上次检查">{{ row.check ? stamp(row.check.at) : '暂无记录' }}</td>
              <td data-key="结果">
                <strong v-if="row.check?.failed" class="critical">检查失败</strong>
                <span v-else-if="!row.check">等待检查</span>
                <span v-else-if="row.check.days === 0">未开启清理</span>
                <strong v-else class="normal">检查完成</strong>
              </td>
            </tr>
          </tbody>
        </table>
        <p>服务重启后，作品与检测记录立即检查一次，操作日志约 5 分钟后首次检查。数据库清理后腾出的空间可供新数据复用，磁盘占用可能不会立即下降。</p>
      </section>
    </main>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import { getVPSResources, type RetentionCheck, type VPSResources } from '@/api/admin/vpsResources'

const loading = ref(false)
const failed = ref(false)
const data = ref<VPSResources>()
const report = computed(() => data.value?.report)
const stale = computed(() => failed.value || data.value?.stale)
const names: Record<string, string> = { system: '系统', docker: 'Docker', database: '数据库', backups: '备份', application: '应用', redis: 'Redis', wal: 'WAL' }
const levelNames = { normal: '正常', warning: '需要关注', critical: '严重告警' }
const stamp = (at: string) => new Date(at).toLocaleString('zh-CN', { hour12: false })
function bytes(n?: number | null) {
  if (n == null) return '暂无数据'
  const unit = Math.min(4, Math.floor(Math.log2(Math.max(n, 1)) / 10))
  return Number((n / 1024 ** unit).toFixed(2)) + ' ' + ['B', 'KiB', 'MiB', 'GiB', 'TiB'][unit]
}
function removals(result: { images: number; backups: number }) {
  return [result.images && `${result.images} 个镜像`, result.backups && `${result.backups} 份备份`].filter(Boolean).join('、')
}
const cleanupTone = computed(() => {
  const c = report.value?.cleanup
  if (!c || stale.value || c.skipped) return 'muted'
  return c.image_error || c.backup_error ? 'warning' : 'normal'
})
const cleanupText = computed(() => {
  const c = report.value?.cleanup
  if (!c) return ''
  if (c.skipped) return '本次跳过，' + c.reason
  const errors = [c.image_error && '镜像清理失败', c.backup_error && '备份轮换失败'].filter(Boolean)
  if (errors.length) return errors.join('，') + '，请检查宿主机日志'
  return removals(c) ? '本次已删除 ' + removals(c) : '已检查，本次无需删除'
})
const amounts = computed(() => {
  const r = report.value
  if (!r) return []
  const status = r.postgres_running == null ? '状态未知' : r.postgres_running ? '容器运行中' : '容器已停止'
  return [
    { label: 'PostgreSQL 数据库', info: status, amount: bytes(r.sizes.database) },
    { label: '数据库写入日志', info: 'WAL', amount: bytes(r.sizes.wal) },
    { label: '更新备份', amount: bytes(r.sizes.backups) },
    { label: 'Docker 镜像', info: '全机', amount: r.images || '暂无数据' },
    { label: '应用数据', amount: bytes(r.sizes.application) },
    { label: 'Redis 持久化文件', amount: bytes(r.sizes.redis) },
    { label: '本站容器当前日志', amount: bytes(r.sizes.logs) }
  ]
})
function period(check: RetentionCheck | null) {
  if (!check || check.failed) return '待确认'
  return check.days ? check.days + ' 天' : '永久'
}
const checks = computed(() => {
  const d = data.value
  return d ? [
    { name: '鹈鹕作品及视频', period: '48 小时', frequency: '每分钟', check: d.quality },
    { name: '指纹与评分记录', period: '72 小时', frequency: '每分钟', check: d.quality },
    { name: 'API 请求记录', period: period(d.requests), frequency: '约每 6 小时', check: d.requests },
    { name: '管理员操作日志', period: period(d.audit), frequency: '每 24 小时', check: d.audit }
  ] : []
})

async function load() {
  if (loading.value) return
  loading.value = true
  try {
    data.value = await getVPSResources()
    failed.value = false
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}
let timer: ReturnType<typeof setInterval>
onMounted(() => {
  void load()
  timer = setInterval(() => { if (!document.hidden) void load() }, 60000)
})
onUnmounted(() => clearInterval(timer))
</script>

<style scoped>
.vps {
  --surface: #fff; --line: #dce5ec; --sub: #52657a; --ink: #14273b;
  --safe: #087a6b; --warn: #955500; --risk: #bb2748; --rail: #e0e9ef;
  margin-inline: auto;
  max-width: 1440px;
  color: var(--ink);
  font-size: 14px;
  font-variant-numeric: tabular-nums;
  line-height: 1.6;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 18px;
  padding-bottom: 32px;
}
:global(.dark .vps) {
  --surface: #141f2f; --line: #324459; --sub: #afbfd0; --ink: #eaf4fd;
  --safe: #2dd4bf; --warn: #fbbf24; --risk: #fb7185; --rail: #33475d;
}
h1 { font-weight: 700; font-size: 24px; }
h2 { font-size: 17px; font-weight: 650; }
p, span, .muted { color: var(--sub); }
p { margin-top: 6px; }
.normal { color: var(--safe); }
.warning { color: var(--warn); }
.critical { color: var(--risk); }
.notice { padding: 12px 16px; border-left: 3px solid currentColor; color: var(--warn); background: var(--surface); }
.spread { display: flex; justify-content: space-between; align-items: baseline; gap: 4px 16px; flex-wrap: wrap; }
header.spread { align-items: center; }
.surface { background: var(--surface); border: 1px solid var(--line); border-radius: 14px; }
.overview, .details { display: grid; grid-template-columns: minmax(0, 3fr) minmax(300px, 2fr); }
.surface > div, .history { padding: 22px 26px; }
.surface > div + div { border-left: 1px solid var(--line); }
.disk { margin-top: 12px; }
.disk b { font-size: clamp(24px, 2.6vw, 34px); letter-spacing: -.025em; }
.track { height: 14px; position: relative; background: var(--rail); border-radius: 4px; margin: 9px 0; overflow: hidden; }
.track i { display: block; height: 100%; background: currentColor; }
.track em { position: absolute; top: 0; bottom: 0; width: 2px; background: var(--surface); }
.policy, .rule { margin-top: 16px; border-top: 1px solid var(--line); padding-top: 12px; }
.policy strong { color: var(--ink); }
.policy .warning { color: var(--warn); }
.host-clean > strong { margin-top: 16px; display: block; font-size: 16px; }
dl { margin: 8px 0; }
dl > div { padding-block: 7px; }
dl > div + div, tbody tr { border-top: 1px solid var(--line); }
dt span { margin-left: 5px; font-size: 13px; }
dd { font-weight: 600; }
.ram { margin: 24px 0; }
.ram .track { height: 8px; }
table { width: 100%; margin: 14px 0; text-align: left; }
th, td { padding: 10px 12px 10px 0; }
tbody th { font-weight: 600; }
thead th { color: var(--sub); font-weight: 500; }
@media (max-width: 1050px) {
  .overview, .details { grid-template-columns: 1fr; }
  .surface > div + div { border-left: none; border-top: 1px solid var(--line); }
}
@media (max-width: 760px) {
  .surface > div, .history { padding: 16px; }
  thead { display: none; }
  table, tbody, tr, th { display: block; }
  tbody tr { padding: 10px 0; }
  th, td { padding: 3px 0; }
  td { display: flex; justify-content: space-between; flex-wrap: wrap; gap: 0 8px; }
  td::before { content: attr(data-key); color: var(--sub); }
}
</style>
