<template>
  <div ref="landing" class="gangl-landing">
    <AtmosphereBackground class="landing-atmosphere" />
    <a href="#home-main" class="landing-skip-link">{{ t('experience.skipContent') }}</a>
    <header class="landing-nav-wrap">
      <nav class="landing-nav" :aria-label="t('experience.navigation')">
        <RouterLink to="/home" class="landing-brand" @click.left.exact="scrollHomeToTop"><BrandMark ref="brandMark" :src="siteLogo" /><span class="brand-wordmark">{{ siteName }}.</span></RouterLink>
        <div ref="navigation" class="landing-nav-links" @pointerover="moveNavigationHighlight" @pointerleave="releaseNavigationHighlight" @focusin="moveNavigationHighlight" @focusout="releaseNavigationHighlight">
          <span class="landing-nav-highlight" aria-hidden="true" :style="navigationHighlight"></span>
          <a href="#models">{{ t('nav.modelPlaza') }}</a>
          <RouterLink to="/docs/quickstart">{{ t('experience.apiDocs') }}</RouterLink>
          <a href="#faq">{{ t('experience.faqTitle') }}</a>
        </div>
        <div class="landing-nav-actions">
          <LocaleSwitcher text-only />
          <button class="landing-icon-button" :aria-label="isDark ? t('home.switchToLight') : t('home.switchToDark')" @click="$emit('toggleTheme')"><Icon :name="isDark ? 'sun' : 'moon'" size="md" /></button>
          <RouterLink :to="dashboardPathOrLogin" class="landing-nav-cta">{{ isAuthenticated ? t('home.dashboard') : t('home.login') }}<Icon name="arrowRight" size="sm" /></RouterLink>
        </div>
      </nav>
    </header>

    <main id="home-main" tabindex="-1">
      <section class="landing-hero">
        <div class="landing-hero-stage">
        <div class="landing-hero-copy">
          <p class="landing-intro">{{ t('experience.homeIntro') }}</p>
          <h1><span>{{ t('experience.homeTitleOne') }}</span><span>{{ t('experience.homeTitleTwo') }}</span></h1>
          <p class="landing-hero-description">{{ t('experience.homeDescription', { name: siteName }) }}</p>
          <div class="landing-hero-actions">
            <RouterLink :to="dashboardPathOrLogin" class="landing-primary">{{ isAuthenticated ? t('home.goToDashboard') : t('experience.startConnecting') }}<span><Icon name="arrowUpRight" size="md" /></span></RouterLink>
            <a href="#models" class="landing-secondary" @click.left.exact.prevent="scrollToModels">{{ t('experience.exploreModels') }}<Icon name="arrowRight" size="sm" /></a>
          </div>
          <ul class="landing-hero-benefits"><li><Icon name="terminal" size="sm" />{{ t('experience.homeProtocols') }}</li><li><Icon name="key" size="sm" />{{ t('experience.apiKeys') }}</li><li><Icon name="chart" size="sm" />{{ t('experience.usageRecords') }}</li></ul>
        </div>
        <ModelConnection class="landing-hero-visual" />
        </div>
        <a href="#connection" class="landing-scroll-cue"><span>{{ t('experience.scrollExplore') }}</span><Icon name="chevronDown" size="sm" /></a>
      </section>

      <section class="landing-ecosystem" data-scroll-scene :aria-label="t('experience.homeProtocols')">
        <div class="landing-ecosystem-copy"><p>{{ t('experience.ecosystemTitle') }}</p><span>{{ siteSubtitle }}</span></div>
        <div class="landing-provider"><ModelIcon model="gpt" size="30px" class="provider-symbol provider-symbol-openai" aria-hidden="true" /><div><strong>OpenAI</strong><small>Responses API</small></div></div>
        <div class="landing-provider"><ModelIcon model="claude" size="30px" class="provider-symbol provider-symbol-anthropic" aria-hidden="true" /><div><strong>Anthropic</strong><small>Messages API</small></div></div>
        <div class="landing-provider"><ModelIcon model="gemini" size="30px" class="provider-symbol provider-symbol-gemini" aria-hidden="true" /><div><strong>Gemini</strong><small>GenerateContent API</small></div></div>
      </section>
      <p class="landing-protocol-note">{{ t('experience.protocolNote') }}</p>


      <HomeModelShowcase :enabled="modelPricingEnabled === true" :viewer-id="viewerId" :login-required="priceLoginRequired" />

      <section id="connection" class="landing-connection" :data-active-step="activeStep">
        <header class="landing-section-heading landing-connection-heading" data-scroll-scene>
          <h2>{{ t('experience.connectTitle') }}</h2>
          <p>{{ t('experience.connectDescription') }}</p>
        </header>
        <div class="landing-connection-body">
          <ol ref="stepsList" class="landing-steps" :class="{ 'steps-in-view': stepsInView }">
            <li v-for="(step, index) in steps" :key="step.title" data-scroll-scene :class="{ 'step-active': activeStep === index }" :style="{ '--step-delay': `${index * 260}ms` }">
              <span><span class="step-number-label">0{{ index + 1 }}</span></span>
              <div>
                <h3>
                  <RouterLink v-if="index === 0" :to="isAuthenticated ? '/keys' : { path: '/login', query: { redirect: '/keys' } }">{{ t(step.title) }}<Icon name="arrowRight" size="sm" /></RouterLink>
                  <RouterLink v-else-if="index === 1 && showModelPlazaEntry" to="/model-plaza">{{ t(step.title) }}<Icon name="arrowRight" size="sm" /></RouterLink>
                  <a v-else :href="index === 1 ? '#models' : '#request-example'">{{ t(step.title) }}<Icon name="arrowRight" size="sm" /></a>
                </h3>
                <p>{{ t(step.description) }}</p>
              </div>
            </li>
          </ol>
          <div class="landing-request-stage">
            <div class="landing-code-frame" data-scroll-scene>
              <ApiRequestExample id="request-example" tabindex="-1" class="landing-request-example" />
            </div>
          </div>
        </div>
      </section>

      <section class="landing-feature" data-scroll-scene>
        <header class="landing-section-heading">
          <h2>{{ t('experience.featureTwo') }}</h2>
          <p>{{ t('experience.featureTwoDescription') }}</p>
        </header>
        <FeatureScene :viewer-id="isAuthenticated ? viewerId : undefined" />
      </section>
      <section id="faq" class="landing-faq" data-scroll-scene>
        <div>
          <h2>{{ t('experience.faqTitle') }}</h2><p>{{ t('experience.faqDescription') }}</p>
          <RouterLink to="/faq" class="landing-faq-more">{{ t('experience.faqMore') }}<Icon name="arrowRight" size="sm" /></RouterLink>
        </div>
        <div ref="faqList" class="landing-faq-list" :class="{ 'faq-in-view': faqInView }">
          <details v-for="(item, index) in faqs" :key="index" :style="{ '--faq-delay': `${index * 150}ms` }">
            <summary><span class="site-faq-question" v-html="item.questionHtml || item.question"></span><Icon name="plus" size="sm" /></summary>
            <SiteMarkdown class="landing-faq-answer" :content="item.answer" />
          </details>
        </div>
      </section>
      <section class="landing-closing" data-scroll-scene><h2>{{ t('experience.finalTitle') }}</h2><RouterLink :to="dashboardPathOrLogin" class="landing-primary">{{ isAuthenticated ? t('home.goToDashboard') : t('home.getStarted') }}<span><Icon name="arrowUpRight" size="md" /></span></RouterLink></section>
    </main>
    <footer class="landing-footer" data-scroll-scene><span>© {{ new Date().getFullYear() }} {{ siteName }}</span><span class="landing-footer-slogan">{{ t('experience.footerSlogan') }}</span></footer>
    <LandingIntro :target="brandMark?.$el" :logo="siteLogo || '/logo-home.svg'" />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useIntersectionObserver } from '@vueuse/core'
