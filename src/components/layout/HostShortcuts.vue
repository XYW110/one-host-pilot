<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import { ChevronRight, FolderPlus, Pencil, Search, Star } from 'lucide-vue-next'
import { hostSitesSource } from '@/components/host/hostFormat'
import { useHostPreferences, type HostGroup } from '@/stores/hostPreferences'
import { useOpsStore } from '@/stores/ops'
import { useThemeStore } from '@/stores/theme'
import type { ServerNode } from '@/types/domain'
import HostShortcutsGroup from './HostShortcutsGroup.vue'

defineEmits<{ navigate: [] }>()
const route = useRoute()
const { isLooseleaf } = useThemeStore()
const { servers } = useOpsStore()
const { groups, favoriteIds, toggleFavorite } = useHostPreferences()
const expanded = ref(route.meta.navKey === 'servers')
const folded = ref(new Set<string>())
const editing = ref<HostGroup | 'new' | null>(null)
const favoritesOnly = ref(false)
const query = ref('')
const term = computed(() => query.value.trim().toLowerCase())
const favoriteCount = computed(() => servers.value.filter((host) => favoriteIds.value.includes(host.id)).length)
const currentHostId = computed(() => route.name === 'host-detail' ? route.params.hostId : undefined)
const list = ref<HTMLElement | null>(null)

watch(() => route.meta.navKey, (key) => {
  expanded.value = key === 'servers'
})

// Only scroll the shortcut list, not the page or its restored overview position.
watch([list, currentHostId, () => servers.value.length], () => {
  const container = list.value
  const active = container?.querySelector<HTMLElement>('[data-active="true"]')
  if (!container || !active) return
  const row = active.getBoundingClientRect()
  const box = container.getBoundingClientRect()
  if (row.top < box.top) container.scrollTop += row.top - box.top
  else if (row.bottom > box.bottom) container.scrollTop += row.bottom - box.bottom
}, { flush: 'post' })

const sections = computed(() => {
  const members = new Map<string, ServerNode[]>()
  const byId = new Map<string, string>()
  for (const group of groups.value) {
    members.set(group.name, [])
    for (const id of group.hostIds) byId.set(id, group.name)
  }
  members.set('', [])
  for (const host of servers.value) {
    if (favoritesOnly.value && !favoriteIds.value.includes(host.id)) continue
    const name = byId.get(host.id) ?? ''
    if (term.value && ![host.name, host.hostname, host.id, host.ip, host.region, host.provider, host.role, host.os, name]
      .some((field) => field?.toLowerCase().includes(term.value))) continue
    members.get(name)?.push(host)
  }
  return [...members].map(([name, hosts]) => ({
    name,
    hosts: hosts.sort((a, b) => Number(favoriteIds.value.includes(b.id)) - Number(favoriteIds.value.includes(a.id))),
    group: groups.value.find((g) => g.name === name),
  })).filter(({ name, hosts }) => hosts.length || (name && !term.value && !favoritesOnly.value))
})

function toggleGroup(name: string) {
  if (folded.value.has(name)) folded.value.delete(name)
  else folded.value.add(name)
}

function toggleFavoritesOnly() {
  expanded.value = true
  favoritesOnly.value = !favoritesOnly.value
  folded.value.clear()
}

function closeEditor() {
  editing.value = null
  expanded.value = true
  folded.value.clear()
  query.value = ''
  favoritesOnly.value = false
}

function hostTarget(hostId: string) {
  const tab = route.name === 'host-detail' && typeof route.query.tab === 'string' ? route.query.tab : ''
  const source = hostSitesSource(tab, route.query.source)
  return { name: 'host-detail', params: { hostId }, query: tab ? { tab, source } : {} }
}

const statusLabels = { online: '在线', stale: '旧样本', disconnected: '断联' }
function hostTitle(host: ServerNode) {
  const anomalies = host.anomalies.length ? ` · ${host.anomalies.length} 项异常` : ''
  return `${host.name}${host.ip ? ` (${host.ip})` : ''} · ${statusLabels[host.probeStatus]}${anomalies}`
}
</script>

