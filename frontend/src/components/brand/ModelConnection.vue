<template>
  <div
    ref="diagram"
    class="model-connection"
    role="group"
    :aria-label="t('experience.architecture')"
    :data-paused="paused"
    :data-manual="playback === 'manual'"
  >
    <div class="connection-map">
      <svg class="connection-lines" viewBox="0 0 600 480" fill="none" aria-hidden="true">
        <defs>
          <linearGradient :id="`${id}-alloy`" gradientUnits="userSpaceOnUse" x1="0" x2="448" y1="240" y2="346">
            <stop stop-color="var(--band-shadow)" stop-opacity=".4" />
            <stop offset=".20" stop-color="var(--band-face)" stop-opacity=".8" />
            <stop offset=".40" stop-color="var(--band-highlight)" stop-opacity=".91" />
            <stop offset=".58" stop-color="var(--band-face)" stop-opacity=".9" />
            <stop offset=".78" stop-color="var(--band-shadow)" stop-opacity=".72" />
            <stop offset="1" stop-color="var(--band-face)" stop-opacity=".32" />
          </linearGradient>
          <linearGradient :id="`${id}-rim`" gradientUnits="userSpaceOnUse" x1="4" x2="476" y1="240" y2="340">
            <stop stop-color="var(--orbit-line)" stop-opacity=".3" />
            <stop offset=".24" stop-color="var(--band-highlight)" />
            <stop offset=".47" stop-color="var(--packet)" />
            <stop offset=".74" stop-color="var(--orbit-line)" stop-opacity=".7" />
            <stop offset="1" stop-color="var(--band-highlight)" stop-opacity=".32" />
          </linearGradient>
          <linearGradient :id="`${id}-axis`" x1="0" x2="1" y1="0" y2="1">
            <stop stop-color="var(--orbit-line)" stop-opacity=".16" />
            <stop offset=".46" stop-color="var(--band-face)" stop-opacity=".76" />
            <stop offset="1" stop-color="var(--orbit-line)" stop-opacity=".4" />
          </linearGradient>
          <path :id="`${id}-orbit`" d="M-5 248a243 84 0 1 1 486 0a243 84 0 1 1 -486 0Z" pathLength="100" />
          <path :id="`${id}-edge`" d="M-5 248a243 84 0 0 0 486 0" />
          <clipPath :id="`${id}-front`"><rect x="-10" y="248" width="500" height="88" /></clipPath>
        </defs>
        <g class="network-orbits">
          <g transform="rotate(-28 238 248)">
            <path d="M-5 248a243 84 0 0 1 486 0a243 76 0 0 0 -486 0Z" :fill="`url(#${id}-alloy)`" opacity=".23" />
            <use :href="`#${id}-orbit`" :stroke="`url(#${id}-rim)`" opacity=".44" />
            <use :href="`#${id}-orbit`" class="orbit-marker marker-far" />
          </g>
          <g transform="rotate(25 424 140)" :stroke="`url(#${id}-axis)`">
            <ellipse cx="424" cy="140" rx="147" ry="97" stroke-width=".9" />
            <ellipse class="orbit-dotted" cx="424" cy="140" rx="153" ry="102" />
          </g>
        </g>
        <path class="network-inlet" :d="inlet" />
        <path
          v-for="(item, index) in models"
          :key="item.icon"
          :d="item.route"
          class="network-track"
          :class="{ selected: selected === index }"
        />
        <g :key="sequence" class="route-signal">
          <path :d="inlet" pathLength="100" class="inlet-packet" />
          <path :d="model.route" pathLength="100" class="signal-tail" />
          <path :d="model.route" pathLength="100" class="signal-head" @animationend="finishCycle" />
        </g>
      </svg>

      <div class="connection-key" aria-hidden="true">
        <span :key="sequence" class="gateway-flash"></span>
        <span class="gateway-type">
          <span class="gateway-api"><i>{</i>API<i>}</i></span>
          <small>Gateway</small>
        </span>
      </div>

      <!-- The near half passes in front of the gateway and behind the clickable nodes. -->
      <svg class="orbit-foreground" viewBox="0 0 600 480" fill="none" aria-hidden="true">
        <g class="network-orbits">
          <g transform="rotate(-28 238 248)">
            <path class="band-surface" d="M-5 248a243 84 0 0 0 486 0a243 76 0 0 1 -486 0Z" :fill="`url(#${id}-alloy)`" />
            <path d="M-5 248a243 76 0 0 0 486 0" :stroke="`url(#${id}-rim)`" opacity=".6" stroke-width=".8" />
            <use :href="`#${id}-edge`" :stroke="`url(#${id}-rim)`" stroke-width="1.4" />
            <path class="band-ticks" d="M200 324.1v4.4 M183.3 323v4.4 M167 321.6v4.3 M150.9 319.9v5.9 M135.3 317.8v4.1 M120.2 315.3v3.9 M105.7 312.6v3.8" />
            <g :clip-path="`url(#${id}-front)`"><use :href="`#${id}-orbit`" class="orbit-marker" /></g>
          </g>
        </g>
      </svg>

      <div class="connection-models">
        <button
          v-for="(item, index) in models"
          :key="item.icon"
          type="button"
          :aria-pressed="selected === index"
          :aria-controls="`${id}-preview`"
          :style="{ left: (item.x / 600) * 100 + '%', top: (item.y / 480) * 100 + '%' }"
          @click="select(index)"
        >
          <span class="node-icon">
            <ModelIcon :model="item.icon" size="30px" aria-hidden="true" />
            <span v-if="selected === index" :key="sequence" class="node-echo" aria-hidden="true"></span>
          </span>
          <span class="node-label">{{ item.name }}<small>{{ item.protocol }}</small></span>
        </button>
      </div>

      <span class="connection-origin"><Icon name="terminal" size="sm" aria-hidden="true" />{{ t('experience.flowApp') }}</span>
    </div>

    <div class="connection-caption">
      <div class="caption-heading">
        <span class="caption-label">{{ t('experience.protocolPreview') }}<span class="compact-protocol"> · {{ model.protocol }}</span></span>
        <button class="connection-playback" type="button" :aria-label="playbackLabel" :title="playbackLabel" @click="togglePlayback">
          <svg viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
            <path v-if="playback === 'auto'" d="M4 3h2.5v10H4zm5.5 0H12v10H9.5z" />
            <path v-else d="M4.5 2.8a.6.6 0 0 1 .9-.5l8 5.2a.6.6 0 0 1 0 1l-8 5.2a.6.6 0 0 1-.9-.5z" />
          </svg>
        </button>
      </div>
      <div :id="`${id}-preview`" class="endpoint" :aria-live="playback === 'manual' ? 'polite' : 'off'" aria-atomic="true">
        <span>POST</span><code>{{ model.path }}</code>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { useDocumentVisibility, useIntersectionObserver } from '@vueuse/core'
