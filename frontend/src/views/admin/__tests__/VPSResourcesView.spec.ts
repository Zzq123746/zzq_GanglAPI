import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import VPSResourcesView from '../VPSResourcesView.vue'

const { getVPSResources } = vi.hoisted(() => ({ getVPSResources: vi.fn() }))
vi.mock('@/api/admin/vpsResources', () => ({ getVPSResources }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
enableAutoUnmount(afterEach)
const at = '2026-12-31T08:00:00Z'
const check = { at, days: 60, failed: false }
const data = { quality: check, requests: check, audit: check }
const report = {
  checked_at: at, alert_level: 'critical', protection: 'paused',
  disks: [{ roles: ['database', 'system'], free_bytes: 2 ** 30, total_bytes: 2 ** 34, usage_percent: 93.8 }],
  memory: { total_bytes: 0 }, sizes: { database: 0 }, images: '1.5GB',
  cleanup: { images: 0, backups: 0, backup_limit: 3 }, last_cleanup: { at, images: 3, backups: 1 }
}

describe('VPS 资源', () => {
  it('分开显示检查频率和保留期，缺少采集数据时仍可查看清理记录', async () => {
    getVPSResources.mockResolvedValueOnce({ ...data, report: null })
    const wrapper = mount(VPSResourcesView)
    await flushPromises()
    expect(wrapper.text()).toContain('无法确认磁盘是否安全')
    expect(wrapper.text()).not.toContain('正常')
    const rows = wrapper.findAll('tbody tr')
    expect(rows[0].text()).toContain('48 小时每分钟')
    expect(rows[1].text()).toContain('72 小时每分钟')
    expect(rows[2].text()).toContain('60 天约每 6 小时')
    expect(rows[3].text()).toContain('60 天每 24 小时')
  })

  it('标出保护、最近实际删除和历史数据，区分未采集与零占用', async () => {
    getVPSResources.mockResolvedValueOnce({ ...data, report }).mockResolvedValueOnce({
      ...data, report, stale: true, requests: { ...check, failed: true }, audit: { ...check, days: 0 }
    })
    const wrapper = mount(VPSResourcesView)
    await flushPromises()
    expect(wrapper.text()).toContain('1 GiB')
    expect(wrapper.text()).toContain('数据库、系统 共用此分区')
    expect(wrapper.text()).toContain('磁盘保护已生效')
    expect(wrapper.text()).toContain('本次无需删除')
    expect(wrapper.text()).toContain('3 个镜像、1 份备份')
    expect(wrapper.text()).toContain('0 B')
    expect(wrapper.text()).toContain('暂无数据')
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('数据待更新')
    expect(wrapper.text()).toContain('检查失败')
    expect(wrapper.text()).toContain('未开启清理')
  })
})
