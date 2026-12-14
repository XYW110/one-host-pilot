<script setup lang="ts">
import { computed, ref } from 'vue'
import { withBase } from 'vitepress'

withDefaults(
  defineProps<{
    alt?: boolean
  }>(),
  {
    alt: true,
  },
)

const presets = [
  { id: 'geist', label: 'Geist 夜间', pos: 92 },
  { id: 'split', label: '左右对比', pos: 50 },
  { id: 'looseleaf', label: '纸墨日间', pos: 8 },
] as const

const MIN_POS = 4
const MAX_POS = 96

const splitPos = ref(50)
const isDragging = ref(false)
const rangeFocused = ref(false)
const stageRef = ref<HTMLElement | null>(null)
let activePointerId: number | null = null

const geistPercent = computed(() => Math.round(splitPos.value))
const looseleafPercent = computed(() => 100 - geistPercent.value)
const clipStyle = computed(() => ({
  clipPath: `inset(0 0 0 ${splitPos.value}%)`,
}))
const dividerStyle = computed(() => ({
  left: `${splitPos.value}%`,
}))
const rangeValueText = computed(
  () => `左侧 Vercel Geist 占 ${geistPercent.value}%，右侧 Looseleaf 纸墨手绘占 ${looseleafPercent.value}%`,
)

function clampPos(next: number): number {
  return Math.min(MAX_POS, Math.max(MIN_POS, next))
}

function updateFromClientX(clientX: number): void {
  const el = stageRef.value
  if (!el) return
  const rect = el.getBoundingClientRect()
  if (rect.width <= 0) return
  const ratio = ((clientX - rect.left) / rect.width) * 100
  splitPos.value = clampPos(Math.round(ratio * 10) / 10)
}

function onPointerDown(e: PointerEvent): void {
  if (e.pointerType === 'mouse' && e.button !== 0) return
  if (e.pointerType === 'touch') {
    const rawTarget = e.target as HTMLElement | null
    if (!rawTarget?.closest('.tc-handle-hit')) return
  }
  activePointerId = e.pointerId
  isDragging.value = true
  const target = e.currentTarget as HTMLElement | null
  target?.setPointerCapture?.(e.pointerId)
  updateFromClientX(e.clientX)
}

function onPointerMove(e: PointerEvent): void {
  if (!isDragging.value || activePointerId !== e.pointerId) return
  updateFromClientX(e.clientX)
}

function endDrag(e: PointerEvent): void {
  if (activePointerId !== e.pointerId) return
  const target = e.currentTarget as HTMLElement | null
  if (target?.hasPointerCapture?.(e.pointerId)) {
    target.releasePointerCapture(e.pointerId)
  }
  activePointerId = null
  isDragging.value = false
}

function applyPreset(pos: number): void {
  isDragging.value = false
  splitPos.value = clampPos(pos)
}

function onRangeInput(e: Event): void {
  const input = e.target as HTMLInputElement
  const parsed = Number(input.value)
  if (Number.isFinite(parsed)) {
    isDragging.value = false
    splitPos.value = clampPos(parsed)
  }
}

function isPresetActive(pos: number): boolean {
  return Math.abs(splitPos.value - pos) <= 4
}
</script>