<template>
  <section
    v-if="servers.length"
    aria-label="服务器快捷跳转列表"
    class="mx-2.5 flex flex-col border-t border-[var(--sb-border)] py-2 text-[14px] lg:text-[13px]"
    :class="editing ? 'lg:min-h-[300px] lg:flex-1' : expanded ? 'lg:min-h-[152px] lg:flex-1' : 'shrink-0'"
  >
    <HostShortcutsGroup v-if="editing" :group="editing === 'new' ? undefined : editing" @close="closeEditor" />
    <template v-else>
      <div class="flex shrink-0 items-center gap-1">
        <button
          type="button"
          class="shortcut-action flex-1 gap-1 px-1 font-medium"
          :aria-expanded="expanded"
          :title="expanded ? '收起主机列表' : '展开主机列表'"
          @click="expanded = !expanded"
        >
          <ChevronRight class="size-4 transition-transform" :class="{ 'rotate-90': expanded }" />
          主机 <span class="font-mono-num text-ink-muted">{{ servers.length }}</span>
        </button>
        <button
          type="button"
          class="shortcut-action gap-1 px-2"
          :aria-pressed="favoritesOnly"
          title="只看常用主机"
          :class="favoritesOnly ? 'bg-[var(--sb-active-bg)] font-medium' : 'text-ink-muted'"
          @click="toggleFavoritesOnly"
        >
          <Star class="size-4" :class="{ 'fill-current text-status-warn': favoritesOnly }" />
          常用 <span v-if="favoriteCount" class="font-mono-num">{{ favoriteCount }}</span>
        </button>
        <button type="button" class="shortcut-action justify-center text-ink-muted" title="新建分组" aria-label="新建分组" @click="editing = 'new'">
          <FolderPlus class="size-[16px]" />
        </button>
      </div>

      <template v-if="expanded">
        <label class="my-1.5 flex min-h-[40px] shrink-0 items-center gap-2 rounded-md border border-[var(--sb-border)] bg-[var(--sb-card-bg)] px-2.5 focus-within:ring-1 focus-within:ring-ring lg:min-h-[32px]">
          <Search class="size-[15px] shrink-0 text-ink-muted" aria-hidden="true" />
          <input
            v-model="query"
            type="search"
            autocomplete="off"
            aria-label="搜索主机"
            placeholder="主机名、IP 或分组"
            class="min-w-0 flex-1 bg-transparent text-[16px] outline-none placeholder:text-ink-muted focus-visible:shadow-none lg:text-[13px]"
            @keydown.esc.stop="query = ''"
          />
        </label>
        <div ref="list" class="max-h-[42dvh] overflow-y-auto py-0.5 lg:min-h-0 lg:max-h-none lg:flex-1 lg:overscroll-contain">
          <section v-for="section in sections" :key="section.name" class="space-y-0.5">
            <div v-if="groups.length" class="flex items-center text-ink-muted">
              <button
                type="button"
                class="shortcut-action min-w-0 flex-1 gap-1 px-1"
                :title="section.name || '未分组'"
                :aria-expanded="!!term || !folded.has(section.name)"
                :disabled="!!term"
                @click="toggleGroup(section.name)"
              >
                <ChevronRight v-if="!term" class="size-4 shrink-0" :class="{ 'rotate-90': !folded.has(section.name) }" />
                <span class="truncate">{{ section.name || '未分组' }}</span>
                <span class="font-mono-num">{{ section.hosts.length }}</span>
              </button>
              <button
                v-if="section.group"
                type="button"
                class="shortcut-action justify-center"
                :aria-label="`编辑分组 ${section.name}`"
                title="编辑分组"
                @click="editing = section.group ?? null"
              >
                <Pencil class="size-3.5" />
              </button>
            </div>
            <template v-if="term || !folded.has(section.name)">
              <div
                v-for="host in section.hosts"
                :key="host.id"
                class="ohp-sidebar-nav-item flex min-w-0 items-center rounded-md"
                :data-active="currentHostId === host.id"
                :class="{ 'll-marker-highlight': isLooseleaf && currentHostId === host.id }"
              >
                <RouterLink
                  :to="hostTarget(host.id)"
                  :title="hostTitle(host)"
                  :aria-label="hostTitle(host)"
                  class="flex min-h-[44px] min-w-0 flex-1 items-center gap-2 rounded-md pl-2.5 pr-1 lg:min-h-[32px]"
                  @click="$emit('navigate')"
                >
                  <span
                    class="size-[6px] shrink-0 rounded-full"
                    :class="host.probeStatus === 'online' ? 'bg-[var(--ll-ok-bar)]' : host.probeStatus === 'stale' ? 'bg-[var(--ll-warn-bar)]' : 'bg-[var(--ll-danger-bar)]'"
                  />
                  <span class="truncate">{{ host.name }}</span>
                  <span
                    v-if="host.anomalies.length"
                    class="font-mono-num ml-auto rounded-full px-1.5 text-[13px]"
                    :class="host.probeStatus === 'disconnected' ? 'bg-status-warn-bg text-status-warn' : 'bg-status-danger-bg text-status-danger'"
                  >{{ host.anomalies.length }}</span>
                </RouterLink>
                <button
                  type="button"
                  class="shortcut-action shrink-0 justify-center"
                  :aria-pressed="favoriteIds.includes(host.id)"
                  :aria-label="`收藏主机 ${host.name}`"
                  :title="favoriteIds.includes(host.id) ? '取消收藏' : '收藏为常用主机'"
                  @click="toggleFavorite(host.id)"
                >
                  <Star class="size-[15px]" :class="favoriteIds.includes(host.id) ? 'fill-current text-status-warn' : 'text-ink-faint'" />
                </button>
              </div>
            </template>
          </section>
          <p v-if="!sections.length" role="status" class="px-2 py-3 text-center text-ink-muted">
            {{ favoritesOnly && !favoriteCount ? '点主机旁的星标添加常用' : '没有匹配的主机' }}
          </p>
        </div>
      </template>
    </template>
  </section>
</template>

<style scoped>
.shortcut-action {
  display: inline-flex;
  align-items: center;
  min-width: 40px;
  min-height: 40px;
  border-radius: var(--radius);
}
.shortcut-action:enabled { cursor: pointer; }
.shortcut-action:enabled:hover {
  color: var(--sb-fg);
  background: var(--sb-hover);
}
@media (min-width: 64rem) {
  .shortcut-action { min-width: 28px; min-height: 28px; }
}
</style>
