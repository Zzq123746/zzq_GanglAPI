import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import type { PurchaseOffer } from '@/types'
import PurchaseOfferFields from '../PurchaseOfferFields.vue'

describe('PurchaseOfferFields', () => {
  it('edits an independent subscription rate and clears it explicitly', async () => {
    const i18n = createI18n({ legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false })
    const wrapper = mount(PurchaseOfferFields, {
      global: { plugins: [i18n] },
      props: {
        normalRate: 1,
        'onUpdate:modelValue': (offer?: PurchaseOffer) => wrapper.setProps({ modelValue: offer })
      }
    })
    const toggle = wrapper.get('input[role=switch]')
    expect(wrapper.findAll('input')).toHaveLength(1)
    await toggle.setValue(true)
    const [start, end] = wrapper.findAll('input[type=datetime-local]')
    await start.setValue('2027-01-01T00:00')
    await end.setValue('2027-01-03T23:59')
    await wrapper.get('input[type=number]').setValue('0.8')
    expect(wrapper.props('modelValue')).toEqual({
      enabled: true, starts_at: '2026-12-31T16:00:00.000Z', ends_at: '2027-01-03T16:00:00.000Z', rate: 0.8
    })
    await toggle.setValue(false)
    expect(wrapper.props('modelValue')).toEqual({ enabled: false })
    wrapper.unmount()
  })
})
