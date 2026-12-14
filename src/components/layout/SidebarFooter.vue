<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import { ArrowUpCircle, LogOut, Monitor, Moon, RefreshCw, Sun } from 'lucide-vue-next'
import { formatClockOnly } from '@/components/host/hostFormat'
import { useAuthStore } from '@/stores/auth'
import { useOpsStore } from '@/stores/ops'
import { useThemeStore } from '@/stores/theme'
import { useUpdateStore } from '@/stores/update'
import SidebarSkinSwitcher from './SidebarSkinSwitcher.vue'

defineProps<{ collapsed?: boolean }>()
defineEmits<{ sync: []; update: []; logout: []; navigate: [] }>()
const { authEnabled, authenticated } = useAuthStore()
const { apiError, dataMode, lastSyncedAt, isRefreshing, summaryStats } = useOpsStore()
const { mode, cycleMode, setMode } = useThemeStore()
const updates = useUpdateStore()
const modes = [
  { mode: 'light', label: '日间', icon: Sun },
  { mode: 'dark', label: '夜间', icon: Moon },
  { mode: 'system', label: '跟随', icon: Monitor },
] as const
const currentMode = computed(() => modes.find((option) => option.mode === mode.value)!)
const syncLabel = computed(() => {
  const stats = summaryStats.value
  const time = lastSyncedAt.value ? ` · 上次同步 ${formatClockOnly(lastSyncedAt.value)}` : ''
  return `刷新数据${time} · 在线 ${stats.onlineServers} · 旧样本 ${stats.staleServers} · 断联 ${stats.disconnectedServers}`
})
const updateLabel = computed(() => updates.hasMasterUpdate.value
  ? `更新至 v${updates.latestVersion.value}`
  : `${updates.outdatedProbeCount.value} 台探针可更新`)
</script>

<template>
  <div class="mt-auto shrink-0 space-y-1 px-2.5 py-2 text-[14px] text-[var(--sb-muted)] lg:text-[13px]">
    <div class="flex items-center gap-1" :class="collapsed ? 'flex-col' : 'justify-between'">
      <button
        type="button"
        class="footer-action gap-1.5"
        :title="syncLabel"
        :aria-label="`${dataMode === 'live' ? '控制端在线' : '控制端异常'} · ${syncLabel}`"
        @click="$emit('sync')"
      >
        <span class="size-[7px] shrink-0 rounded-full" :class="dataMode === 'live' ? 'bg-[var(--ll-ok-bar)]' : 'bg-[var(--ll-danger-bar)]'" />
        <span v-if="!collapsed" class="whitespace-nowrap" :class="{ 'text-status-danger': dataMode === 'error' }">
          {{ dataMode === 'live' ? '控制端在线' : '控制端异常' }}
        </span>
        <RefreshCw class="size-4 shrink-0" :class="{ 'animate-spin': isRefreshing }" />
      </button>
      <RouterLink
        v-if="!collapsed && updates.currentVersion.value"
        to="/plugins?tab=settings&section=updates"
        class="footer-action font-mono-num min-w-0"
        :title="updates.hasCheckedOnce.value && !updates.updateInfo.value?.checkError ? '已是最新版本 · 查看更新设置' : '查看系统版本与更新设置'"
        @click="$emit('navigate')"
      >
        <span class="truncate">v{{ updates.currentVersion.value }}</span>
      </RouterLink>
    </div>
    <button
      v-if="updates.hasAnyUpdate.value"
      type="button"
      class="footer-action w-full gap-1 bg-status-warn-bg text-status-warn"
      :title="updateLabel"
      :aria-label="updateLabel"
      @click="$emit('update')"
    >
      <ArrowUpCircle class="size-[16px] shrink-0" />
      <span v-if="!collapsed" class="truncate">{{ updateLabel }}</span>
    </button>
    <p v-if="!collapsed && dataMode === 'error' && apiError" class="truncate px-1 text-status-danger" :title="apiError">{{ apiError }}</p>
    <SidebarSkinSwitcher class="lg:hidden" />
    <div class="flex items-center gap-1" :class="{ 'flex-col': collapsed }">
      <button
        v-if="collapsed"
        type="button"
        class="footer-action"
        :title="`明暗模式：${currentMode.label}，点击切换`"
        :aria-label="`切换明暗模式，当前${currentMode.label}`"
        @click="cycleMode"
      >
        <component :is="currentMode.icon" class="size-[16px]" />
      </button>
      <div v-else role="group" aria-label="明暗模式切换" class="grid flex-1 grid-cols-3 gap-0.5 rounded-md border border-[var(--sb-border)] bg-secondary p-0.5">
        <button
          v-for="option in modes"
          :key="option.mode"
          type="button"
          class="footer-action gap-1"
          :class="{ 'bg-card text-foreground shadow-[var(--ds-shadow-small)]': mode === option.mode }"
          :title="option.label"
          :aria-label="option.label"
          :aria-pressed="mode === option.mode"
          @click="setMode(option.mode)"
        >
          <component :is="option.icon" class="size-4" />
          <span class="lg:hidden">{{ option.label }}</span>
        </button>
      </div>
      <button
        v-if="authEnabled && authenticated"
        type="button"
        class="footer-action gap-1.5"
        aria-label="退出登录"
        title="退出登录"
        @click="$emit('logout')"
      >
        <LogOut class="size-[16px]" />
        <span v-if="!collapsed" class="hidden lg:inline">退出</span>
      </button>
    </div>
  </div>
</template>

<style scoped>
.footer-action {
  display: inline-flex;
  cursor: pointer;
  align-items: center;
  justify-content: center;
  min-width: 40px;
  min-height: 40px;
  padding: 0 5px;
  border-radius: var(--radius);
}
.footer-action:not([aria-pressed='true']):hover {
  background-color: var(--sb-hover);
  color: var(--sb-fg);
}
@media (min-width: 64rem) {
  .footer-action { min-height: 28px; min-width: 30px; }
}
</style>
