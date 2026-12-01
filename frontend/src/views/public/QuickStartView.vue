<template>
  <div class="quickstart-page">
    <header class="quickstart-header">
      <RouterLink to="/home" class="quickstart-brand"><BrandMark :src="siteLogo" /><span class="brand-wordmark">{{ siteName }}</span><small>DEVELOPERS</small></RouterLink>
      <div class="quickstart-controls"><LocaleSwitcher text-only /><button class="experience-theme-toggle" :aria-label="isDark ? t('home.switchToLight') : t('home.switchToDark')" @click="toggleTheme"><Icon :name="isDark ? 'sun' : 'moon'" size="md" /></button></div>
    </header>
    <main class="quickstart-content">
      <RouterLink to="/home" class="quickstart-back"><Icon name="arrowLeft" size="sm" />{{ t('experience.backHome') }}</RouterLink>
      <div class="quickstart-layout" :class="{ 'has-outline': outline.length }">
        <aside v-if="outline.length" class="quickstart-sidebar">
          <h2 class="quickstart-outline-title">{{ t('siteContent.contents') }}</h2>
          <button type="button" class="quickstart-outline-toggle" :aria-expanded="outlineOpen" :aria-controls="outlineId" @click="outlineOpen = !outlineOpen">
            <span>{{ t('siteContent.contents') }}</span><Icon :name="outlineOpen ? 'chevronUp' : 'chevronDown'" size="sm" />
          </button>
          <nav :id="outlineId" ref="outlineNav" class="quickstart-outline" :class="{ 'is-open': outlineOpen }" :aria-label="t('siteContent.contents')">
            <ul>
              <li v-for="item in outline" :key="item.id">
                <a :href="`#${encodeURIComponent(item.id)}`" :style="{ '--outline-depth': item.depth }"
                  :class="{ 'outline-section': item.depth === 0 }" :aria-current="activeHeading === item.id ? 'location' : undefined"
                  @click="visitHeading($event, item.id)">{{ item.title }}</a>
              </li>
            </ul>
          </nav>
        </aside>
        <div ref="documentBody" class="quickstart-document">
          <div v-if="loading" role="status" class="quickstart-state">{{ t('siteContent.loading') }}</div>
          <div v-else-if="loadError" role="alert" class="quickstart-state">
            <p>{{ t('siteContent.loadFailed') }}</p><button type="button" class="btn btn-secondary" @click="loadContent">{{ t('siteContent.retry') }}</button>
          </div>
          <article v-else-if="docsContent.trim()" :aria-label="t('siteContent.readHere')" class="quickstart-imported" data-testid="imported-api-docs">
            <SiteMarkdown :content="docsContent" />
          </article>
          <template v-else>
            <p class="quickstart-kicker">DOCUMENTATION / QUICK START</p>
            <h1>{{ t('experience.guideTitle') }}</h1>
            <p class="quickstart-intro">{{ t('experience.guideIntro') }}</p>
            <ol class="quickstart-steps">
              <li v-for="(step, index) in steps" :key="step.title"><span>0{{ index + 1 }}</span><h2>{{ t(step.title) }}</h2><p>{{ t(step.description) }}</p></li>
            </ol>
            <section class="quickstart-prepare">
              <h2>{{ t('experience.guidePrepare') }}</h2><p>{{ t('experience.guidePrepareDescription') }}</p>
              <dl><div v-for="field in fields" :key="field.name"><dt><code>{{ field.name }}</code></dt><dd>{{ t(field.description) }}</dd></div></dl>
              <RouterLink to="/keys" class="quickstart-link">{{ t('experience.apiKeys') }}<Icon name="arrowRight" size="sm" /></RouterLink>
            </section>
            <section class="quickstart-example"><h2>{{ t('experience.guideExamples') }}</h2><ApiRequestExample /></section>
            <section class="quickstart-next"><h2>{{ t('experience.guideNext') }}</h2><p>{{ t('experience.guideNextDescription') }}</p><div><RouterLink to="/usage" class="quickstart-link">{{ t('experience.usageRecords') }}<Icon name="arrowRight" size="sm" /></RouterLink></div></section>
          </template>
        </div>
      </div>
    </main>
    <footer class="quickstart-footer">{{ siteName }} / {{ t('experience.footerSlogan') }}</footer>
  </div>
</template>

