<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch, type Component } from 'vue'
import { List, PanelLeftClose, PanelLeftOpen } from 'lucide-vue-next'
import { useThemeStore } from '@/stores/theme'
import {
  HOST_TAB_GROUPS,
  type HostDetailTabId,
  type HostTabDefinition,
  type HostTabGroupId,
} from './hostFormat'

export interface HostTabCounter {
  count: number
  alert: boolean
  missing?: boolean
}

const STORAGE_KEY = 'ohp_host_nav_collapsed'

const props = defineProps<{
  tabs: readonly HostTabDefinition[]
  activeTab: HostDetailTabId | ''
  icons: Record<string, Component>
  counters: Record<string, HostTabCounter>
}>()

const emit = defineEmits<{
  select: [tabId: HostDetailTabId]
}>()

const { isLooseleaf } = useThemeStore()
const mobileNav = ref<HTMLElement>()
const desktopNav = ref<HTMLElement>()
let observer: ResizeObserver | undefined

// Only scroll the rail: moving the document would compete with anomaly focus.
function revealSelection() {
  const horizontal = Boolean(mobileNav.value?.clientWidth)
  const rail = horizontal ? mobileNav.value : desktopNav.value
  const tab = rail?.querySelector<HTMLElement>('[aria-selected="true"]')
  if (!rail || !tab || !rail.clientWidth) return
  const bounds = rail.getBoundingClientRect()
  const selected = tab.getBoundingClientRect()
  if (horizontal && (selected.left < bounds.left || selected.right > bounds.right)) {
    rail.scrollLeft += selected.left - bounds.left + (selected.width - bounds.width) / 2
  } else if (!horizontal && (selected.top < bounds.top || selected.bottom > bounds.bottom)) {
    rail.scrollTop += selected.top - bounds.top + (selected.height - bounds.height) / 2
  }
}
onMounted(() => {
  revealSelection()
  observer = new ResizeObserver(revealSelection)
  if (mobileNav.value) observer.observe(mobileNav.value)
  if (desktopNav.value) observer.observe(desktopNav.value)
})
onBeforeUnmount(() => observer?.disconnect())
watch([() => props.activeTab, () => props.tabs], revealSelection, { flush: 'post' })

// Arrow keys move focus only. Switching away from a live terminal must be explicit.
function moveFocus(event: KeyboardEvent) {
  const list = event.currentTarget as HTMLElement
  const horizontal = list === mobileNav.value
  const tabs = Array.from(list.querySelectorAll<HTMLButtonElement>('[role="tab"]'))
  const index = tabs.indexOf(event.target as HTMLButtonElement)
  if (index < 0) return
  let next: number
  if (event.key === (horizontal ? 'ArrowRight' : 'ArrowDown')) next = (index + 1) % tabs.length
  else if (event.key === (horizontal ? 'ArrowLeft' : 'ArrowUp')) next = (index + tabs.length - 1) % tabs.length
  else if (event.key === 'Home') next = 0
  else if (event.key === 'End') next = tabs.length - 1
  else return
  event.preventDefault()
  tabs[next]?.focus()
}

function pickTab(event: Event) {
  const tab = (event.target as HTMLSelectElement).value
  if (tab) emit('select', tab)
}

function readStoredCollapsed(): boolean {
  if (typeof window === 'undefined') return false
  try {
    return window.localStorage.getItem(STORAGE_KEY) === '1'
  } catch {
    return false
  }
}

const collapsed = ref<boolean>(readStoredCollapsed())

function toggleCollapsed() {
  collapsed.value = !collapsed.value
  if (typeof window === 'undefined') return
  try {
    window.localStorage.setItem(STORAGE_KEY, collapsed.value ? '1' : '0')
  } catch {
    // ignore storage restriction
  }
}

const groupedSections = computed<
  Array<{ id: HostTabGroupId; label: string; items: HostTabDefinition[] }>
>(() =>
  HOST_TAB_GROUPS.map((group) => ({
    id: group.id,
    label: group.label,
    items: props.tabs.filter((tab) => tab.group === group.id),
  })).filter((section) => section.items.length > 0),
)

function isActive(id: HostDetailTabId): boolean {
  return props.activeTab === id
}

function getCounter(id: HostDetailTabId): HostTabCounter {
  return props.counters[id] ?? { count: 0, alert: false }
}

function showMissing(id: HostDetailTabId): boolean {
  const c = getCounter(id)
  return Boolean(c.missing && c.count === 0)
}

function showCount(id: HostDetailTabId): boolean {
  const c = getCounter(id)
  return !showMissing(id) && (c.count > 0 || c.alert)
}

function collapsedTooltip(tab: HostTabDefinition): string {
  const c = getCounter(tab.id)
  if (c.missing && c.count === 0) return `${tab.label} (缺测)`
  if (c.count > 0) return `${tab.label} (${c.count})`
  return tab.label
}
</script>

