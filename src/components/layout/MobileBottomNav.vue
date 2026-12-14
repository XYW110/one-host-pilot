<script setup lang="ts">
import { Ellipsis, Layers, Server, Sparkles } from 'lucide-vue-next'
import { RouterLink } from 'vue-router'
import { useClaudeStore } from '@/stores/claude'

defineProps<{ activeKey: string }>()
defineEmits<{ ai: []; more: [] }>()
const { pendingApprovalsCount, isResponding } = useClaudeStore()
</script>

<template>
  <nav
    aria-label="底部导航"
    class="mobile-bottom-nav fixed inset-x-0 bottom-0 z-30 grid grid-cols-4 border-t border-border bg-card text-[13px] text-ink-muted lg:hidden"
  >
    <RouterLink to="/" :data-active="activeKey === 'servers'">
      <Server class="size-[19px]" />
      总览
    </RouterLink>
    <RouterLink to="/services" :data-active="activeKey === 'services'">
      <Layers class="size-[19px]" />
      服务
    </RouterLink>
    <button type="button" :aria-label="pendingApprovalsCount ? `AI，${pendingApprovalsCount} 项待批` : '打开 AI 助手'" @click="$emit('ai')">
      <span class="relative">
        <Sparkles class="size-[19px] text-marker" />
        <span
          v-if="pendingApprovalsCount"
          class="font-mono-num absolute -top-1 left-full rounded-full bg-status-warn-bg px-1 text-[12px] leading-tight text-status-warn"
        >{{ pendingApprovalsCount }}</span>
        <span v-else-if="isResponding" class="absolute -right-1 top-0 size-1.5 animate-pulse rounded-full bg-[var(--ll-ok-bar)]" />
      </span>
      AI
    </button>
    <button type="button" aria-haspopup="dialog" :data-active="activeKey !== 'servers' && activeKey !== 'services'" @click="$emit('more')">
      <Ellipsis class="size-[19px]" />
      更多
    </button>
  </nav>
</template>

<style scoped>
.mobile-bottom-nav {
  height: var(--mobile-nav-space);
  padding: 0 env(safe-area-inset-right, 0px) env(safe-area-inset-bottom, 0px) env(safe-area-inset-left, 0px);
}
.mobile-bottom-nav > * {
  display: flex;
  flex-direction: column;
  gap: 2px;
  cursor: pointer;
  align-items: center;
  justify-content: center;
}
.mobile-bottom-nav > [data-active='true'] {
  color: var(--sb-active-fg);
  font-weight: 600;
  box-shadow: inset 0 2px var(--sb-active-bar);
}
/* Sheets and dialogs are portaled to body. Focus also covers keyboards that resize the layout viewport. */
:global(body:has([role='dialog'], [role='alertdialog'], textarea:focus, [contenteditable='true']:focus, input:not([type='checkbox'], [type='radio'], [type='range']):focus) .mobile-bottom-nav) {
  display: none;
}
</style>
