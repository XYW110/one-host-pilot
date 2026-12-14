<script setup lang="ts">
import { BookOpen, ChevronDown, ExternalLink, RotateCcw } from 'lucide-vue-next'
import { DropdownMenuRoot, DropdownMenuTrigger, DropdownMenuContent, DropdownMenuItem, DropdownMenuPortal } from 'reka-ui'
import { useRouter } from 'vue-router'
import { demoScenes } from '@/lib/demoScenes'

const router = useRouter()
defineProps<{ resetting: boolean }>()
defineEmits<{ reset: [] }>()
</script>

<template>
  <div role="region" aria-label="在线互动演示提示" class="demo-toolbar flex shrink-0 items-center gap-2 border-b border-border bg-background px-3 py-1 text-[13px] text-ink sm:px-4">
    <span class="shrink-0 rounded-md bg-primary px-2 py-0.5 font-mono-num text-[11px] font-semibold tracking-wide text-primary-foreground">DEMO</span>
    <span class="mr-auto truncate text-ink-2"><span class="hidden sm:inline">模拟环境 · 不连接真实主机或模型，请勿填写真实凭据</span><span class="sm:hidden">模拟环境</span></span>
    <DropdownMenuRoot :modal="false">
      <DropdownMenuTrigger class="demo-action gap-1 rounded-md border border-border bg-card px-2 font-medium" aria-label="体验场景">
        体验场景 <ChevronDown :size="14" />
      </DropdownMenuTrigger>
      <DropdownMenuPortal>
        <DropdownMenuContent align="end" :side-offset="6" :collision-padding="8" data-overlay-layer="true" @close-auto-focus.prevent
          class="z-[var(--z-modal)] max-h-[min(75dvh,var(--reka-dropdown-menu-content-available-height))] w-[min(320px,95vw)] overflow-auto rounded-lg border border-border bg-card p-1.5 text-ink shadow-[var(--ll-shadow-sheet)]">
          <p class="px-2.5 py-2 text-[12px] text-ink-muted sm:hidden">不连接真实主机或模型，请勿填写真实凭据。</p>
          <DropdownMenuItem v-for="scene in demoScenes" :key="scene.path"
            class="flex min-h-[50px] cursor-pointer flex-col justify-center rounded-md px-2.5 py-1.5 outline-none data-[highlighted]:bg-muted"
            @select="router.push(scene.path)">
            <span class="text-[14px] font-medium">{{ scene.label }}</span>
            <span class="text-[12px] text-ink-2">{{ scene.hint }}</span>
          </DropdownMenuItem>
          <DropdownMenuItem as-child>
            <a href="?upgrade=1#/plugins?tab=settings&section=updates" class="flex min-h-[44px] items-center gap-1 rounded-md border-t border-border px-2.5 text-[13px] outline-none data-[highlighted]:bg-muted">
              模拟旧版主控升级 <ExternalLink :size="13" />
            </a>
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenuPortal>
    </DropdownMenuRoot>
    <button type="button" :disabled="resetting" class="demo-action gap-1 rounded-md px-1.5 text-ink-2 disabled:opacity-50" title="重置演示" aria-label="重置演示" @click="$emit('reset')">
      <RotateCcw :size="15" :class="{ 'animate-spin': resetting }" /><span class="hidden md:inline">重置演示</span>
    </button>
    <a href="../" aria-label="返回文档" title="返回文档" class="demo-action gap-1 rounded-md px-1.5 text-ink-2">
      <BookOpen :size="15" /><span class="hidden md:inline">返回文档</span>
    </a>
    <a href="https://github.com/zhuandiliba/one-host-pilot" target="_blank" rel="noopener noreferrer" class="demo-action gap-1 rounded-md px-1.5 text-ink-2 max-lg:hidden!">
      GitHub <ExternalLink :size="13" />
    </a>
  </div>
</template>

<style scoped>
.demo-action { display: inline-flex; flex: none; align-items: center; justify-content: center; min-height: 30px; cursor: pointer; }
.demo-action:hover, .demo-action[data-state=open] { background: var(--ll-surface-hover); color: var(--ll-ink); }
@media (max-width: 1023px) {
  .demo-action { min-height: 40px; min-width: 40px; }
  .demo-toolbar { gap: 4px; }
}
@media (max-width: 339px) { .demo-toolbar { font-size: 12px; padding-inline: 6px; } }
</style>
