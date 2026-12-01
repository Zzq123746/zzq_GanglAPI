<template>
  <dialog v-if="playing" ref="dialog" class="brand-intro" :style="timingStyle" :aria-label="slogan" @cancel.prevent="finish">
    <div class="curtain" aria-hidden="true">
      <svg class="filaments" viewBox="0 0 1440 800" preserveAspectRatio="xMidYMid slice" fill="none">
        <path d="M-160 520 C230 120 725 740 1600 140 M-140 525 C270 168 720 751 1600 160" />
        <path d="M-140 700 C300 860 790 -55 1570 235 M-150 680 C340 840 825 -44 1570 213" />
        <path d="M-40 160 C420 245 900 -45 1510 135" />
      </svg>
    </div>
    <div class="signature" aria-hidden="true">
      <svg viewBox="0 0 582 104" lang="zh-CN">
        <g v-for="(glyph, i) in introLettering" :key="i" :transform="`translate(${6 + i * 90 - (i > 2 ? 60 : 0)} 0)`">
          <path
            v-for="(stroke, j) in glyph" :key="j" :d="stroke" pathLength="1" class="intro-stroke"
            :style="{ animationDelay: (glyphStarts[i] + j * strokeStep) + 'ms' }"
          />
        </g>
      </svg>
    </div>
    <div class="logo-echo" aria-hidden="true"><BrandMark :src="logo" /></div>
    <button class="intro-skip" type="button" @click="finish">{{ t('experience.skipIntro') }} <span aria-hidden="true">↗</span></button>
  </dialog>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { BRAND_SLOGAN } from '@/constants/branding'
import { introLettering } from './introLettering'
import BrandMark from './BrandMark.vue'

const props = defineProps<{ target?: HTMLElement; logo: string }>()
const { t } = useI18n()
const slogan = BRAND_SLOGAN
const playing = ref(false)
const dialog = ref<HTMLDialogElement>()
const storageKey = 'gangl.home.intro.seen'
// Give dense characters their full writing time before starting the next one.
const strokeStep = 55
const strokeDuration = 300
const glyphStarts: number[] = []
let nextGlyph = 120
for (const glyph of introLettering) {
  glyphStarts.push(nextGlyph)
  nextGlyph += glyph.length * strokeStep + 80
}
const writingEnd = nextGlyph - 80 - strokeStep + strokeDuration
const flightStart = writingEnd + 1050
const flightDuration = 1250
const arrival = flightStart + flightDuration
const revealStart = arrival + 350
const revealDuration = 850
const timingStyle = {
  '--stroke-time': strokeDuration + 'ms',
  '--flight-start': flightStart + 'ms',
  '--flight-time': flightDuration + 'ms',
  '--logo-start': (arrival - 220) + 'ms',
  '--reveal-start': revealStart + 'ms',
  '--reveal-time': revealDuration + 'ms',
}
let timeout: number | undefined
let motion: MediaQueryList | undefined

function alignLogo() {
  const box = props.target?.getBoundingClientRect()
  if (!box || !dialog.value || !box.width || !box.height) return false
  const { style } = dialog.value
  style.setProperty('--logo-x', (box.left + box.width / 2) + 'px')
  style.setProperty('--logo-y', (box.top + box.height / 2) + 'px')
  style.setProperty('--logo-size', box.width + 'px')
  return true
}

function finish() {
  window.clearTimeout(timeout)
  window.removeEventListener('resize', alignLogo)
  motion?.removeEventListener?.('change', finish)
  if (dialog.value?.open) dialog.value.close()
  playing.value = false
}

onMounted(async () => {
  motion = window.matchMedia?.('(prefers-reduced-motion: reduce)')
  if (motion?.matches || window.location.hash || window.scrollY > 0) return
  try {
    if (sessionStorage.getItem(storageKey)) return
  } catch { /* Private browsing can disable storage. */ }
  playing.value = true
  await nextTick()
  if (!dialog.value?.showModal || !alignLogo()) {
    finish()
    return
  }
  dialog.value.showModal()
  alignLogo()
  try {
    sessionStorage.setItem(storageKey, '1')
  } catch { /* Playback still works without storage. */ }
  window.addEventListener('resize', alignLogo)
  motion?.addEventListener?.('change', finish)
  timeout = window.setTimeout(finish, revealStart + revealDuration)
})
onBeforeUnmount(finish)
</script>

