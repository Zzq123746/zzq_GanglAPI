import { mount, type VueWrapper } from '@vue/test-utils'
import { nextTick } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import ApiRequestExample from '../ApiRequestExample.vue'
import ScrambleCode from '../ScrambleCode.vue'

vi.mock('vue-i18n', async original => ({
  ...await original<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

const source = 'curl "$BASE_URL/v1/responses" \\\n\t-H "Authorization: Bearer $API_KEY" \\\n\n  -d \'{\n    "input": "Hello, world."\n  }\'\n'
const frames = new Map<number, FrameRequestCallback>()
const observers: TestObserver[] = []
const wrappers: VueWrapper[] = []
let preference: MediaQueryList
let nextFrameId = 0

class TestObserver {
  readonly targets = new Set<Element>()
  observe = vi.fn((target: Element) => this.targets.add(target))
  unobserve = vi.fn((target: Element) => this.targets.delete(target))
  disconnect = vi.fn(() => this.targets.clear())

  constructor(readonly notify: IntersectionObserverCallback) {
    observers.push(this)
  }

  enter(target: Element) {
    this.notify([{ target, isIntersecting: true, intersectionRatio: 1 } as IntersectionObserverEntry], this as unknown as IntersectionObserver)
  }
}

async function frame(time: number) {
  const callbacks = [...frames.values()]
  frames.clear()
  callbacks.forEach(callback => callback(time))
  await nextTick()
}

function reveal(target: Element) {
  const observer = observers.find(item => item.targets.has(target))
  expect(observer).toBeDefined()
  observer!.enter(target)
  return observer!
}

async function render() {
  const wrapper = mount(ScrambleCode, { props: { text: source } })
  wrappers.push(wrapper)
  await nextTick()
  return wrapper
}

beforeEach(() => {
  nextFrameId = 0
  frames.clear()
  observers.length = 0
  vi.stubGlobal('IntersectionObserver', TestObserver)
  vi.stubGlobal('requestAnimationFrame', vi.fn((callback: FrameRequestCallback) => {
    frames.set(++nextFrameId, callback)
    return nextFrameId
  }))
  vi.stubGlobal('cancelAnimationFrame', vi.fn((id: number) => frames.delete(id)))
  preference = Object.assign(new EventTarget(), { matches: false }) as MediaQueryList
  vi.spyOn(window, 'matchMedia').mockReturnValue(preference)
})

afterEach(() => {
  wrappers.splice(0).forEach(wrapper => wrapper.unmount())
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('request code decoding', () => {
  it('keeps whitespace and the complete accessible code intact during real scramble frames', async () => {
    const wrapper = await render()
    const code = wrapper.get('code')
    const overlay = wrapper.get('.scramble-overlay')
    expect(code.element.textContent).toBe(source)
    expect(frames.size).toBe(0)

    const observer = reveal(overlay.element)
    expect(observer.unobserve).toHaveBeenCalledWith(overlay.element)
    await frame(0)
    await frame(360)

    const scrambled = overlay.element.textContent!
    expect(scrambled).not.toBe(source)
    expect(scrambled.length).toBe(source.length)
    for (let index = 0; index < source.length; index++) {
      if (/\s/.test(source[index])) expect(scrambled[index]).toBe(source[index])
    }
    expect(overlay.element.childElementCount).toBe(0)
    expect(overlay.attributes('aria-hidden')).toBe('true')
    expect(code.attributes('aria-hidden')).toBeUndefined()
    expect(code.element.textContent).toBe(source)
    expect(wrapper.classes()).toContain('is-playing')
  })

  it('restores the exact final example and stops requesting frames when decoding completes', async () => {
    const wrapper = await render()
    reveal(wrapper.get('.scramble-overlay').element)
    await frame(0)
    await frame(2100)

    expect(wrapper.get('code').element.textContent).toBe(source)
    expect(wrapper.get('.scramble-overlay').element.textContent).toBe(source)
    expect(wrapper.classes()).not.toContain('is-playing')
    expect(frames.size).toBe(0)
  })

  it('cancels animation work and disconnects its observer when unmounted mid-animation', async () => {
    const wrapper = await render()
    const overlay = wrapper.get('.scramble-overlay').element
    const observer = reveal(overlay)
    await frame(0)
    await frame(300)
    expect(frames.size).toBe(1)
    const lastFrame = overlay.textContent

    wrapper.unmount()
    wrappers.pop()
    expect(cancelAnimationFrame).toHaveBeenCalled()
    expect(observer.disconnect).toHaveBeenCalled()
    expect(frames.size).toBe(0)
    await frame(800)
    expect(overlay.textContent).toBe(lastFrame)
  })

  it('copies valid cURL during decoding and switches to static code when reduced motion is enabled', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    const wrapper = mount(ApiRequestExample)
    wrappers.push(wrapper)
    await nextTick()
    const original = wrapper.get('code').element.textContent
    reveal(wrapper.get('.scramble-overlay').element)
    await frame(0)
    await frame(350)
    expect(wrapper.get('.scramble-overlay').element.textContent).not.toBe(original)

    await wrapper.get('.landing-copy-button').trigger('click')
    expect(writeText).toHaveBeenCalledWith(original)

    Object.assign(preference, { matches: true })
    preference.dispatchEvent(Object.assign(new Event('change'), { matches: true }))
    await nextTick()
    expect(wrapper.findComponent(ScrambleCode).exists()).toBe(false)
    expect(wrapper.get('pre > code').element.textContent).toBe(original)
    expect(frames.size).toBe(0)
  })
})
