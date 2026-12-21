<template>
  <div class="faq-page">
    <header class="faq-header">
      <RouterLink to="/home" class="faq-brand"><BrandMark :src="siteLogo" /><span class="brand-wordmark">{{ siteName }}</span></RouterLink>
      <div class="faq-controls">
        <RouterLink to="/docs/quickstart" class="faq-doc-link hidden items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-sm font-medium text-gray-600 transition-colors hover:bg-gray-100 hover:text-gray-900 dark:text-dark-400 dark:hover:bg-dark-800 dark:hover:text-white sm:flex"><Icon name="book" size="sm" aria-hidden="true" /><span>{{ t('nav.docs') }}</span></RouterLink>
        <LocaleSwitcher text-only />
        <button class="experience-theme-toggle" :aria-label="t(isDark ? 'home.switchToLight' : 'home.switchToDark')" @click="toggleTheme"><Icon :name="isDark ? 'sun' : 'moon'" size="md" /></button>
      </div>
    </header>
    <main class="faq-content">
      <RouterLink to="/home#faq" class="faq-back"><Icon name="arrowLeft" size="sm" />{{ t('experience.backHome') }}</RouterLink>
      <div class="faq-heading">
        <div><h1>{{ t('experience.faqTitle') }}</h1><p>{{ t('experience.faqDescription') }}</p></div>
        <label class="faq-search">
          <Icon name="search" size="sm" aria-hidden="true" />
          <input v-model="query" type="search" :aria-label="t('experience.faqSearch')" :placeholder="t('experience.faqSearch')" />
        </label>
      </div>
      <div v-if="loading" class="faq-state" role="status">{{ t('siteContent.loading') }}</div>
      <div v-else-if="loadError" class="faq-state" role="alert">
        <p>{{ t('siteContent.loadFailed') }}</p><button type="button" @click="loadContent">{{ t('siteContent.retry') }}</button>
      </div>
      <template v-else>
        <p class="faq-count" role="status">{{ t('experience.faqCount', { count: filteredFAQs.length }) }}</p>
        <div v-if="filteredFAQs.length" class="faq-list">
          <details v-for="item in filteredFAQs" :id="`question-${item.index + 1}`" :key="item.index" :open="item.index === 0 || !!query.trim()">
            <summary><span class="site-faq-question" v-html="item.questionHtml || item.question"></span><Icon name="plus" size="sm" /></summary>
            <SiteMarkdown class="faq-answer" :content="item.answer" />
          </details>
        </div>
        <div v-else class="faq-state"><p>{{ t('experience.faqNoResults') }}</p><button type="button" @click="query = ''">{{ t('experience.faqClearSearch') }}</button></div>
      </template>
      <SiteMarkdown v-if="footer" class="mt-6" :content="footer" />
      <p v-else class="faq-feedback">{{ t('siteContent.faqFeedback') }}</p>
    </main>
    <footer class="faq-footer">{{ siteName }} / {{ t('experience.footerSlogan') }}</footer>
  </div>
</template>

