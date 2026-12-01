import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount, RouterLinkStub } from '@vue/test-utils'
import { reactive, nextTick } from 'vue'
import AppHeader from '../AppHeader.vue'

const { auth, app } = vi.hoisted(() => ({
  auth: { isAuthenticated: true, isAdmin: false, user: { role: 'user', email: 'user@example.test' } },
  app: { docUrl: '', contactInfo: '', cachedPublicSettings: { model_plaza_enabled: true, model_plaza_admin_only: false, model_plaza_require_auth: false } },
}))

vi.mock('@/stores', () => ({
  useAuthStore: () => reactive(auth),
  useAppStore: () => reactive(app),
  useOnboardingStore: () => ({}),
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => reactive(app) }))
vi.mock('@/stores/adminSettings', () => ({ useAdminSettingsStore: () => ({ customMenuItems: [] }) }))
vi.mock('@/composables/useInterfaceMode', () => ({ useInterfaceMode: () => ({ isAdminInterface: false }) }))
vi.mock('vue-router', () => ({ useRoute: () => ({ path: '/dashboard', meta: {} }), useRouter: () => ({}) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

enableAutoUnmount(afterEach)
beforeEach(() => {
  auth.isAuthenticated = true
  auth.isAdmin = false
  auth.user.role = 'user'
  Object.assign(app.cachedPublicSettings, { model_plaza_enabled: true, model_plaza_admin_only: false, model_plaza_require_auth: false })
})

function render() {
  return mount(AppHeader, { global: { stubs: {
    RouterLink: RouterLinkStub, AnnouncementBell: true, LocaleSwitcher: true, SubscriptionProgressMini: true,
  } } })
}

function hasPlaza(wrapper: ReturnType<typeof render>) {
  return wrapper.findAllComponents(RouterLinkStub).some(link => link.props('to')?.path === '/model-plaza')
}

describe('console Model Plaza visibility', () => {
  it('hides the entry for regular users when administrators-only is enabled, including after settings refresh', async () => {
    const wrapper = render()
    expect(hasPlaza(wrapper)).toBe(true)
    reactive(app).cachedPublicSettings.model_plaza_admin_only = true
    await nextTick()
    expect(hasPlaza(wrapper)).toBe(false)
    reactive(app).cachedPublicSettings.model_plaza_admin_only = false
    await nextTick()
    expect(hasPlaza(wrapper)).toBe(true)
  })

  it('hides the entry on the first render for regular users', () => {
    app.cachedPublicSettings.model_plaza_admin_only = true
    expect(hasPlaza(render())).toBe(false)
  })

  it('keeps the entry for administrators even in the user console', () => {
    app.cachedPublicSettings.model_plaza_admin_only = true
    auth.isAdmin = true
    auth.user.role = 'admin'
    expect(hasPlaza(render())).toBe(true)
  })

  it('hides the entry from administrators too when Model Plaza is disabled', () => {
    app.cachedPublicSettings.model_plaza_enabled = false
    auth.isAdmin = true
    auth.user.role = 'admin'
    expect(hasPlaza(render())).toBe(false)
  })
})