<template>
  <section class="tc-section" :class="{ 'is-alt': alt }">
    <div class="tc-container">
      <div class="tc-header" data-reveal="up" data-reveal-delay="0">
        <span class="tc-eyebrow">DUAL APPEARANCE</span>
        <h2>精密极简与纸墨手绘，一键切换外观</h2>
        <p>
          拖动滑块，对比同一组主机在 <strong>Geist 夜间</strong> 和 <strong>Looseleaf 纸墨日间</strong> 下的显示效果。两套主题都支持浅色和深色模式。
        </p>
      </div>

      <!-- Preset Controls & Split Readout -->
      <div class="tc-controls" data-reveal="up" data-reveal-delay="70">
        <div class="tc-presets" role="group" aria-label="外观对比快捷视角">
          <button
            v-for="preset in presets"
            :key="preset.id"
            type="button"
            class="tc-preset-btn"
            :class="{ active: isPresetActive(preset.pos) }"
            :aria-pressed="isPresetActive(preset.pos)"
            @click="applyPreset(preset.pos)"
          >
            {{ preset.label }}
          </button>
        </div>

        <div class="tc-readout" aria-live="polite">
          <span class="tc-readout-item">
            <i class="tc-dot-geist" />
            Geist {{ geistPercent }}%
          </span>
          <span class="tc-readout-sep" aria-hidden="true">/</span>
          <span class="tc-readout-item">
            <i class="tc-dot-ll" />
            Looseleaf {{ looseleafPercent }}%
          </span>
        </div>
      </div>

      <!-- Interactive Split Compare Stage -->
      <div class="tc-stage-wrap" data-reveal="up" data-reveal-delay="130">
        <div
          ref="stageRef"
          class="tc-stage"
          :class="{ 'is-dragging': isDragging }"
          @pointerdown="onPointerDown"
          @pointermove="onPointerMove"
          @pointerup="endDrag"
          @pointercancel="endDrag"
        >
          <picture class="tc-layer">
            <source media="(max-width: 640px)" :srcset="withBase('/images/preview/geist-mobile.jpg')" />
            <img :src="withBase('/images/preview/geist.jpg')" alt="Geist 夜间服务器总览" loading="lazy" draggable="false" />
          </picture>
          <picture class="tc-layer tc-layer-ll" :style="clipStyle">
            <source media="(max-width: 640px)" :srcset="withBase('/images/preview/paper-mobile.jpg')" />
            <img :src="withBase('/images/preview/paper.jpg')" alt="纸墨日间服务器总览" loading="lazy" draggable="false" />
          </picture>

          <!-- Draggable Split Divider & Handle -->
          <div class="tc-divider" :style="dividerStyle">
            <div class="tc-divider-line" aria-hidden="true" />
            <div
              class="tc-handle-hit"
              :class="{ 'is-focused': rangeFocused }"
            >
              <div class="tc-knob" aria-hidden="true">
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M9 7l-5 5 5 5" />
                  <path d="M15 7l5 5-5 5" />
                </svg>
              </div>
            </div>
          </div>

          <!-- Accessible Keyboard / Screen-Reader Range Fallback -->
          <input
            type="range"
            class="tc-range-sr"
            :min="MIN_POS"
            :max="MAX_POS"
            step="1"
            :value="Math.round(splitPos)"
            aria-label="左右拖动或使用方向键对比 Vercel Geist 与 Looseleaf 纸墨主题"
            :aria-valuetext="rangeValueText"
            @input="onRangeInput"
            @focus="rangeFocused = true"
            @blur="rangeFocused = false"
          />
        </div>

        <p class="tc-caption">
          <a :href="withBase('/demo/')" target="_self">打开 Demo</a>，在顶栏切换主题；手机上请打开「更多」。
        </p>
      </div>
    </div>
  </section>
</template>

<style scoped>
/* ==================== SECTION SHELL ==================== */
.tc-section {
  padding: 84px 0;
  color: var(--lp-text);
  font-family: var(--vp-font-family-base);
}

.tc-section.is-alt {
  background: var(--lp-bg-alt);
  border-top: 1px solid var(--lp-border);
  border-bottom: 1px solid var(--lp-border);
}

.tc-container {
  max-width: 1180px;
  margin: 0 auto;
  padding: 0 24px;
}

.tc-header {
  text-align: center;
  max-width: 680px;
  margin: 0 auto 32px;
}

.tc-eyebrow {
  display: inline-block;
  font-family: var(--vp-font-family-mono);
  font-size: 0.72rem;
  font-weight: 600;
  letter-spacing: 0.08em;
  color: var(--lp-muted);
  margin-bottom: 10px;
}

.tc-header h2 {
  margin: 0 !important;
  padding: 0 !important;
  border: none !important;
  font-size: clamp(1.65rem, 3vw, 2.3rem);
  font-weight: 700;
  letter-spacing: -0.035em;
  line-height: 1.2;
  color: var(--lp-text);
}

.tc-header p {
  margin: 12px 0 0;
  font-size: 0.95rem;
  line-height: 1.68;
  color: var(--lp-muted);
}

.tc-header strong {
  color: var(--lp-text);
  font-weight: 600;
}

/* ==================== CONTROLS BAR ==================== */
.tc-controls {
  max-width: 1040px;
  margin: 0 auto 16px;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.tc-presets {
  display: inline-flex;
  flex-wrap: wrap;
  gap: 4px;
  padding: 4px;
  border-radius: 9px;
  border: 1px solid var(--lp-border);
  background: var(--lp-surface);
}

.tc-preset-btn {
  padding: 6px 13px;
  border-radius: 6px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--lp-muted);
  font-family: var(--vp-font-family-base);
  font-size: 0.8rem;
  font-weight: 550;
  cursor: pointer;
  transition: background 0.15s ease, color 0.15s ease, border-color 0.15s ease;
}

.tc-preset-btn:hover {
  color: var(--lp-text);
  background: var(--lp-surface-hover);
}

.tc-preset-btn:focus-visible {
  outline: none;
  box-shadow: var(--lp-focus-ring);
}

.tc-preset-btn.active {
  background: var(--lp-btn-primary-bg);
  color: var(--lp-btn-primary-fg);
  border-color: var(--lp-btn-primary-bg);
}

.tc-readout {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 6px 12px;
  border-radius: 999px;
  border: 1px solid var(--lp-border);
  background: var(--lp-surface);
  font-family: var(--vp-font-family-mono);
  font-size: 0.74rem;
  font-variant-numeric: tabular-nums;
  color: var(--lp-muted);
}