<script setup lang="ts">
import BrandMark from '@/components/brand/BrandMark.vue'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { useTheme } from '@/composables/useTheme'
import { resolveSiteName } from '@/constants/branding'
import { sanitizeUrl } from '@/utils/url'
import { resolveSiteFAQs, siteFAQFooter } from '@/utils/siteContent'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import SiteMarkdown from '@/components/common/SiteMarkdown.vue'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()
const { isDark, toggleTheme } = useTheme()
const appStore = useAppStore()
const siteName = computed(() => resolveSiteName(appStore.siteName))
const siteLogo = computed(() => sanitizeUrl(appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }) || '/logo-home.svg')
const query = ref('')
const loading = ref(true)
const loadError = ref(false)
const faqs = computed(() => resolveSiteFAQs(appStore.cachedPublicSettings?.faq_content || '', t).map((item, index) => ({ ...item, index })))
const footer = computed(() => siteFAQFooter(appStore.cachedPublicSettings?.faq_content || ''))
const filteredFAQs = computed(() => {
  const terms = query.value.trim().toLocaleLowerCase().split(/\s+/).filter(Boolean)
  return faqs.value.filter(item => terms.every(term => `${item.question} ${item.answer}`.toLocaleLowerCase().includes(term)))
})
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
.faq-page { --experience-accent: #315fbb; min-height: 100vh; display: flex; flex-direction: column; font-family: var(--experience-font); color: var(--experience-ink); background: var(--surface-canvas); }
.dark .faq-page { --experience-accent: #b1cbf5; --experience-surface: #101c2f; --experience-border: #2b3c53; --experience-ink: #eef3fc; --experience-muted: #a4b4cb; background: #0b1321; }
.faq-header { display: flex; align-items: center; justify-content: space-between; gap: 20px; width: min(100%, 1184px); margin-inline: auto; padding: 24px 32px; border-bottom: 1px solid var(--experience-border); }
.faq-brand, .faq-controls, .faq-back { display: inline-flex; align-items: center; gap: 10px; }
.faq-brand { font-size: 24px; }.faq-brand .brand-mark { width: 36px; height: 36px; }
.faq-controls { gap: 18px; font-size: 14px; color: var(--experience-muted); }
.faq-content { flex: 1; width: min(100%, 1040px); margin-inline: auto; padding: 36px 32px 88px; }
.faq-back {
  gap: 8px;
  margin-bottom: 40px;
  font-family: var(--experience-caption-font);
  font-size: 14px;
  font-weight: 500;
  font-style: normal;
  letter-spacing: 0;
  line-height: 1.7;
  color: var(--experience-ink);
}
.faq-doc-link { font-family: var(--experience-ui-font); font-style: normal; letter-spacing: 0; }
.faq-back, .faq-doc-link, .faq-back:is(:hover, :active, :focus), .faq-doc-link:is(:hover, :active, :focus) { text-decoration: none; }
.faq-heading { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: end; gap: 28px; margin-bottom: 42px; }
h1 { font-size: clamp(32px, 4.2vw, 48px); font-weight: 550; letter-spacing: -.035em; line-height: 1.3; }
.faq-heading p { margin-top: 14px; color: var(--experience-muted); font-size: 15px; line-height: 1.8; }
.faq-feedback { margin: 24px 0 0; padding: 5px 14px; border-left: 3px solid var(--experience-border); color: #b93740; font-size: 14px; font-weight: 550; line-height: 1.8; }
.dark .faq-feedback { color: #f18b93; }
.faq-search { display: flex; align-items: center; gap: 12px; width: 300px; max-width: 100%; padding: 12px 16px; border: 1px solid var(--experience-border); border-radius: 10px; background: var(--experience-surface); color: var(--experience-muted); }
.faq-search input { width: 100%; min-width: 0; border: 0; padding: 0; background: transparent; color: var(--experience-ink); font-size: 14px; }
.faq-search input:focus { outline: none; box-shadow: none; }
.faq-search:focus-within { outline: 2px solid var(--experience-accent); outline-offset: 3px; }
.faq-count { margin-bottom: 16px; color: var(--experience-muted); font-size: 13px; }
.faq-list { padding-inline: clamp(18px, 3vw, 32px); border: 1px solid var(--experience-border); border-radius: 16px; background: var(--experience-surface); }
.faq-list details + details { border-top: 1px solid var(--experience-border); }
.faq-list details { scroll-margin-top: 24px; }
.faq-list summary { display: flex; justify-content: space-between; align-items: center; gap: 24px; padding-block: 24px; list-style: none; cursor: pointer; font-size: 17px; font-weight: 550; line-height: 1.6; }
.faq-list summary::-webkit-details-marker { display: none; }
.faq-list summary svg { flex-shrink: 0; color: var(--experience-muted); transition: transform .25s; }
.faq-list summary:hover { color: var(--experience-accent); }
.faq-list details[open] summary svg { transform: rotate(45deg); }
.faq-answer { max-width: 76ch; padding-bottom: 28px; color: var(--experience-muted); font-size: 15px; line-height: 1.9; }
.faq-state { padding-block: 36px; color: var(--experience-muted); line-height: 1.8; }
.faq-state button { margin-top: 16px; padding: 8px 14px; border: 1px solid var(--experience-border); border-radius: 8px; color: var(--experience-accent); }
.faq-footer { padding: 24px; border-top: 1px solid var(--experience-border); text-align: center; color: var(--experience-muted); font-size: 13px; }
a:focus-visible, button:focus-visible, summary:focus-visible { outline: 2px solid var(--experience-accent); outline-offset: 5px; border-radius: 4px; }
@media (prefers-reduced-motion: no-preference) { .faq-list details[open] .faq-answer { animation: answer-reveal .3s ease-out; } }
@keyframes answer-reveal { from { opacity: 0; transform: translateY(-5px); } to { opacity: 1; transform: translateY(0); } }
@media (prefers-reduced-motion: reduce) { .faq-list summary svg { transition: none; } }
@media (max-width: 640px) { .faq-header { padding: 18px 20px; gap: 12px; }.faq-controls { gap: 10px; }.faq-controls > a { display: none; }.faq-content { padding: 24px 20px 48px; }.faq-back { margin-bottom: 24px; }.faq-heading { margin-bottom: 28px; }.faq-search { width: 100%; }.faq-list summary { font-size: 16px; } }
</style>