import ApiRequestExample from './ApiRequestExample.vue'
import LandingIntro from './LandingIntro.vue'
import BrandMark from './BrandMark.vue'
import AtmosphereBackground from './AtmosphereBackground.vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import ModelIcon from '@/components/common/ModelIcon.vue'
import ModelConnection from './ModelConnection.vue'
import FeatureScene from './FeatureScene.vue'
import HomeModelShowcase from './HomeModelShowcase.vue'
import SiteMarkdown from '@/components/common/SiteMarkdown.vue'
import { resolveSiteFAQs, HOME_FAQ_LIMIT } from '@/utils/siteContent'
import { useLandingScroll } from '@/composables/useLandingScroll'

const props = defineProps<{
  siteName: string; siteLogo: string; siteSubtitle: string; docUrl: string; faqContent?: string
  isAuthenticated: boolean; dashboardPath: string; isDark: boolean; showModelPlazaEntry: boolean; viewerId?: number; priceLoginRequired?: boolean; modelPricingEnabled?: boolean
}>()
defineEmits<{ (e: 'toggleTheme'): void }>()
const { t } = useI18n()
const brandMark = ref<InstanceType<typeof BrandMark>>()
const landing = ref<HTMLElement>()
const { activeStep } = useLandingScroll(landing)
const stepsList = ref<HTMLOListElement>()
const stepsInView = ref(false)
useIntersectionObserver(stepsList, ([entry]) => {
  stepsInView.value = !!entry?.isIntersecting
}, { threshold: 0.18 })
const faqList = ref<HTMLElement>()
const faqInView = ref(false)
useIntersectionObserver(faqList, ([entry]) => {
  faqInView.value = !!entry?.isIntersecting
}, { threshold: 0, rootMargin: '0px 0px -8% 0px' })
const dashboardPathOrLogin = computed(() => props.isAuthenticated ? props.dashboardPath : '/login')
const navigation = ref<HTMLElement>()
const navigationHighlight = ref({ width: '0px', transform: 'translateX(0px)', opacity: 0 })
let highlightedLink: HTMLAnchorElement | null = null
let navigationObserver: ResizeObserver | undefined
function updateNavigationHighlight() {
  const rail = navigation.value
  if (!rail || !highlightedLink || !rail.contains(highlightedLink)) return
  const bounds = rail.getBoundingClientRect()
  const link = highlightedLink.getBoundingClientRect()
  navigationHighlight.value = { width: `${link.width}px`, transform: `translateX(${link.left - bounds.left + rail.scrollLeft}px)`, opacity: 1 }
}
function moveNavigationHighlight(event: Event) {
  if ('pointerType' in event && event.pointerType === 'touch') return
  const link = event.target instanceof Element ? event.target.closest('a') : null
  if (!link || !navigation.value?.contains(link)) return
  highlightedLink = link
  updateNavigationHighlight()
}
function releaseNavigationHighlight(event: Event) {
  const target = event instanceof FocusEvent ? event.relatedTarget : document.activeElement
  const link = target instanceof Element ? target.closest('a') : null
  if (link && navigation.value?.contains(link)) {
    highlightedLink = link
    updateNavigationHighlight()
  } else {
    highlightedLink = null
    navigationHighlight.value = { ...navigationHighlight.value, opacity: 0 }
  }
}
onMounted(() => {
  if (navigation.value && typeof ResizeObserver !== 'undefined') {
    navigationObserver = new ResizeObserver(updateNavigationHighlight)
    navigationObserver.observe(navigation.value)
  }
})
onBeforeUnmount(() => navigationObserver?.disconnect())
const steps = [
  { title: 'experience.stepKey', description: 'experience.stepKeyDescription' },
  { title: 'experience.stepModel', description: 'experience.stepModelDescription' },
  { title: 'experience.stepRequest', description: 'experience.stepRequestDescription' },
]
const faqs = computed(() => resolveSiteFAQs(props.faqContent || '', t).slice(0, HOME_FAQ_LIMIT))
function scrollToModels() {
  const target = landing.value?.querySelector<HTMLElement>('#models')
  if (!target) return
  target.focus({ preventScroll: true })
  target.scrollIntoView({ behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth', block: 'start' })
}
function scrollHomeToTop() {
  window.scrollTo({ top: 0, behavior: 'instant' })
}

</script>

<style scoped>
.gangl-landing {
  --landing-bg: #dceaff;
  --landing-ink: #10264b;
  --landing-muted: #3e577b;
  --landing-line: #a4b9d1;
  --landing-surface: #fcfdff;
  --landing-soft: #c5ddfb;
  --landing-accent: #1456bf;
  --landing-deep-blue: #245487;
  --blue-on-dark: color-mix(in srgb, var(--landing-deep-blue) 55%, white);
  --code-bg: var(--landing-surface);
  --code-ink: var(--landing-ink);
  --code-muted: var(--landing-muted);
  --code-border: var(--landing-line);
  --code-accent: var(--landing-accent);
  --code-string: #436184;
  --experience-ink: var(--landing-ink);
  --experience-muted: var(--landing-muted);
  --experience-border: var(--landing-line);
  --experience-surface: var(--landing-surface);
  --experience-accent: var(--landing-accent);
  --landing-font: 'MiSans', 'Gangl Sans SC', -apple-system, BlinkMacSystemFont, sans-serif;
  --landing-gutter: clamp(22px, 4vw, 48px);
  --landing-section-space: clamp(64px, 7.5vw, 104px);
  position: relative;
  isolation: isolate;
  overflow: clip;
  min-height: 100vh;
  background: var(--landing-bg);
  color: var(--landing-ink);
  font: 450 16px/1.6 var(--landing-font);
  font-synthesis: none;
}
.dark .gangl-landing {
  --landing-bg: #090e19;
  --landing-ink: #f4f7ff;
  --landing-muted: #b5c0d8;
  --landing-line: #41526b;
  --landing-surface: #0c1524;
  --landing-soft: #1d2a42;
  --landing-accent: #b7d1ff;
  --code-string: #c8e0ff;
}
.landing-atmosphere { z-index: -1; }
.dark .landing-atmosphere { opacity: .78; }
.gangl-landing main, .landing-footer { max-width: 1416px; margin-inline: auto; padding-inline: var(--landing-gutter); }
.landing-skip-link { position: fixed; left: 20px; top: -100px; z-index: 50; padding: 12px 20px; border-radius: 8px; background: var(--landing-ink); color: var(--landing-bg); }
.landing-skip-link:focus { top: 12px; }
.landing-nav-wrap {
  position: sticky; top: 0; z-index: 30;
  padding: 16px var(--landing-gutter);
  border-bottom: 1px solid color-mix(in srgb, var(--landing-line) 30%, transparent);
  background: color-mix(in srgb, var(--landing-bg) 22%, transparent);
  backdrop-filter: blur(12px); -webkit-backdrop-filter: blur(12px);
}
.landing-nav { max-width: 1320px; margin-inline: auto; display: flex; align-items: center; justify-content: space-between; gap: 24px; }
.landing-brand { display: flex; align-items: center; gap: 10px; min-width: 0; color: var(--landing-accent); font: 600 26px/1.2 var(--brand-wordmark-font); letter-spacing: -.025em; }
.landing-brand .brand-mark { width: 36px; height: 36px; }
.landing-brand .brand-wordmark { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.landing-nav-links { position: relative; isolation: isolate; display: flex; align-items: center; gap: 4px; margin-left: auto; }
.landing-nav-links a { position: relative; z-index: 1; display: inline-flex; align-items: center; gap: 4px; padding: 9px 12px; font-size: 14px; color: var(--landing-ink); white-space: nowrap; transition: color .2s; }
.landing-nav-links a:hover { color: var(--landing-accent); }
.landing-nav-highlight { position: absolute; top: 3px; bottom: 3px; left: 0; z-index: 0; border-radius: 7px; background: var(--landing-soft); pointer-events: none; transition: width .18s ease-out, transform .18s ease-out, opacity .16s; }
.landing-nav-actions { display: flex; align-items: center; gap: 12px; flex-shrink: 0; }
.landing-nav-actions :deep(button[aria-current='true']) { color: white; background: var(--landing-deep-blue); }
.landing-nav-actions :deep(button[aria-current='true'] svg) { color: currentColor; }
.landing-icon-button { display: grid; place-items: center; width: 36px; height: 36px; border-radius: 50%; color: var(--landing-ink); transition: background .2s; }
.landing-icon-button:hover { background: var(--landing-soft); }
.landing-nav-cta { display: inline-flex; align-items: center; gap: 18px; padding: 10px 20px; border-radius: 8px; background: var(--landing-accent); color: var(--landing-bg); font-size: 14px; }

.landing-hero { --hero-sticky-top: 112px; position: relative; }
.landing-hero-stage {
  display: grid; grid-template-columns: minmax(0, 1.08fr) minmax(0, 1fr); align-items: center;
  gap: clamp(28px, 4vw, 64px); min-height: clamp(580px, calc(100svh - 210px), 760px);
  padding-block: 56px 40px;
}
.landing-hero-copy { position: relative; z-index: 1; min-width: 0; }
.landing-intro { display: flex; align-items: center; gap: 10px; margin-bottom: 26px; color: var(--landing-accent); font-size: 13px; }
.landing-intro::before { content: ''; width: 6px; height: 6px; border-radius: 50%; background: currentColor; box-shadow: 0 0 14px color-mix(in srgb, currentColor 50%, transparent); }
.landing-hero h1 { font-size: clamp(44px, 4.6vw, 68px); font-weight: 550; line-height: 1.22; letter-spacing: -.035em; }
.landing-hero h1 > span { display: block; }
.landing-hero h1:lang(zh) { letter-spacing: -.025em; }
.landing-hero h1:lang(en) { font-size: clamp(38px, 4.4vw, 64px); letter-spacing: -.04em; line-height: 1.12; }
.landing-hero-description { max-width: 490px; margin-top: 28px; color: var(--landing-muted); font-size: 16px; line-height: 1.9; text-wrap: pretty; }
.landing-hero-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 14px; margin-top: 30px; }
.landing-primary, .landing-secondary { display: inline-flex; align-items: center; justify-content: center; gap: 18px; min-height: 48px; padding: 12px 22px; border-radius: 8px; font-size: 14px; font-weight: 550; }
.landing-primary { background: var(--landing-accent); color: #fff; border: 1px solid color-mix(in srgb, var(--landing-accent) 60%, white); transition: background .16s, box-shadow .16s; }
.landing-primary > span { display: grid; place-items: center; }
.landing-primary:hover { background: color-mix(in srgb, var(--landing-accent) 88%, var(--landing-ink)); box-shadow: 0 4px 14px #284b8322; }
.dark .landing-primary { background: #b7d1ff; color: #10121b; box-shadow: 0 0 24px #60a5fa24; }
.landing-secondary { color: var(--landing-muted); border: 1px solid var(--landing-line); background: var(--landing-surface); transition: color .2s; }
.landing-secondary:hover { color: var(--landing-ink); }
.landing-hero-visual { min-width: 0; width: 100%; max-width: 580px; justify-self: end; }
.landing-hero-benefits { display: flex; flex-wrap: wrap; gap: 12px 24px; margin-top: 28px; color: var(--landing-muted); font-size: 13px; }
.landing-hero-benefits li { display: inline-flex; align-items: center; gap: 7px; }
.landing-hero-benefits svg { width: 14px; height: 14px; color: var(--landing-deep-blue); }
.dark .landing-hero-benefits svg { color: var(--blue-on-dark); }
.landing-scroll-cue { display: flex; align-items: center; justify-content: center; gap: 10px; padding-bottom: 24px; color: var(--landing-muted); font-size: 12px; }
.landing-scroll-cue svg { animation: scroll-invite 2.4s ease-in-out 3; }

.landing-ecosystem {
  position: relative; display: grid; grid-template-columns: 1.15fr 1fr 1fr 1fr; align-items: center;
  gap: 24px; padding: 24px 28px; border-radius: 8px;
  background: linear-gradient(100deg, color-mix(in srgb, var(--landing-surface) 44%, transparent), color-mix(in srgb, var(--landing-surface) 64%, transparent) 46%, color-mix(in srgb, var(--landing-surface) 50%, transparent));
  backdrop-filter: blur(6px); -webkit-backdrop-filter: blur(6px);
}
.landing-ecosystem::before, .landing-ecosystem::after { content: ''; position: absolute; left: 12px; right: 12px; height: 1px; pointer-events: none; background: linear-gradient(90deg, transparent, color-mix(in srgb, var(--landing-line) 75%, transparent) 18%, color-mix(in srgb, var(--landing-line) 75%, transparent) 82%, transparent); }
.landing-ecosystem::before { top: 0; }
.landing-ecosystem::after { bottom: 0; }
.landing-ecosystem-copy p { font-size: 16px; white-space: pre-line; }
.landing-ecosystem-copy > span { display: block; margin-top: 5px; color: var(--landing-muted); font-size: 12px; }
.landing-provider { display: flex; align-items: center; justify-content: center; gap: 16px; min-width: 0; }
.landing-provider strong { display: block; font-size: clamp(18px, 2vw, 26px); letter-spacing: -.045em; font-weight: 450; line-height: 1.4; }
.landing-provider small { display: block; margin-top: 4px; color: var(--landing-muted); font-size: 12px; }
.provider-symbol { flex-shrink: 0; }
.provider-symbol-openai :deep(path) { fill: var(--landing-ink); }
.provider-symbol-anthropic { color: #ad7863; }
.provider-symbol-gemini { color: #708be0; }
.dark .provider-symbol-anthropic { color: #d09c84; }
.landing-protocol-note { margin-top: 12px; text-align: right; color: var(--landing-muted); font-size: 11px; line-height: 1.6; }

.landing-connection, .landing-feature, .landing-faq { padding-block: var(--landing-section-space); border-top: 1px solid color-mix(in srgb, var(--landing-line) 70%, transparent); scroll-margin-top: 90px; }
.landing-section-heading { display: flex; align-items: end; justify-content: space-between; gap: 32px; margin-bottom: 36px; }
.landing-section-heading h2, .landing-faq h2 { font-size: clamp(28px, 3vw, 40px); font-weight: 550; line-height: 1.3; letter-spacing: -.035em; text-wrap: balance; }
.landing-section-heading p { max-width: 350px; color: var(--landing-muted); font-size: 14px; line-height: 1.85; }
.landing-connection-body { display: grid; grid-template-columns: minmax(0, .72fr) minmax(0, 1.28fr); gap: clamp(32px, 5vw, 72px); align-items: start; }
.landing-steps { display: flex; flex-direction: column; }
.landing-steps li { position: relative; display: flex; align-items: flex-start; gap: 16px; padding-block: 24px; border-bottom: 1px solid color-mix(in srgb, var(--landing-line) 65%, transparent); }
.landing-steps li:first-child { padding-top: 6px; }
.landing-steps li:last-child { border-bottom: 0; padding-bottom: 0; }
.landing-steps li > span { position: relative; display: grid; place-items: center; width: 30px; height: 30px; flex-shrink: 0; color: var(--landing-accent); font-size: 12px; border: 1px solid var(--landing-line); border-radius: 50%; font-variant-numeric: tabular-nums; transition: border-color .25s, box-shadow .25s, background .25s, scale .3s; }
.landing-steps h3 { font-size: 17px; font-weight: 550; line-height: 1.6; }
.landing-steps h3 a { display: inline-flex; align-items: center; gap: 8px; transform-origin: left center; transition: translate .3s cubic-bezier(.22, 1, .36, 1), color .2s; }
.landing-steps h3 svg { color: var(--landing-accent); transition: transform .25s ease; }
.landing-steps h3 a:hover { color: var(--landing-accent); }
.landing-steps h3 a:is(:hover, :focus-visible) svg { transform: translateX(6px); }
.landing-steps li:focus-within > span { border-color: var(--landing-accent); box-shadow: 0 0 16px color-mix(in srgb, var(--landing-accent) 22%, transparent); }
.landing-steps p { margin-top: 8px; color: var(--landing-muted); font-size: 14px; line-height: 1.8; }
@media (hover: hover) {
  .landing-steps li:hover > span { border-color: var(--landing-accent); box-shadow: 0 0 16px color-mix(in srgb, var(--landing-accent) 22%, transparent); }
}
@media (prefers-reduced-motion: no-preference) {
  .landing-steps li:focus-within h3 a { translate: 4px -2px; }
  .landing-steps li:focus-within > span { scale: 1.08; }
  .landing-steps li:focus-within .step-number-label { animation: option-bounce .55s ease-out; }
  .steps-in-view li > div { animation: step-reveal .95s cubic-bezier(.2, .7, .25, 1) var(--step-delay) backwards; }
  .steps-in-view li > span { animation: step-number .85s cubic-bezier(.22, 1, .36, 1) var(--step-delay) backwards; }
  .steps-in-view li > span::after {
    content: ''; position: absolute; inset: -1px; border: 1px solid var(--landing-accent); border-radius: 50%;
    pointer-events: none; opacity: 0;
    animation: step-ring 1.3s ease-out calc(var(--step-delay) + 120ms) backwards;
  }
  .steps-in-view li:not(:last-child)::after {
    content: ''; position: absolute; left: 46px; right: 0; bottom: -1px; height: 2px;
    background: linear-gradient(90deg, transparent, var(--landing-accent) 65%, transparent);
    transform-origin: left; pointer-events: none; opacity: 0;
    animation: step-trace 1.45s ease-out calc(var(--step-delay) + 200ms) backwards;
  }
  .landing-steps li:focus-within > div { animation: none; }
}
@media (hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference) {
  .landing-steps li:hover h3 a { translate: 4px -2px; }
  .landing-steps li:hover > span { scale: 1.08; }
  .landing-steps li:hover .step-number-label { animation: option-bounce .55s ease-out; }
}
@keyframes option-bounce {
  0%, 100% { translate: 0 0; }
  40% { translate: 0 -4px; }
  70% { translate: 0 1px; }
}
@keyframes step-reveal {
  from { opacity: .08; transform: translate(42px, 24px); }
  to { opacity: 1; transform: translate(0, 0); }
}
@keyframes step-number {
  from { opacity: .15; transform: scale(.55); }
  65% { opacity: 1; transform: scale(1.16); }
  to { opacity: 1; transform: scale(1); }
}
@keyframes step-ring {
  from { opacity: .7; transform: scale(1); }
  to { opacity: 0; transform: scale(1.9); }
}
@keyframes step-trace {
  from { opacity: 0; transform: scaleX(0); }
  30% { opacity: .8; }
  to { opacity: 0; transform: scaleX(1); }
}
.landing-request-stage { min-width: 0; }
.landing-request-example { min-width: 0; scroll-margin-top: 150px; --code-accent: var(--blue-on-dark); --code-well: #0e1829; }
.landing-code-frame { border-radius: 16px; transform-origin: center; box-shadow: 0 0 0 1px color-mix(in srgb, var(--landing-accent) 14%, transparent), 0 24px 64px -44px #0008; }
.landing-feature { min-width: 0; }
.landing-faq { display: grid; grid-template-columns: minmax(0, .72fr) minmax(0, 1.28fr); gap: clamp(32px, 5vw, 72px); }
.landing-faq > div > p { margin-top: 16px; max-width: 320px; color: var(--landing-muted); font-size: 14px; line-height: 1.85; }
.landing-faq-list { min-width: 0; }
.landing-faq-more { display: inline-flex; align-items: center; gap: 10px; min-height: 44px; margin-top: 18px; color: var(--landing-accent); font-size: 14px; font-weight: 550; }
.landing-faq-more svg { transition: transform .25s ease; }
.landing-faq-more:hover svg { transform: translateX(4px); }
.landing-faq-more:focus-visible { outline: 2px solid var(--landing-accent); outline-offset: 5px; border-radius: 4px; }
@media (prefers-reduced-motion: reduce) { .landing-faq-more svg { transition: none; transform: none; } }
.landing-faq details { border-bottom: 1px solid var(--landing-line); }
.landing-faq details:first-child { border-top: 1px solid var(--landing-line); }
.landing-faq summary { display: flex; align-items: center; justify-content: space-between; gap: 18px; padding: 20px 0; cursor: pointer; list-style: none; font-size: 16px; font-weight: 500; }
.landing-faq summary > span { transition: translate .3s cubic-bezier(.22, 1, .36, 1), color .25s; }
.landing-faq summary:focus-visible > span { color: var(--landing-accent); }
@media (hover: hover) and (pointer: fine) {
  .landing-faq summary:hover > span { color: var(--landing-accent); }
}
.landing-faq summary::-webkit-details-marker { display: none; }
.landing-faq summary svg { flex-shrink: 0; color: var(--landing-muted); transition: transform .25s, scale .25s; }
.landing-faq details[open] summary svg { transform: rotate(45deg); }
.landing-faq .landing-faq-answer { padding: 0 32px 22px 0; color: var(--landing-muted); font-size: 14px; line-height: 1.9; }
@media (prefers-reduced-motion: no-preference) {
  .faq-in-view details { animation: faq-arrive .7s cubic-bezier(.2, .7, .25, 1) var(--faq-delay) backwards; }
  .faq-in-view details:focus-within { animation: none; }
  .landing-faq summary:focus-visible > span { translate: 6px 0; }
  .landing-faq details[open] > .landing-faq-answer { animation: faq-answer .45s ease-out; }
}
@media (hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference) {
  .landing-faq summary:hover > span { translate: 6px 0; }
  .landing-faq summary:hover svg { scale: 1.15; }
}
@keyframes faq-arrive { from { opacity: .1; transform: translate(26px, 16px); } to { opacity: 1; transform: translate(0, 0); } }
@keyframes faq-answer { from { opacity: 0; translate: 0 -8px; } to { opacity: 1; translate: 0 0; } }
.landing-closing { display: flex; align-items: center; justify-content: space-between; gap: 24px; padding: 24px 28px; margin-bottom: 32px; border-block: 1px solid var(--landing-line); background: color-mix(in srgb, var(--landing-surface) 65%, transparent); border-radius: 8px; }
.landing-closing h2 { font-size: clamp(20px, 2vw, 26px); font-weight: 550; letter-spacing: -.035em; line-height: 1.4; }
.landing-footer { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: 20px; padding-block: 24px 32px; color: var(--landing-muted); font-size: 12px; }
.landing-intro, .landing-hero-benefits, .landing-provider small, .landing-ecosystem-copy > span, .landing-footer {
  font-family: var(--landing-label-font);
  font-weight: 450;
  font-style: normal;
  letter-spacing: 0;
}
.landing-footer-slogan { grid-column: 2; justify-self: end; text-align: right; }
.gangl-landing :is(a, button, summary):focus-visible { outline: 2px solid var(--landing-accent); outline-offset: 4px; }

.scroll-enhanced .landing-steps li.step-active > span { background: var(--landing-soft); color: var(--landing-ink); border-color: var(--landing-accent); }
.scroll-enhanced [data-scroll-scene] { --scroll-enter: 1; --scroll-exit: 0; translate: 0 calc(var(--scroll-exit) * -24px); }
.scroll-enhanced .landing-ecosystem { transform: translateY(calc((1 - var(--scroll-enter)) * 64px)); }
.scroll-enhanced .landing-connection-heading { transform: translateY(calc((1 - var(--scroll-enter)) * 64px)); }
.scroll-enhanced .landing-steps li { transform: translateY(calc((1 - var(--scroll-enter)) * 20px)); }
.scroll-enhanced .landing-code-frame { transform: perspective(1200px) rotateX(calc((1 - var(--scroll-enter)) * 16deg)) scale(calc(.88 + var(--scroll-enter) * .12)); }
.scroll-enhanced .landing-feature, .scroll-enhanced .landing-faq, .scroll-enhanced .landing-closing { transform: translateY(calc((1 - var(--scroll-enter)) * 64px)); }
.scroll-enhanced .landing-hero-copy { transform: translateY(calc(var(--hero-progress, 0) * -20px)); }
.scroll-enhanced .landing-hero-visual { transform: translateY(calc(var(--hero-progress, 0) * -32px)); }
.scroll-enhanced [data-scroll-scene]:has(:focus-visible) { translate: none; transform: none; }
@media (min-width: 851px) and (min-height: 681px) {
  .scroll-enhanced .landing-hero { min-height: 180svh; }
  .scroll-enhanced .landing-hero-stage {
    position: sticky;
    top: var(--hero-sticky-top);
    min-height: calc(100svh - var(--hero-sticky-top) - 28px);
    padding-block: 32px 64px;
  }
  .scroll-enhanced .landing-hero-copy {
    transform: translateY(calc(var(--hero-progress, 0) * -44px)) scale(calc(1 - var(--hero-progress, 0) * .08));
    transform-origin: left center;
    opacity: calc(1 - var(--hero-progress, 0) * .5);
  }
  .scroll-enhanced .landing-hero-copy:focus-within { opacity: 1; }
  .scroll-enhanced .landing-hero-visual {
    transform: translateX(calc(var(--hero-progress, 0) * -32px)) scale(calc(1 + var(--hero-progress, 0) * .32));
  }
  .scroll-enhanced .landing-scroll-cue { position: absolute; bottom: 16px; left: 0; right: 0; }
}
@keyframes scroll-invite { 0%, 100% { transform: translateY(0); } 50% { transform: translateY(5px); } }

@media (max-width: 1000px) {
  .landing-hero { --hero-sticky-top: 144px; }
  .landing-nav { flex-wrap: wrap; gap: 12px; }
  .landing-nav-actions { margin-left: auto; }
  .landing-nav-links { order: 3; width: 100%; margin-left: 0; justify-content: center; }
  .landing-hero h1 { font-size: clamp(36px, 5vw, 50px); }
  .landing-hero-stage { min-height: 560px; gap: 24px; }
  .landing-hero-description { font-size: 15px; }
  .landing-hero-actions { gap: 12px; }
  .landing-ecosystem { grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 22px; }
  .landing-ecosystem-copy { grid-column: 1 / -1; display: flex; align-items: baseline; justify-content: space-between; gap: 16px; }
  .landing-ecosystem-copy > span { margin-top: 0; }
  .landing-provider { justify-content: flex-start; }
  .landing-section-heading { align-items: start; }
  .landing-section-heading p { max-width: 280px; }
  .landing-connection, .landing-feature, .landing-faq { scroll-margin-top: 140px; }
}
@media (max-width: 760px) {
  .landing-hero-stage { grid-template-columns: 1fr; min-height: auto; padding-block: 44px 24px; gap: 16px; }
  .landing-hero-copy { max-width: 580px; }
  .landing-hero h1 { font-size: clamp(36px, 6.5vw, 52px); }
  .landing-hero h1:lang(en) { font-size: clamp(38px, 8vw, 52px); }
  .landing-hero-visual { max-width: 440px; justify-self: center; }
  .landing-hero-description { max-width: 520px; margin-top: 22px; }
  .landing-section-heading { flex-direction: column; gap: 12px; margin-bottom: 28px; }
  .landing-section-heading p { max-width: 100%; }
  .landing-connection-body, .landing-faq { grid-template-columns: 1fr; gap: 28px; }
  .landing-steps li { padding-block: 18px; }
  .landing-faq > div > p { max-width: 100%; }
}
@media (max-width: 600px) {
  .landing-ecosystem { grid-template-columns: 1fr; padding: 20px; gap: 20px; }
  .landing-ecosystem-copy { display: block; }
  .landing-ecosystem-copy > span { margin-top: 4px; }
  .landing-provider { gap: 12px; }
  .landing-provider > div { display: flex; flex: 1; align-items: baseline; justify-content: space-between; gap: 12px; }
  .landing-provider strong { font-size: 20px; }
  .landing-provider small { text-align: right; font-size: 12px; }
  .landing-protocol-note { font-size: 10px; text-align: left; }
}
@media (max-width: 480px) {
  .landing-nav-wrap { padding-block: 12px 8px; }
  .landing-nav { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 10px; }
  .landing-brand { font-size: 21px; gap: 8px; }
  .landing-brand .brand-mark { width: 30px; height: 30px; }
  .landing-nav-actions { gap: 3px; }
  .landing-nav-cta { padding: 9px 12px; font-size: 13px; }
  .landing-nav-cta svg { display: none; }
  .landing-nav-links { grid-column: 1 / -1; gap: 6px; justify-content: space-between; }
  .landing-nav-links a { padding: 8px; font-size: 13px; }
  .landing-hero-stage { padding-top: 36px; }
  .landing-intro { margin-bottom: 22px; }
  .landing-hero h1 { font-size: clamp(32px, 8.8vw, 42px); }
  .landing-hero-description { font-size: 15px; }
  .landing-hero-actions { gap: 10px; }
  .landing-primary, .landing-secondary { padding-inline: 16px; gap: 12px; font-size: 13px; }
  .landing-hero-benefits { gap: 10px 16px; font-size: 12px; margin-top: 22px; }
  .landing-closing { flex-wrap: wrap; gap: 18px; padding: 22px; }
  .landing-closing .landing-primary { width: 100%; }
  .landing-footer { gap: 12px; font-size: 12px; }
}
html:not(.dark) .landing-primary, html:not(.dark) .landing-nav-cta { background: linear-gradient(135deg, #246de0, #123f9a); color: #fff; box-shadow: inset 0 1px #ffffff50, 0 8px 22px #245bbb30; }
@media (max-width: 380px) {
  .landing-header { padding-inline: 16px; }
  .landing-nav { column-gap: 6px; }
  .landing-brand { font-size: 18px; gap: 5px; }
  .landing-brand .brand-mark { width: 25px; height: 25px; }
  .landing-icon-button { width: 28px; }
  .landing-nav-cta { padding-inline: 9px; }
}
html:not(.dark) .landing-secondary { background: #f5fbff; border-color: #ffffffb0; box-shadow: inset 0 1px #fff, 0 8px 25px -16px #2350a4; }
:global(html:not(.dark) .landing-request-example) { --code-bg: #10203c; --code-ink: #eff7ff; --code-muted: #b4c8e8; --code-border: #30496a; --code-accent: var(--blue-on-dark); --code-string: #c4e1ff; }
@media (prefers-reduced-motion: reduce) {
  *, *::before, *::after { animation: none !important; transition: none !important; }
}
</style>