<template>
  <!-- 横滑栏始终保留「全部页签」，无需逐个滑到最右侧。 -->
  <nav aria-label="主机功能导航" class="tab-strip sticky z-20 flex h-[52px] w-full items-center gap-1 border-b border-border bg-background">
    <div
      ref="mobileNav"
      role="tablist"
      aria-label="主机页签"
      aria-orientation="horizontal"
      class="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto overflow-y-hidden [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
      @keydown="moveFocus"
    >
      <button
        v-for="tab in tabs"
        :key="tab.id"
        type="button"
        role="tab"
        :aria-selected="isActive(tab.id)"
        aria-controls="host-tab-panel"
        :aria-label="collapsedTooltip(tab)"
        :title="tab.description"
        :tabindex="tab.id === (activeTab || tabs[0]?.id) ? 0 : -1"
        class="inline-flex min-h-[42px] shrink-0 cursor-pointer items-center gap-1.5 whitespace-nowrap rounded-[6px] px-2.5 py-1.5 text-[13px] transition-colors duration-150 select-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring aria-selected:shadow-[inset_0_-2px_currentColor]"
        :class="
          isLooseleaf
            ? isActive(tab.id)
              ? 'bg-marker/10 font-medium text-marker'
              : 'text-ink-2 hover:bg-muted/70 hover:text-ink'
            : isActive(tab.id)
              ? 'bg-[var(--ds-gray-100)] font-medium text-foreground'
              : 'text-muted-foreground hover:bg-[var(--ds-gray-alpha-100)] hover:text-foreground'
        "
        @click="emit('select', tab.id)"
      >
        <component :is="icons[tab.id]" v-if="icons[tab.id]" class="h-3.5 w-3.5 shrink-0" />
        <span class="font-hand">{{ isActive(tab.id) ? tab.label : tab.shortLabel }}</span>
        <span
          v-if="showMissing(tab.id)"
          :class="
            isLooseleaf
              ? 'rounded bg-status-warn-bg px-1 py-0.5 text-[10px] font-medium leading-none text-status-warn'
              : 'rounded-full bg-status-warn-bg px-1.5 py-0.5 text-[10px] font-medium leading-none text-status-warn'
          "
        >
          缺测
        </span>
        <span
          v-else-if="showCount(tab.id)"
          class="font-mono-num rounded-full px-1.5 py-0.5 text-[10px] leading-none"
          :class="
            getCounter(tab.id).alert
              ? 'bg-status-danger-bg font-semibold text-status-danger'
              : isLooseleaf
                ? isActive(tab.id)
                  ? 'bg-marker/15 text-marker'
                  : 'bg-muted/80 text-ink-muted'
                : isActive(tab.id)
                  ? 'border border-border bg-card text-foreground'
                  : 'bg-[var(--ds-gray-100)] text-muted-foreground'
          "
        >
          {{ getCounter(tab.id).count }}
        </span>
      </button>
    </div>
    <label class="relative grid size-[42px] shrink-0 place-items-center rounded-md border border-border bg-card text-ink focus-within:ring-2 focus-within:ring-ring/40" title="全部页签">
      <List :size="17" aria-hidden="true" />
      <select class="absolute inset-0 size-full cursor-pointer text-base opacity-0" aria-label="全部页签" :value="activeTab" @change="pickTab">
        <option v-if="!activeTab" value="" disabled>选择页签</option>
        <optgroup v-for="section in groupedSections" :key="section.id" :label="section.label">
          <option v-for="tab in section.items" :key="tab.id" :value="tab.id">{{ collapsedTooltip(tab) }}</option>
        </optgroup>
      </select>
    </label>
  </nav>

  <aside
    ref="desktopNav"
    aria-label="主机功能导航"
    class="tab-rail sticky hidden shrink-0 flex-col self-start overflow-y-auto border-r border-border pr-3 transition-[width] duration-200 ease-out [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
    :class="collapsed ? 'w-[48px]' : 'w-[172px]'"
  >
    <!-- Compact header + collapse toggle -->
    <div
      class="flex items-center pb-1.5"
      :class="collapsed ? 'justify-center' : 'justify-between px-2'"
    >
      <span
        v-if="!collapsed"
        class="truncate text-[11px] font-medium tracking-wide text-muted-foreground select-none"
      >
        主机导航
      </span>
      <button
        type="button"
        :class="
          isLooseleaf
            ? 'inline-flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-md text-ink-muted transition-colors hover:bg-muted/80 hover:text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/40'
            : 'inline-flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-[6px] text-muted-foreground transition-colors hover:bg-[var(--ds-gray-alpha-100)] hover:text-foreground focus-visible:outline-none focus-visible:shadow-[var(--ds-focus-ring)]'
        "
        :title="collapsed ? '展开菜单' : '收起菜单'"
        :aria-label="collapsed ? '展开菜单' : '收起菜单'"
        :aria-expanded="!collapsed"
        @click="toggleCollapsed"
      >
        <PanelLeftOpen v-if="collapsed" class="h-3.5 w-3.5" />
        <PanelLeftClose v-else class="h-3.5 w-3.5" />
      </button>
    </div>

    <!-- Grouped nav items -->
    <div role="tablist" aria-label="主机页签" aria-orientation="vertical" class="flex flex-col" @keydown="moveFocus">
      <template v-for="(section, gIdx) in groupedSections" :key="section.id">
        <div
          v-if="!collapsed"
          class="px-2 pb-1 text-[11px] font-medium text-muted-foreground select-none"
          :class="gIdx === 0 ? 'pt-0.5' : 'pt-3'"
        >
          {{ section.label }}
        </div>
        <div
          v-else-if="gIdx > 0"
          class="my-1.5 border-t border-border"
          aria-hidden="true"
        />

        <div class="flex flex-col gap-0.5">
          <button
            v-for="tab in section.items"
            :key="tab.id"
            type="button"
            role="tab"
            :aria-selected="isActive(tab.id)"
            aria-controls="host-tab-panel"
            :aria-label="collapsedTooltip(tab)"
            :tabindex="tab.id === (activeTab || tabs[0]?.id) ? 0 : -1"
            :title="collapsed ? collapsedTooltip(tab) : tab.description"
            class="relative flex cursor-pointer items-center rounded-[6px] transition-colors duration-150 select-none focus-visible:outline-none focus-visible:shadow-[var(--ds-focus-ring)]"
            :class="[
              collapsed
                ? 'mx-auto h-8 w-8 justify-center'
                : 'w-full gap-2 px-2.5 py-1.5 text-[13px]',
              isLooseleaf
                ? isActive(tab.id)
                  ? 'bg-marker/10 font-medium text-marker before:pointer-events-none before:absolute before:inset-y-1.5 before:left-0 before:w-[2.5px] before:rounded-full before:bg-marker'
                  : 'text-ink-2 hover:bg-muted/70 hover:text-ink'
                : isActive(tab.id)
                  ? 'bg-[var(--ds-gray-100)] font-medium text-foreground'
                  : 'text-muted-foreground hover:bg-[var(--ds-gray-alpha-100)] hover:text-foreground',
            ]"
            @click="emit('select', tab.id)"
          >
            <component :is="icons[tab.id]" v-if="icons[tab.id]" class="h-3.5 w-3.5 shrink-0" />

            <template v-if="!collapsed">
              <span class="font-hand min-w-0 flex-1 truncate text-left">
                {{ tab.label }}
              </span>

              <span
                v-if="showMissing(tab.id)"
                :class="
                  isLooseleaf
                    ? 'shrink-0 rounded bg-status-warn-bg px-1 py-0.5 text-[10px] font-medium leading-none text-status-warn'
                    : 'shrink-0 rounded-full bg-status-warn-bg px-1.5 py-0.5 text-[10px] font-medium leading-none text-status-warn'
                "
              >
                缺测
              </span>
              <span
                v-else-if="showCount(tab.id)"
                class="font-mono-num shrink-0 rounded-full px-1.5 py-0.5 text-[10.5px] leading-none"
                :class="
                  getCounter(tab.id).alert
                    ? 'bg-status-danger-bg font-semibold text-status-danger'
                    : isLooseleaf
                      ? isActive(tab.id)
                        ? 'bg-marker/15 text-marker'
                        : 'bg-muted/80 text-ink-muted'
                      : isActive(tab.id)
                        ? 'border border-border bg-card text-foreground'
                        : 'bg-[var(--ds-gray-100)] text-muted-foreground'
                "
              >
                {{ getCounter(tab.id).count }}
              </span>
            </template>

            <!-- Tiny status dot in collapsed rail mode -->
            <span
              v-else-if="getCounter(tab.id).alert"
              class="pointer-events-none absolute right-1 top-1 h-1.5 w-1.5 rounded-full bg-status-danger"
              aria-hidden="true"
            />
            <span
              v-else-if="showMissing(tab.id)"
              class="pointer-events-none absolute right-1 top-1 h-1.5 w-1.5 rounded-full bg-status-warn"
              aria-hidden="true"
            />
          </button>
        </div>
      </template>
    </div>
  </aside>
</template>

<style scoped>
.tab-strip { top: var(--host-top); }
.tab-rail {
  top: var(--panel-top);
  max-height: calc(100dvh - var(--panel-top) - 12px);
}
@container host (min-width: 1040px) {
  .tab-strip { display: none; }
  .tab-rail { display: flex; }
}
</style>