<script setup lang="ts">
import BrandMark from '@/components/brand/BrandMark.vue'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import { useEventListener, useResizeObserver } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { useTheme } from '@/composables/useTheme'
import { resolveSiteName } from '@/constants/branding'
import { sanitizeUrl } from '@/utils/url'
import SiteMarkdown from '@/components/common/SiteMarkdown.vue'
import ApiRequestExample from '@/components/brand/ApiRequestExample.vue'
import Icon from '@/components/icons/Icon.vue'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'

const { t, locale } = useI18n()
const { isDark, toggleTheme } = useTheme()
const appStore = useAppStore()
const siteName = computed(() => resolveSiteName(appStore.siteName))
const siteLogo = computed(() => sanitizeUrl(appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const docsContent = computed(() => appStore.cachedPublicSettings?.api_docs_content || '')
const loading = ref(true)
const loadError = ref(false)
const documentBody = ref<HTMLElement>()
const outlineNav = ref<HTMLElement>()
const outlineId = `docs-outline-${useId()}`
const outline = ref<Array<{ id: string; title: string; depth: number }>>([])
const outlineOpen = ref(false)
const activeHeading = ref('')
let headings: HTMLElement[] = []
let scrollFrame = 0

function updateActiveHeading() {
  scrollFrame = 0
  if (!headings.length) return
  const offset = window.matchMedia('(max-width: 960px)').matches ? 88 : 40
  let current = headings[0]
  for (const heading of headings) {
    if (heading.getBoundingClientRect().top > offset) break
    current = heading
  }
  if (window.scrollY > 0 && window.scrollY + window.innerHeight >= document.documentElement.scrollHeight - 2) {
    current = headings[headings.length - 1]
  }
  activeHeading.value = current.id
}

function scheduleActiveHeading() {
  if (!scrollFrame) scrollFrame = requestAnimationFrame(updateActiveHeading)
}

function scrollToHeading(id: string, smooth = false) {
  const heading = documentBody.value?.querySelectorAll<HTMLElement>('[id]')
  const target = Array.from(heading || []).find(item => item.id === id)
  if (!target) return
  target.scrollIntoView({ block: 'start', behavior: smooth && !window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'smooth' : 'instant' })
  target.focus({ preventScroll: true })
  activeHeading.value = id
}

function followHash() {
  let id: string
  try { id = decodeURIComponent(window.location.hash.slice(1)) } catch { return }
  if (id) scrollToHeading(id)
}

async function visitHeading(event: MouseEvent, id: string) {
  if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey || event.button !== 0) return
  event.preventDefault()
  outlineOpen.value = false
  if (window.location.hash !== `#${encodeURIComponent(id)}`) {
    window.history.pushState(window.history.state, '', `#${encodeURIComponent(id)}`)
  }
  await nextTick()
  scrollToHeading(id, true)
}

// Read sanitized, rendered headings so Markdown formatting and code blocks
// cannot introduce false entries. Duplicate titles receive distinct anchors.
watch([documentBody, docsContent, loading, loadError, () => locale?.value], async () => {
  outlineOpen.value = false
  const all = Array.from(documentBody.value?.querySelectorAll<HTMLElement>('h1, h2, h3, h4, h5, h6') || [])
    .filter(heading => heading.textContent?.trim())
  const used = new Set<string>()
  for (const heading of all) {
    const slug = `doc-${heading.textContent!.trim().toLowerCase().replace(/[^\p{L}\p{N}_-]+/gu, '-').replace(/^-+|-+$/g, '') || 'section'}`
    let id = slug
    let suffix = 2
    while (used.has(id)) id = `${slug}-${suffix++}`
    used.add(id)
    heading.id = id
    heading.tabIndex = -1
  }
  const singleTitle = all[0]?.tagName === 'H1' && all.filter(heading => heading.tagName === 'H1').length === 1
  headings = singleTitle && all.length > 1 ? all.slice(1) : all
  const baseLevel = Math.min(...headings.map(heading => Number(heading.tagName[1])))
  outline.value = headings.map(heading => ({
    id: heading.id,
    title: heading.textContent!.trim(),
    depth: Math.min(Number(heading.tagName[1]) - baseLevel, 3),
  }))
  activeHeading.value = headings[0]?.id || ''
  await nextTick()
  // Finish font layout before restoring a deep link so wrapped Chinese titles
  // cannot shift the selected chapter after scrolling.
  if (window.location.hash) await document.fonts?.ready
  if (!documentBody.value) return
  followHash()
  scheduleActiveHeading()
}, { flush: 'post' })

watch(activeHeading, async () => {
  await nextTick()
  const nav = outlineNav.value
  const active = nav?.querySelector<HTMLElement>('[aria-current="location"]')
  if (!nav || !active) return
  const bounds = nav.getBoundingClientRect()
  const item = active.getBoundingClientRect()
  if (item.top < bounds.top) nav.scrollTop += item.top - bounds.top - 8
  else if (item.bottom > bounds.bottom) nav.scrollTop += item.bottom - bounds.bottom + 8
})

useEventListener(window, 'scroll', scheduleActiveHeading, { passive: true })
useEventListener(window, 'resize', scheduleActiveHeading, { passive: true })
useEventListener(window, 'hashchange', followHash)
useResizeObserver(documentBody, scheduleActiveHeading)
onBeforeUnmount(() => { if (scrollFrame) cancelAnimationFrame(scrollFrame) })
const steps = [
  { title: 'experience.stepKey', description: 'experience.stepKeyDescription' },
  { title: 'experience.stepModel', description: 'experience.stepModelDescription' },
  { title: 'experience.stepRequest', description: 'experience.stepRequestDescription' },
]
const fields = [
  { name: 'BASE_URL', description: 'experience.guideBaseUrl' },
  { name: 'API_KEY', description: 'experience.guideApiKey' },
  { name: 'YOUR_MODEL', description: 'experience.guideModel' },
]
async function loadContent() {
  loading.value = true
  loadError.value = false
  try {
    const settings = await appStore.fetchPublicSettings(true)
    if (!settings && !appStore.cachedPublicSettings) loadError.value = true
  } catch {
    loadError.value = true
  } finally {
    loading.value = false
  }
}
onMounted(loadContent)
</script>

<style scoped>
.quickstart-page { min-height: 100vh; font-family: var(--experience-font); color: var(--experience-ink); background: var(--surface-canvas); }
.quickstart-header { display: flex; justify-content: space-between; align-items: center; gap: 20px; max-width: 1320px; margin: auto; padding: 24px 32px; border-bottom: 1px solid var(--experience-border); }
.quickstart-brand { display: flex; align-items: center; gap: 10px; font-size: 20px; font-weight: 600; letter-spacing: -.025em; }
.quickstart-brand .brand-mark { width: 34px; height: 34px; }
.quickstart-brand small { border-left: 1px solid var(--experience-border); padding-left: 16px; margin-left: 8px; font-size: 9px; font-weight: 500; letter-spacing: .12em; color: var(--experience-muted); }
.quickstart-controls { display: flex; align-items: center; gap: 10px; }
.quickstart-content { max-width: 1320px; margin: auto; padding: 36px 32px 60px; }
.quickstart-layout { max-width: 880px; margin-inline: auto; }
.quickstart-layout.has-outline { display: grid; grid-template-columns: 240px minmax(0, 1fr); align-items: start; gap: 48px; max-width: none; }
.quickstart-document { min-width: 0; }
.quickstart-sidebar { position: sticky; top: 28px; min-width: 0; padding-right: 20px; border-right: 1px solid var(--experience-border); }
.quickstart-content .quickstart-outline-title { margin: 0 0 14px; padding-left: 12px; font-size: 14px; font-weight: 600; color: var(--experience-muted); }
.quickstart-outline-toggle { display: none; }
.quickstart-outline { max-height: calc(100dvh - 112px); overflow-y: auto; overscroll-behavior: contain; scrollbar-width: thin; scrollbar-color: var(--experience-border) transparent; }
.quickstart-outline ul { margin: 0; padding: 0; list-style: none; }
.quickstart-outline li + li { margin-top: 3px; }
.quickstart-outline a { display: block; padding: 9px 10px 9px calc(12px + var(--outline-depth) * 14px); border-left: 2px solid transparent; border-radius: 0 6px 6px 0; color: var(--experience-muted); font: 450 14px/1.6 var(--experience-caption-font); overflow-wrap: anywhere; transition: color .18s, background-color .18s; }
.quickstart-outline .outline-section { color: var(--experience-ink); font-weight: 600; }
.quickstart-outline li:has(.outline-section):not(:first-child) { margin-top: 14px; }
.quickstart-outline a:hover { color: var(--experience-accent); background: color-mix(in srgb, var(--experience-accent) 7%, transparent); }
.quickstart-outline a[aria-current="location"] { color: var(--experience-accent); background: color-mix(in srgb, var(--experience-accent) 10%, transparent); border-left-color: var(--experience-accent); }
.quickstart-outline a:focus-visible, .quickstart-outline-toggle:focus-visible { outline: 2px solid var(--experience-accent); outline-offset: -2px; }
.quickstart-document :deep(:is(h1, h2, h3, h4, h5, h6)[id]) { scroll-margin-top: 32px; }
.quickstart-imported { padding-bottom: 24px; }
.quickstart-state { padding: 40px 0; color: var(--experience-muted); }
.quickstart-state button { margin-top: 16px; }
.quickstart-back { display: inline-flex; align-items: center; gap: 8px; color: var(--experience-muted); font-size: 14px; margin-bottom: 40px; }
.quickstart-kicker { color: var(--experience-accent); font-size: 12px; font-weight: 500; letter-spacing: .06em; }
.quickstart-content h1 { font-size: clamp(32px, 4.2vw, 48px); line-height: 1.25; font-weight: 600; letter-spacing: var(--experience-heading-tracking); margin: 16px 0; text-wrap: balance; }
.quickstart-intro { font-size: 19px; line-height: 1.6; color: var(--experience-muted); }
.quickstart-steps { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 24px; margin: 42px 0; }
.quickstart-steps li { border-top: 1px solid var(--experience-border); padding-top: 18px; }
.quickstart-steps li > span { color: var(--experience-accent); font-size: 12px; }
.quickstart-content h2 { font-size: 19px; font-weight: 600; margin-bottom: 12px; }
.quickstart-steps h2 { margin: 14px 0 8px; font-size: 17px; }
.quickstart-steps p, .quickstart-prepare > p, .quickstart-next > p { color: var(--experience-muted); font-size: 15px; line-height: 1.7; }
.quickstart-prepare { padding: 28px; background: var(--experience-surface); border: 1px solid var(--experience-border); border-radius: 12px; }
.quickstart-prepare dl { margin: 22px 0; }
.quickstart-prepare dl > div { display: grid; grid-template-columns: 120px 1fr; gap: 20px; padding: 14px 0; border-bottom: 1px solid var(--experience-border); }
.quickstart-prepare dt { font-size: 12px; color: var(--experience-accent); }
.quickstart-prepare dd { font-size: 15px; line-height: 1.7; color: var(--experience-muted); }
.quickstart-example { margin-top: 40px; }
.quickstart-example > h2 { margin-bottom: 18px; }
.quickstart-next { margin-top: 36px; }
.quickstart-next > div { display: flex; flex-wrap: wrap; gap: 24px; margin-top: 20px; }
.quickstart-link { display: inline-flex; gap: 10px; align-items: center; font-size: 13px; color: var(--experience-accent); }
 .quickstart-back, .quickstart-link, .quickstart-footer, .quickstart-kicker {
  font-family: var(--experience-caption-font);
  font-weight: 500;
  font-style: normal;
  letter-spacing: 0;
  line-height: 1.7;
}
.quickstart-back { color: var(--experience-ink); }
.quickstart-footer { text-align: center; padding: 24px; border-top: 1px solid var(--experience-border); font-size: 13px; color: var(--experience-muted); }
@media (max-width: 960px) {
  .quickstart-layout.has-outline { grid-template-columns: minmax(0, 1fr); gap: 28px; }
  .quickstart-sidebar { top: 0; z-index: 20; padding: 10px 0; border-right: 0; border-bottom: 1px solid var(--experience-border); background: var(--surface-canvas); }
  .quickstart-outline-title { display: none; }
  .quickstart-outline-toggle { display: flex; align-items: center; justify-content: space-between; width: 100%; padding: 10px 12px; color: var(--experience-ink); font-size: 14px; font-weight: 550; }
  .quickstart-outline { display: none; max-height: min(50dvh, 360px); padding-block: 8px; }
  .quickstart-outline.is-open { display: block; }
  .quickstart-document :deep(:is(h1, h2, h3, h4, h5, h6)[id]) { scroll-margin-top: 84px; }
}
@media (prefers-reduced-motion: reduce) { .quickstart-outline a { transition: none; } }
@media (max-width: 640px) { .quickstart-header { padding: 18px 20px; } .quickstart-brand small { display: none; } .quickstart-content { padding: 24px 20px 48px; } .quickstart-steps { grid-template-columns: 1fr; gap: 20px; } .quickstart-prepare { padding: 20px; } .quickstart-prepare dl > div { grid-template-columns: 1fr; gap: 7px; } }
</style>
