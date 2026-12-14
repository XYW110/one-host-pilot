<script setup lang="ts">
import { useThemeStore } from '@/stores/theme'

const { activeThemeChoice, selectTheme, isLooseleaf } = useThemeStore()
const skins = [
  { id: 'geist', label: 'Geist 默认', shortLabel: 'Geist' },
  { id: 'looseleaf', label: '纸墨手绘', shortLabel: '纸墨' },
] as const
</script>

<template>
  <div role="group" aria-label="切换界面风格" class="grid grid-cols-2 gap-0.5 rounded-md border border-border bg-secondary p-0.5">
    <button
      v-for="skin in skins"
      :key="skin.id"
      type="button"
      :aria-pressed="activeThemeChoice === skin.id"
      :title="`切换至「${skin.label}」主题`"
      class="min-h-[40px] cursor-pointer rounded-[4px] px-2 text-[14px] font-medium transition-colors lg:min-h-[26px] lg:text-[13px]"
      :class="activeThemeChoice === skin.id
        ? ['bg-card text-foreground', isLooseleaf ? 'll-ink-shadow-sm' : 'shadow-[var(--ds-shadow-small)]']
        : 'text-muted-foreground hover:text-foreground'"
      @click="selectTheme(skin.id)"
    >
      {{ skin.shortLabel }}
    </button>
  </div>
</template>
