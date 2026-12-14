<script setup lang="ts">
import { computed, ref } from 'vue'
import type { HostTrendPoint } from '@/types/domain'
import { formatClockOnly } from './hostFormat'

const props = defineProps<{
  samples: HostTrendPoint[]
  metric: 'cpuPct' | 'memPct'
  label: string
}>()

const cursor = ref<number | null>(null)
// Each step is one report, not a wall-clock interval. Keep both charts on 0–100%.
const points = computed(() => props.samples.map((sample, i) => {
  const value = sample[props.metric]
  const valid = !sample.isRepeated && value != null && Number.isFinite(value)
  return {
    x: 100 * i / Math.max(1, props.samples.length - 1),
    y: valid ? 100 - Math.max(0, Math.min(100, value)) : null,
    text: sample.isRepeated ? '旧样本' : valid ? `${Number(value.toFixed(1))}%` : '缺测',
    time: formatClockOnly(sample.at),
  }
}))
const path = computed(() => points.value.map((point, i, all) => {
  if (point.y === null) return ''
  // A missing or repeated report must interrupt the line, not turn into a zero.
  return `${all[i - 1]?.y == null ? 'M' : 'L'}${point.x},${point.y}`
}).join(' '))
const current = computed(() => cursor.value === null ? null : points.value[cursor.value])

function inspect(event: PointerEvent) {
  const { left, width } = (event.currentTarget as HTMLElement).getBoundingClientRect()
  const ratio = Math.min(1, Math.max(0, (event.clientX - left) / width))
  cursor.value = Math.round(ratio * (points.value.length - 1))
}
</script>

<template>
  <div v-if="path.includes('L')" class="relative cursor-crosshair" :aria-label="`${label} 最近 ${points.length} 次上报`"
    @pointermove="inspect" @pointerdown="inspect" @pointerleave="cursor = null" @pointercancel="cursor = null">
    <svg class="h-full w-full overflow-visible text-[var(--ll-trend)]" viewBox="0 0 100 100"
      preserveAspectRatio="none" aria-hidden="true">
      <path d="M0,100 H100" stroke="var(--ll-border)" vector-effect="non-scaling-stroke" />
      <path :d="path" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"
        stroke-linejoin="round" vector-effect="non-scaling-stroke" />
    </svg>
    <div v-if="current" class="pointer-events-none absolute inset-y-0 w-px bg-ink-muted" :style="{ left: `${current.x}%` }" aria-hidden="true">
      <span v-if="current.y !== null" class="absolute size-[8px] -translate-x-1/2 -translate-y-1/2 rounded-full bg-[var(--ll-trend)] ring-2 ring-card" :style="{ top: `${current.y}%` }" />
    </div>
    <span v-if="current" class="pointer-events-none absolute bottom-full left-1/2 z-10 mb-1 -translate-x-1/2 whitespace-nowrap rounded-md border border-border bg-card px-1.5 py-1 font-mono-num text-[11px] text-ink shadow-sm" aria-hidden="true">
      {{ current.time }} · {{ current.text }}
    </span>
    <table class="sr-only">
      <caption>{{ label }} 最近 {{ points.length }} 次上报</caption>
      <tbody><tr v-for="(point, i) in points" :key="i"><th>{{ point.time }}</th><td>{{ point.text }}</td></tr></tbody>
    </table>
  </div>
  <div v-else class="flex items-center text-[12px] text-ink-muted">暂无连续采样</div>
</template>