import Icon from '@/components/icons/Icon.vue'
import ModelIcon from '@/components/common/ModelIcon.vue'

const { t } = useI18n()
const id = useId()
const diagram = ref<HTMLElement>()
const inView = ref(true)
const visibility = useDocumentVisibility()
useIntersectionObserver(diagram, ([entry]) => {
  if (entry) inView.value = entry.isIntersecting
})

// A route and its button share the same endpoint in the 600 × 480 drawing.
const inlet = 'M300 444 V232'
const models = [
  { name: 'OpenAI', icon: 'gpt', protocol: 'Responses API', path: '/v1/responses', x: 166, y: 79, curve: 'C280 163 254 102' },
  { name: 'Anthropic', icon: 'claude', protocol: 'Messages API', path: '/v1/messages', x: 460, y: 124, curve: 'C357 210 370 143' },
  { name: 'Gemini', icon: 'gemini', protocol: 'GenerateContent API', path: '/v1beta/models/{model}:generateContent', x: 448, y: 322, curve: 'C369 237 379 302' },
].map(item => ({ ...item, route: `M300 232 ${item.curve} ${item.x} ${item.y}` }))

const selected = ref(0)
const model = computed(() => models[selected.value])
const sequence = ref(0)
const playback = ref<'auto' | 'manual' | 'paused'>('auto')
const paused = computed(() => playback.value === 'paused' || !inView.value || visibility.value === 'hidden')
const playbackLabel = computed(() => t(playback.value === 'auto' ? 'experience.protocolPause' : 'experience.protocolPlay'))