<style scoped>
.brand-intro {
  position: fixed;
  inset: 0;
  width: 100%;
  height: 100%;
  max-width: none;
  max-height: none;
  margin: 0;
  padding: 0;
  border: 0;
  overflow: hidden;
  background: transparent;
  color: var(--landing-accent);
  touch-action: none;
}
.brand-intro::backdrop { background: transparent; }
:global(html:has(.brand-intro[open])) { overflow: hidden; }
.curtain, .signature { position: absolute; inset: 0; }
.curtain {
  background: radial-gradient(ellipse at 50% 48%, var(--landing-soft), var(--landing-bg) 73%);
  animation: reveal-home var(--reveal-time) var(--reveal-start) ease-in-out both;
}
.curtain::after {
  content: '';
  position: absolute;
  inset: 0;
  background: radial-gradient(ellipse 220px 160px at var(--logo-x) var(--logo-y),
    color-mix(in srgb, var(--landing-accent) 22%, transparent), transparent);
  animation: focus-light var(--flight-time) var(--flight-start) ease-out both;
}
.filaments { width: 100%; height: 100%; stroke: var(--landing-accent); stroke-width: 1; opacity: .18; }
.signature {
  display: grid;
  place-items: center;
  animation: land-on-logo var(--flight-time) var(--flight-start) cubic-bezier(.42,0,.24,1) both;
}
.signature svg { width: min(82vw, 1000px, 320vh); overflow: visible; }
.intro-stroke {
  fill: none;
  stroke: currentColor;
  stroke-width: 7.8;
  stroke-linecap: round;
  stroke-linejoin: round;
  stroke-dasharray: 1;
  animation: pen-stroke var(--stroke-time) ease-in-out both;
}
.signature g:nth-last-child(-n+2) .intro-stroke { stroke-width: 6.8; }
.logo-echo {
  position: absolute;
  left: var(--logo-x);
  top: var(--logo-y);
  width: var(--logo-size);
  aspect-ratio: 1;
  transform: translate(-50%, -50%);
  animation: receive-mark 600ms var(--logo-start) both;
}
.logo-echo .brand-mark { display: block; width: 100%; height: 100%; }
.logo-echo::before {
  content: '';
  position: absolute;
  inset: -28%;
  border: 1.5px solid var(--landing-accent);
  border-radius: 50%;
  box-shadow: 0 0 16px color-mix(in srgb, var(--landing-accent) 48%, transparent);
  animation: ripple 1100ms var(--logo-start) both;
}
.intro-skip {
  position: absolute;
  right: max(24px, env(safe-area-inset-right));
  bottom: max(20px, env(safe-area-inset-bottom));
  padding: 10px 14px;
  border: 1px solid var(--landing-line);
  border-radius: 999px;
  color: var(--landing-ink);
  background: var(--landing-surface);
  font-size: 13px;
}
.intro-skip span { margin-inline-start: 6px; }
.intro-skip:focus-visible { outline: 2px solid var(--landing-accent); outline-offset: 3px; }
@keyframes pen-stroke {
  from { opacity: 0; stroke-dashoffset: 1; }
  1% { opacity: 1; }
  to { opacity: 1; stroke-dashoffset: 0; }
}
@keyframes land-on-logo {
  from { transform: translate(0, 0) scale(1); }
  45% { transform: translate(calc((var(--logo-x) - 50%) * .40), calc((var(--logo-y) - 50%) * .56)) scale(.61); }
  94% { opacity: 1; }
  to { transform: translate(calc(var(--logo-x) - 50%), calc(var(--logo-y) - 50%)) scale(.012); opacity: 0; }
}
@keyframes focus-light { from { opacity: 0; } to { opacity: 1; } }
@keyframes receive-mark { from { opacity: 0; } 32%, to { opacity: 1; } }
@keyframes ripple { from { opacity: 0; transform: scale(.6); } 30% { opacity: .8; } to { opacity: 0; transform: scale(1.8); } }
@keyframes reveal-home { from { opacity: 1; } to { opacity: 0; } }
</style>
