import { mount } from '@vue/test-utils'
import { expect, it } from 'vitest'
import type { QualityConfig, QualityData } from '@/api/quality'
import QualitySettings from '../QualitySettings.vue'

const strong = 'gpt-6.3-astra'
const medium = 'gpt-6.2-astra'
const weak = 'gpt-6.2-sol'

function settings() {
  const data = {
    Config: {
      Mode: 'auto',
      Confidence: 90,
      Models: [strong, weak].map(Model => ({ Model, Label: '', Prompt: '', Effort: '', Public: true })),
      Rules: [{ Account: 1, Group: 0, Models: [weak], Fingerprint: 180, Pelican: 180, Disabled: false }]
    },
    Accounts: [{ ID: 1, Name: 'A' }],
    Groups: {},
    BankModels: [weak, medium, strong],
    Revision: 3
  } as unknown as QualityData
  return mount(QualitySettings, { props: { data, busy: false } })
}

it('uses a separate strongest-first order without requiring a judge configuration', async () => {
  const view = settings()
  expect(view.text()).not.toMatch(/候选账号|补充评分标准|评分模型|视觉评分/)
  expect(view.text()).toContain('当前严格匹配')
  expect(view.text()).not.toContain('恢复合格分数')
  expect(view.text()).toContain('自动调度只看 Dubias 指纹')
  const add = view.get('select[aria-label="添加指纹库模型"]')
  await add.setValue(weak)
  expect(view.get('button[type="submit"]').attributes('disabled')).toBeDefined()
  await add.setValue(strong)
  await add.setValue(medium)
  await view.get('[aria-label="上移 ' + strong + '"]').trigger('click')
  await view.get('[aria-label="下移 ' + weak + '"]').trigger('click')
  expect(view.text()).toContain('置信度至少 90%')
  expect(view.get('button[type="submit"]').attributes('disabled')).toBeUndefined()
  await view.get('form').trigger('submit')
  const [config, revision] = view.emitted('save')![0] as [QualityConfig, number]
  expect(revision).toBe(3)
  expect(config.FingerprintOrder).toEqual([strong, medium, weak])
  expect(config.Models.map(m => m.Model)).toEqual([strong, weak])
  expect(config.Rules[0].Models).toEqual([weak])
  expect(config).not.toHaveProperty('Judges')
  expect(config).not.toHaveProperty('JudgeModel')
  expect(config).not.toHaveProperty('Rubric')
  view.unmount()
})

it('keeps rules tied to the edited request model and preserves the separate Dubias order', async () => {
  const view = settings()
  await view.findAll('button').find(b => b.text() === '按上方顺序填入')!.trigger('click')
  const model = view.findAll('input[list="quality-bank-models"]')[1]
  await model.setValue('')
  await model.setValue(medium)
  await view.get('form').trigger('submit')
  const [config] = view.emitted('save')![0] as [QualityConfig]
  expect(config.Rules[0].Models).toEqual([medium])
  expect(config.FingerprintOrder).toEqual([strong, weak])
  expect(config.Models[1]).not.toHaveProperty('ruleKey')
  view.unmount()
})