function select(index: number) {
  playback.value = 'manual'
  selected.value = index
  sequence.value++
}

function finishCycle() {
  if (playback.value !== 'auto' || paused.value) return
  selected.value = (selected.value + 1) % models.length
  sequence.value++
}

function togglePlayback() {
  if (playback.value === 'auto') {
    playback.value = 'paused'
  } else {
    if (playback.value === 'manual') sequence.value++
    playback.value = 'auto'
  }
}
</script>

<style scoped>
.model-connection {
  --orbit-line: #477fae;
  --route-lit: #175db6;
  --band-shadow: #2e598d;
  --band-face: #608fbe;
  --band-highlight: #d4f3ff;
  --packet: #ffffff;
  --packet-glow: #4badec;
  --glass-rim: #779fcb;
  --glass-face: #f2f8ff;
  --glass-depth: #bad6f3;
  --glass-ink: #15355f;
  --orbit-surface: #edf6ff;
  --cycle: 5.4s;
  --play-state: running;
  color: var(--landing-ink);
  width: 100%;
  min-width: 0;
  container-type: inline-size;
}
.dark .model-connection {
  --orbit-line: #4b6382;
  --route-lit: #789bc3;
  --band-shadow: #1b2b42;
  --band-face: #3c5674;
  --band-highlight: #6982a1;
  --packet: #b3c9e2;
  --packet-glow: #587da5;
  --glass-rim: #33465e;
  --glass-face: #1b283c;
  --glass-depth: #111a2b;
  --glass-ink: #f2f7ff;
  --orbit-surface: #101827;
}
.model-connection[data-paused='true'] { --play-state: paused; }

.connection-map { position: relative; isolation: isolate; aspect-ratio: 600 / 480; }
.connection-map::before {
  content: '';
  position: absolute;
  inset: 9% 10% 13%;
  pointer-events: none;
  background: radial-gradient(ellipse at 47% 53%, color-mix(in srgb, var(--packet-glow) 16%, transparent), transparent 66%);
}
.connection-lines, .orbit-foreground { position: absolute; inset: 0; width: 100%; height: 100%; pointer-events: none; }
.network-orbits { transform-box: view-box; transform-origin: 50% 48.333%; transform: rotate(calc(var(--hero-progress, 0) * 6deg)); }
.orbit-dotted { stroke-width: 1.35; stroke-linecap: round; stroke-dasharray: .3 9; opacity: .76; }
.band-ticks { stroke: var(--band-shadow); stroke-opacity: .78; stroke-linecap: round; stroke-width: 1.05; }
.orbit-marker {
  stroke: var(--packet);
  stroke-width: 3.5;
  stroke-dasharray: .48 99.52;
  stroke-linecap: round;
  stroke-dashoffset: 13;
  animation: orbit-lap 17s linear infinite;
  animation-play-state: var(--play-state);
}
.dark .band-surface { opacity: .45; }
.marker-far { opacity: .57; stroke-width: 2.4; }
.model-connection[data-manual='true'] .orbit-marker { animation-play-state: paused; }
@keyframes orbit-lap { to { stroke-dashoffset: -87; } }
.network-inlet { stroke: var(--orbit-line); stroke-opacity: .62; stroke-width: 1.3; stroke-dasharray: 2.5 6; }
.network-track { stroke: var(--orbit-line); stroke-opacity: .28; stroke-width: 1.5; transition: stroke .24s, stroke-opacity .24s; }
.network-track.selected { stroke: var(--route-lit); stroke-opacity: .92; }

