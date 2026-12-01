<template>
  <span class="scramble-code" :class="{ 'is-playing': isPlaying }"><code>{{ text }}</code><span ref="animatedText" class="scramble-overlay" aria-hidden="true">{{ text }}</span></span>
</template>

<script setup lang="ts">
import { useScramble } from '@scrambl/vue'

// The parent keys this renderer by protocol so each example has its own animation.
const props = defineProps<{ text: string }>()
const { ref: animatedText, isPlaying } = useScramble({
  text: props.text,
  chars: '01<>/_',
  from: 'left',
  renderMode: 'text',
  duration: 2000,
  ease: 'linear',
  settleDuration: 120,
  settleRate: 45,
  trigger: 'inView',
  playOnMount: false,
  inViewOptions: { threshold: 0.25 },
  onChange(frame) {
    if (!animatedText.value) return
    // Keep the original line breaks and indentation throughout decoding.
    animatedText.value.textContent = props.text.replace(/\S/g, (character, index: number) => frame[index] ?? character)
  },
})
</script>

<style scoped>
.scramble-code { position: relative; display: block; width: max-content; min-width: 100%; white-space: pre; }
code { display: block; color: inherit; font: inherit; }
.scramble-overlay { position: absolute; inset: 0; visibility: hidden; pointer-events: none; user-select: none; }
.is-playing code { opacity: 0; }
.is-playing .scramble-overlay { visibility: visible; }
@media (prefers-reduced-motion: reduce) {
  .is-playing code { opacity: 1; }
  .is-playing .scramble-overlay { visibility: hidden; }
}
</style>