.tc-readout-item {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.tc-readout-sep {
  color: var(--lp-dim);
}

.tc-dot-geist,
.tc-dot-ll {
  width: 7px;
  height: 7px;
  border-radius: 999px;
  display: inline-block;
}

.tc-dot-geist {
  background: var(--lp-text);
}

.tc-dot-ll {
  background: #c47a14;
}

/* ==================== COMPARE STAGE TOKENS (LIGHT DEFAULT) ==================== */
.tc-stage-wrap {
  max-width: 1040px;
  margin: 0 auto;
}

.tc-stage {
  /* Divider Handle Tokens */
  --hd-rail: #171717;
  --hd-rail-halo: rgba(255, 255, 255, 0.85);
  --hd-knob-bg: #171717;
  --hd-knob-fg: #ffffff;
  --hd-knob-border: #ffffff;

  position: relative;
  border-radius: 12px;
  border: 1px solid var(--lp-border);
  box-shadow: var(--lp-shadow-xl);
  overflow: hidden;
  user-select: none;
  -webkit-user-select: none;
  cursor: ew-resize;
  touch-action: pan-y;
}

/* ==================== DARK MODE TOKENS ==================== */
:root.dark .tc-stage {
  --hd-rail: #ece5d5;
  --hd-rail-halo: rgba(17, 17, 19, 0.82);
  --hd-knob-bg: #e4e4e7;
  --hd-knob-fg: #141417;
  --hd-knob-border: #18181b;
}

/* ==================== SHARED LAYER GEOMETRY (EXACT PIXEL ALIGNMENT) ==================== */
.tc-layer, .tc-layer img {
  display: block;
  aspect-ratio: 1376 / 714;
  height: auto;
  width: 100%;
  box-sizing: border-box;
}

.tc-layer-ll {
  position: absolute;
  inset: 0;
  pointer-events: none;
  will-change: clip-path;
  transition: clip-path 0.36s cubic-bezier(0.22, 1, 0.36, 1);
}

.tc-stage.is-dragging .tc-layer-ll,
.tc-stage.is-dragging .tc-divider {
  transition: none;
}

/* ==================== INTERACTIVE SPLIT DIVIDER ==================== */
.tc-divider {
  position: absolute;
  top: 0;
  bottom: 0;
  z-index: 4;
  width: 0;
  pointer-events: none;
  transition: left 0.36s cubic-bezier(0.22, 1, 0.36, 1);
}

.tc-divider-line {
  position: absolute;
  top: 0;
  bottom: 0;
  left: -1px;
  width: 2px;
  background: var(--hd-rail);
  box-shadow: 0 0 0 1px var(--hd-rail-halo);
}

.tc-handle-hit {
  position: absolute;
  top: 50%;
  left: 0;
  transform: translate(-50%, -50%);
  width: 48px;
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  pointer-events: auto;
  touch-action: none;
  cursor: ew-resize;
}

.tc-knob {
  width: 36px;
  height: 36px;
  border-radius: 999px;
  background: var(--hd-knob-bg);
  color: var(--hd-knob-fg);
  border: 2px solid var(--hd-knob-border);
  box-shadow: 0 4px 16px rgba(0, 0, 0, 0.24);
  display: flex;
  align-items: center;
  justify-content: center;
  transition: transform 0.14s ease, box-shadow 0.14s ease;
}

.tc-knob svg {
  width: 17px;
  height: 17px;
}

.tc-stage:hover .tc-knob {
  transform: scale(1.06);
}

.tc-stage.is-dragging .tc-knob {
  transform: scale(0.96);
}

.tc-handle-hit.is-focused .tc-knob {
  box-shadow: var(--lp-focus-ring);
}

/* Visually hidden accessible range slider for keyboard & assistive tech */
.tc-range-sr {
  position: absolute;
  width: 1px;
  height: 1px;
  padding: 0;
  margin: -1px;
  overflow: hidden;
  clip: rect(0, 0, 0, 0);
  white-space: nowrap;
  border: 0;
}

.tc-caption {
  margin: 14px 0 0;
  text-align: center;
  font-size: 0.8rem;
  line-height: 1.62;
  color: var(--lp-muted);
}

.tc-caption a { color: var(--lp-text); text-decoration: underline; text-underline-offset: 3px; }

/* ==================== REDUCED MOTION ==================== */
@media (prefers-reduced-motion: reduce) {
  .tc-layer-ll,
  .tc-divider,
  .tc-knob,
  .tc-preset-btn {
    transition: none !important;
  }
}

/* ==================== RESPONSIVE ==================== */
@media (max-width: 640px) {
  .tc-section { padding: 56px 0; }
  .tc-controls { justify-content: center; }
  .tc-stage-wrap { max-width: 390px; }
  .tc-layer, .tc-layer img { aspect-ratio: 390 / 844; }
  .tc-preset-btn { min-height: 40px; padding: 6px 8px; font-size: 12px; }
  .tc-knob { width: 32px; height: 32px; }
}
</style>