.route-signal path {
  stroke-linecap: round;
  stroke-dasharray: var(--length) 130;
  opacity: 0;
  animation-duration: var(--cycle);
  animation-fill-mode: both;
  animation-play-state: var(--play-state);
  animation-timing-function: linear;
}
.inlet-packet { --length: 7; stroke: var(--packet); stroke-width: 2.8; filter: drop-shadow(0 0 3px var(--packet-glow)); animation-name: uplink; }
.signal-head { --length: 2; stroke: var(--packet); stroke-width: 3.5; animation-name: transmit; }
.signal-tail { --length: 11; stroke: var(--packet-glow); stroke-width: 3.8; filter: drop-shadow(0 0 3px var(--packet-glow)); animation-name: transmit; }
@keyframes uplink {
  0%, 3% { stroke-dashoffset: var(--length); opacity: 0; }
  8% { opacity: 1; }
  29% { stroke-dashoffset: -99; opacity: 1; }
  32%, 100% { stroke-dashoffset: -104; opacity: 0; }
}
@keyframes transmit {
  0%, 28% { stroke-dashoffset: var(--length); opacity: 0; }
  35% { opacity: 1; }
  65% { stroke-dashoffset: calc(var(--length) - 100); opacity: 1; }
  70%, 100% { stroke-dashoffset: -100; opacity: 0; }
}

.connection-key {
  position: absolute;
  left: 50%;
  top: 48.333%;
  width: 24%;
  aspect-ratio: 1;
  transform: translate(-50%, -50%);
  display: grid;
  place-items: center;
  border: 1px solid transparent;
  border-radius: 30%;
  background:
    linear-gradient(152deg, var(--glass-face), var(--glass-depth) 84%) padding-box,
    linear-gradient(145deg, var(--band-highlight), var(--glass-rim) 38%, var(--band-shadow) 66%, var(--glass-rim)) border-box;
  color: var(--glass-ink);
  box-shadow: 0 1px 0 3px color-mix(in srgb, var(--glass-rim) 20%, transparent), 0 8px 26px -8px color-mix(in srgb, var(--band-shadow) 60%, transparent);
}
.connection-key::before {
  content: '';
  position: absolute;
  inset: 4px;
  border-radius: 28%;
  border: 1px solid color-mix(in srgb, var(--glass-rim) 24%, transparent);
}
.gateway-type { display: grid; justify-items: center; gap: clamp(2px, .8cqi, 5px); }
.gateway-api { display: flex; align-items: center; gap: .21em; font: 550 clamp(20px, 5.45cqi, 33px)/1.05 var(--landing-font); letter-spacing: -.055em; }
.gateway-api i { color: var(--route-lit); font: 350 1.13em/.9 ui-monospace, monospace; }
.gateway-type small { color: var(--landing-muted); font-size: clamp(9px, 1.95cqi, 12px); }
.gateway-flash {
  position: absolute;
  inset: -1px;
  border: 1px solid var(--packet-glow);
  border-radius: inherit;
  opacity: 0;
  animation: gateway-receive var(--cycle) ease-out both;
  animation-play-state: var(--play-state);
}
@keyframes gateway-receive {
  0%, 18%, 61%, 100% { opacity: 0; }
  29% { opacity: .92; box-shadow: inset 0 0 14px color-mix(in srgb, var(--packet-glow) 17%, transparent), 0 0 18px color-mix(in srgb, var(--packet-glow) 42%, transparent); }
}

