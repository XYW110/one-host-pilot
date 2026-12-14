<script setup lang="ts">
import type { Component } from 'vue'
import { RouterLink } from 'vue-router'
import { useThemeStore } from '@/stores/theme'

export interface NavItem {
  key: 'servers' | 'services' | 'domains' | 'certificates' | 'plugins' | 'audit'
  label: string
  to: string
  icon: Component
  badge?: string
  badgeVariant?: 'secondary' | 'warn' | 'danger' | 'outline'
  badgeTo?: string
  badgeTitle?: string
}

defineProps<{ items: NavItem[]; activeKey: string; collapsed?: boolean }>()
defineEmits<{ navigate: [] }>()
const { isLooseleaf } = useThemeStore()

function badgeClass(item: NavItem) {
  if (item.badgeVariant === 'danger') return 'bg-status-danger-bg text-status-danger'
  if (item.badgeVariant === 'warn') return 'bg-status-warn-bg text-status-warn'
  if (item.badgeVariant === 'outline') return 'border border-[var(--sb-border)]'
  return 'bg-[var(--sb-badge-bg)] text-[var(--sb-badge-fg)]'
}
</script>

<template>
  <nav aria-label="主导航" class="shrink-0 space-y-0.5 px-2.5 py-2 text-[14px] lg:text-[13.5px]">
    <div
      v-for="item in items"
      :key="item.key"
      class="ohp-sidebar-nav-item relative flex items-center rounded-md transition-colors"
      :data-active="activeKey === item.key"
      :class="{ 'll-marker-highlight ll-ink-shadow-sm': isLooseleaf && activeKey === item.key }"
    >
      <RouterLink
        :to="item.to"
        :aria-label="item.label"
        :aria-current="activeKey === item.key ? 'page' : undefined"
        :title="collapsed ? [item.label, item.badge, item.badgeTitle].filter(Boolean).join(' · ') : undefined"
        class="flex min-h-[44px] min-w-0 flex-1 items-center gap-2.5 rounded-[inherit] px-2.5 text-inherit lg:min-h-[35px]"
        :class="{ 'justify-center lg:min-h-[40px]': collapsed }"
        @click="$emit('navigate')"
      >
        <component :is="item.icon" class="size-[17px] shrink-0" aria-hidden="true" />
        <template v-if="!collapsed">
          <span class="font-hand truncate">{{ item.label }}</span>
          <span
            v-if="item.badge && !item.badgeTo"
            class="font-mono-num ml-auto shrink-0 rounded-full px-1.5 text-[13px]"
            :class="badgeClass(item)"
          >{{ item.badge }}</span>
        </template>
        <span
          v-else-if="item.badgeTo"
          class="absolute right-1.5 top-1.5 size-1.5 rounded-full"
          :class="item.badgeVariant === 'danger' ? 'bg-status-danger' : 'bg-status-warn'"
        />
      </RouterLink>
      <RouterLink
        v-if="!collapsed && item.badgeTo"
        :to="item.badgeTo"
        :title="item.badgeTitle"
        :aria-label="`${item.label}：${item.badgeTitle ?? item.badge}`"
        class="inline-flex min-h-[40px] min-w-[40px] shrink-0 items-center justify-center rounded-md px-2.5 lg:min-h-[32px]"
        @click="$emit('navigate')"
      >
        <span class="font-mono-num rounded-full px-1.5 text-[13px] hover:ring-1 hover:ring-current/40" :class="badgeClass(item)">
          {{ item.badge }}
        </span>
      </RouterLink>
    </div>
  </nav>
</template>