.connection-models button {
  position: absolute;
  --diameter: clamp(44px, 11.5cqi, 70px);
  width: var(--diameter);
  height: var(--diameter);
  transform: translate(-50%, -50%);
  border-radius: 50%;
  color: var(--landing-muted);
}
.node-icon {
  display: grid;
  place-items: center;
  position: relative;
  height: 100%;
  border: 1px solid color-mix(in srgb, var(--glass-rim) 70%, var(--orbit-surface));
  border-radius: inherit;
  background: linear-gradient(150deg, var(--glass-face), var(--orbit-surface) 72%);
  box-shadow: inset 0 1px 0 #ffffff28, 0 4px 10px -6px var(--band-shadow);
  transition: border-color .25s, color .25s, box-shadow .25s;
}
.node-icon svg { width: 49%; height: 49%; }
.node-icon :deep(path) { fill: currentColor; }
.node-label {
  position: absolute;
  left: 50%;
  top: calc(100% + clamp(4px, 1.1cqi, 7px));
  transform: translateX(-50%);
  color: var(--landing-ink);
  font-size: clamp(12px, 2.7cqi, 16px);
  font-weight: 550;
  line-height: 1.25;
  white-space: nowrap;
  text-align: center;
}
.node-label small { display: block; margin-top: 3px; color: var(--landing-muted); font-size: clamp(9px, 1.95cqi, 12px); font-weight: 450; }
.connection-models button[aria-pressed='true'] .node-icon {
  color: var(--route-lit);
  border-color: var(--route-lit);
  box-shadow: inset 0 0 10px color-mix(in srgb, var(--packet-glow) 14%, transparent), 0 0 0 4px color-mix(in srgb, var(--packet-glow) 11%, transparent), 0 0 18px color-mix(in srgb, var(--packet-glow) 20%, transparent);
}
.node-echo {
  position: absolute;
  inset: -2px;
  border: 1px solid var(--route-lit);
  border-radius: inherit;
  opacity: 0;
  animation: node-receive var(--cycle) ease-out both;
  animation-play-state: var(--play-state);
}
@keyframes node-receive {
  0%, 51% { opacity: 0; transform: scale(1); }
  62% { opacity: .75; transform: scale(1.04); }
  82%, 100% { opacity: 0; transform: scale(1.32); }
}
.connection-models button:hover .node-icon { border-color: var(--route-lit); color: var(--route-lit); }
.model-connection button:focus-visible { outline: 2px solid var(--landing-accent); outline-offset: 4px; }
.connection-origin {
  position: absolute;
  left: 50%;
  top: 92.5%;
  transform: translate(-50%, -50%);
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 6px 11px;
  border: 1px solid color-mix(in srgb, var(--glass-rim) 55%, transparent);
  border-radius: 7px;
  background: var(--orbit-surface);
  color: var(--landing-ink);
  font-size: clamp(10px, 2.1cqi, 13px);
  line-height: 1.35;
  white-space: nowrap;
}
.connection-origin svg { width: 1.2em; height: 1.2em; }

.node-label, .gateway-type small, .caption-label {
  font-family: var(--experience-caption-font);
  font-style: normal;
  letter-spacing: 0;
}
.connection-caption { margin-top: 5px; text-align: center; }
.caption-heading { display: flex; justify-content: center; align-items: center; gap: 5px; min-height: 26px; }
.caption-label { display: block; color: var(--landing-muted); font-size: 11px; }
.compact-protocol { display: none; }
.endpoint { display: flex; justify-content: center; align-items: baseline; gap: .65em; padding: 1px 2px 0; font: 500 clamp(10px, 2.1cqi, 12px)/1.5 ui-monospace, monospace; }
.endpoint span { color: var(--landing-muted); font-size: .88em; }
.endpoint code { min-width: 0; color: var(--landing-accent); overflow-wrap: anywhere; }
.connection-playback {
  display: grid;
  place-items: center;
  width: 26px;
  height: 26px;
  border: 1px solid color-mix(in srgb, var(--glass-rim) 45%, transparent);
  border-radius: 50%;
  color: var(--landing-muted);
}
.connection-playback:hover { color: var(--landing-ink); background: var(--landing-soft); }
.connection-playback svg { width: 12px; height: 12px; }

@container (max-width: 360px) {
  .node-label small { display: none; }
  .compact-protocol { display: inline; }
  .node-label { line-height: 1.15; }
  .connection-origin { padding: 4px 8px; }
}
@media (prefers-reduced-motion: reduce) {
  .route-signal path, .gateway-flash, .node-echo, .orbit-marker { animation: none; }
  .network-track, .node-icon { transition: none; }
  .network-orbits { transform: none; }
  .connection-playback { display: none; }
}
</style>
