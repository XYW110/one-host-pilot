<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  AlertTriangle,
  ArrowUpRight,
  Blocks,
  Check,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  Copy,
  RefreshCw,
  Rocket,
  RotateCcw,
  ScrollText,
  SearchX,
  Settings2,
  SlidersHorizontal,
} from 'lucide-vue-next'
import { InkBadge, InkCard } from '@/components/looseleaf'
import {
  Badge,
  Button,
  Dialog,
  Select,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from '@/components/ui'
import PluginSearch from '@/components/plugins/PluginSearch.vue'
import PluginToggle from '@/components/plugins/PluginToggle.vue'
import PluginDetailSheet from '@/components/plugins/PluginDetailSheet.vue'
import PluginSettingsSheet from '@/components/plugins/PluginSettingsSheet.vue'
import SystemSettingsPane, {
  type SettingsSection,
} from '@/components/plugins/SystemSettingsPane.vue'
import { useClaudeStore } from '@/stores/claude'
import { useOnboardingStore } from '@/stores/onboarding'
import { useOpsStore } from '@/stores/ops'
import { usePluginStore, type PluginWithState } from '@/stores/plugins'
import { useUpdateStore } from '@/stores/update'
import {
  AUDIT_RESULT_FILTERS,
  AUDIT_RESULT_META,
  formatAuditAction,
  formatAuditTargetType,
  formatFullLocalTime,
  formatTimeShort,
  summarizeAuditResults,
} from '@/components/host/hostFormat'
import type {
  KernelInfoResponse,
  PluginId,
} from '@/types/domain'

type PluginsPageTab = 'plugins' | 'settings' | 'audit'
type PluginStatusFilter = 'all' | 'enabled' | 'disabled'

const route = useRoute()
const router = useRouter()
const pluginStore = usePluginStore()
const opsStore = useOpsStore()
const claudeStore = useClaudeStore()
const onboardingStore = useOnboardingStore()
const updateStore = useUpdateStore()

function openOnboardingRevisit() {
  void router.push({ path: '/onboarding', query: { revisit: '1' } })
}

function normalizePageTab(raw: unknown): PluginsPageTab {
  const value = typeof raw === 'string' ? raw.trim().toLowerCase() : ''
  if (value === 'settings' || value === 'audit') return value
  return 'plugins'
}

function normalizeSettingsSection(raw: unknown): SettingsSection {
  const value = typeof raw === 'string' ? raw.trim().toLowerCase() : ''
  if (value === 'security' || value === 'ai' || value === 'updates') return value
  return 'general'
}

const activeTab = ref<PluginsPageTab>(normalizePageTab(route.query.tab))
const activeSettingsSection = ref<SettingsSection>(normalizeSettingsSection(route.query.section))

const pageHeading = ref<HTMLElement>()
watch([activeTab, activeSettingsSection], () => {
  // Query-only navigation does not reset the router's scroll position.
  if (pageHeading.value && pageHeading.value.getBoundingClientRect().top < 0) {
    pageHeading.value.scrollIntoView({ block: 'start' })
  }
}, { flush: 'post' })

function handleTabChange(raw: string | number) {
  const next = normalizePageTab(String(raw))
  activeTab.value = next
  const current = typeof route.query.tab === 'string' ? route.query.tab : ''
  const hasSection = route.query.section !== undefined
  if (current !== next || (next !== 'settings' && hasSection)) {
    const { highlight: _ignoredHighlight, section: _ignoredSection, ...restQuery } = route.query
    const nextQuery =
      next === 'settings'
        ? { ...restQuery, tab: 'settings', section: activeSettingsSection.value }
        : next === 'plugins'
          ? { ...restQuery, ...(route.query.highlight ? { highlight: route.query.highlight } : {}), tab: 'plugins' }
          : { ...restQuery, tab: next }
    void router.replace({ query: nextQuery })
  }
}

function handleSettingsSectionChange(next: SettingsSection) {
  activeSettingsSection.value = next
  const currentTab = typeof route.query.tab === 'string' ? route.query.tab : ''
  const currentSec = typeof route.query.section === 'string' ? route.query.section : ''
  if (currentTab !== 'settings' || currentSec !== next) {
    const { highlight: _ignored, ...restQuery } = route.query
    void router.replace({
      query: { ...restQuery, tab: 'settings', section: next },
    })
  }
}

// 插件目录筛选与高亮
const statusFilter = ref<PluginStatusFilter>('all')
const categoryFilter = ref<string>('all')
const searchQuery = ref('')
const highlightedPluginId = ref<string | null>(null)

watch(
  [() => route.query.tab, () => route.query.section, () => route.query.highlight],
  ([tab, section, raw], _, onCleanup) => {
    const id = typeof raw === 'string' ? raw.trim() : ''
    const appearance = !!id && pluginStore.getPlugin(id)?.category === 'appearance'
    activeTab.value = !tab && appearance ? 'settings' : normalizePageTab(tab)
    activeSettingsSection.value = normalizeSettingsSection(section)
    highlightedPluginId.value = id && !appearance ? id : null
    if (!highlightedPluginId.value || activeTab.value !== 'plugins') return
    resetPluginFilters()
    // Run after the router's initial scroll-to-top and the tab's first render.
    const frame = requestAnimationFrame(() => {
      if (activeTab.value !== 'plugins') return
      const target = document.getElementById(`plugin-${id}`)?.querySelector('button')
      target?.scrollIntoView({ block: 'nearest' })
      target?.focus({ preventScroll: true })
    })
    onCleanup(() => cancelAnimationFrame(frame))
  },
  { immediate: true },
)

// 审计日志折叠状态（精确保留最近 20 条折叠交互）
const DEFAULT_AUDIT_ROWS = 20
const auditFilter = ref('all')
const auditExpanded = ref(false)

// 主控内核信息与公钥复制
const kernelInfo = ref<KernelInfoResponse | null>(null)
const copiedPubkey = ref(false)
let copiedPubkeyTimer: ReturnType<typeof setTimeout> | null = null

// 抽屉状态：插件详情 + 全局配置
const detailSheetOpen = ref(false)
const detailPluginId = ref<PluginId | null>(null)

const settingsSheetOpen = ref(false)
const editingPluginId = ref<PluginId | null>(null)
const editingPluginName = ref<string>('')

const kernelLoading = ref(false)
const onboardingReady = ref(false)

async function refreshOnboarding() {
  // The store may return fail-open defaults when the request fails.
  await onboardingStore.fetchStatus(true)
  onboardingReady.value = !onboardingStore.error.value
}

const claudeConfig = computed(() => claudeStore.config.value)

async function refreshKernelInfo() {
  if (kernelLoading.value) return
  kernelLoading.value = true
  try {
    kernelInfo.value = await opsStore.getKernelInfo()
  } catch {
    kernelInfo.value = null
  } finally {
    kernelLoading.value = false
  }
}

watch(
  () => route.hash,
  (hash) => {
    if (hash === '#claude') {
      activeTab.value = 'settings'
      activeSettingsSection.value = 'ai'
      claudeStore.openSettingsSheet()
      void router.replace({
        query: { ...route.query, tab: 'settings', section: 'ai' },
        hash: '',
      })
    }
  },
  { immediate: true },
)

onMounted(async () => {
  void claudeStore.loadConfig()
  if (!updateStore.hasCheckedOnce.value) {
    void updateStore.checkUpdates(false)
  }
  await Promise.all([
    refreshOnboarding(),
    refreshKernelInfo(),
  ])
})

onBeforeUnmount(() => {
  if (copiedPubkeyTimer) {
    clearTimeout(copiedPubkeyTimer)
    copiedPubkeyTimer = null
  }
})

async function copyMasterPubkeyCommand() {
  const cmd = kernelInfo.value?.addPubkeyCommand
  if (!cmd) return
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(cmd)
    } else {
      const ta = document.createElement('textarea')
      ta.value = cmd
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      try {
        if (!document.execCommand('copy')) throw new Error('复制失败')
      } finally {
        ta.remove()
      }
    }
    copiedPubkey.value = true
    if (copiedPubkeyTimer) clearTimeout(copiedPubkeyTimer)
    copiedPubkeyTimer = setTimeout(() => {
      copiedPubkey.value = false
    }, 2200)
  } catch {
    opsStore.setFeedback('warn', '剪贴板不可用，请在主机设置中复制公钥命令。')
  }
}

// ==================== 插件中心（从注册表动态派生） ====================

const functionalPlugins = computed<PluginWithState[]>(() => pluginStore.functionalPlugins.value)

const pluginStatusOptions = computed(() => [
  { value: 'all', label: '全部', count: functionalPlugins.value.length },
  { value: 'enabled', label: '已启用', count: pluginStore.enabledCount.value },
  { value: 'disabled', label: '未启用', count: functionalPlugins.value.length - pluginStore.enabledCount.value },
] as const)

const categoryOptions = computed(() => {
  const categories = new Map<string, { label: string; count: number }>()
  for (const plugin of functionalPlugins.value) {
    const category = categories.get(plugin.category)
    if (category) category.count++
    else categories.set(plugin.category, { label: plugin.categoryLabel || plugin.category, count: 1 })
  }
  return [
    { value: 'all', label: '全部分类' },
    ...Array.from(categories, ([value, { label, count }]) => ({ value, label: `${label} (${count})` })),
  ]
})

const hasActivePluginFilters = computed(
  () =>
    statusFilter.value !== 'all' ||
    categoryFilter.value !== 'all' ||
    searchQuery.value.trim() !== '',
)

function resetPluginFilters() {
  statusFilter.value = 'all'
  categoryFilter.value = 'all'
  searchQuery.value = ''
}

const filteredFunctionalPlugins = computed<PluginWithState[]>(() => {
  const terms = searchQuery.value.trim().toLowerCase().split(/\s+/)
  return functionalPlugins.value.filter((plugin) => {
    if (statusFilter.value === 'enabled' && !plugin.enabled) return false
    if (statusFilter.value === 'disabled' && plugin.enabled) return false
    if (categoryFilter.value !== 'all' && plugin.category !== categoryFilter.value) return false
    if (terms[0]) {
      const haystack = [
        plugin.name,
        plugin.id,
        plugin.shortDesc,
        plugin.longDesc ?? '',
        plugin.categoryLabel,
        plugin.category,
        scopeLabel(plugin),
        ...(plugin.prerequisites ?? []),
        ...Object.values(plugin.contributes ?? {}).flat(),
        plugin.author ?? '',
        ...(plugin.tags ?? []),
      ]
        .join(' ')
        .toLowerCase()
      if (!terms.every((term) => haystack.includes(term))) return false
    }
    return true
  })
})

function isOptionalExtension(plugin: PluginWithState): boolean {
  return plugin.builtin === false || plugin.category === 'integration' || !plugin.defaultEnabled
}

interface PluginCatalogGroup {
  id: 'core' | 'extensions'
  title: string
  plugins: PluginWithState[]
}

const pluginCatalogGroups = computed<PluginCatalogGroup[]>(() => {
  const core: PluginWithState[] = []
  const extensions: PluginWithState[] = []

  for (const plugin of filteredFunctionalPlugins.value) {
    if (isOptionalExtension(plugin)) {
      extensions.push(plugin)
    } else {
      core.push(plugin)
    }
  }

  const groups: PluginCatalogGroup[] = []
  if (core.length > 0) {
    groups.push({
      id: 'core',
      title: '内置功能模块',
      plugins: core,
    })
  }
  if (extensions.length > 0) {
    groups.push({
      id: 'extensions',
      title: '可选集成与扩展',
      plugins: extensions,
    })
  }
  return groups
})

function scopeLabel(plugin: PluginWithState) {
  if (plugin.scope === 'host') return '按主机配置'
  if (plugin.scope === 'global') return '全局配置'
  return '免配置'
}

function openFirstMatch() {
  const first = pluginCatalogGroups.value[0]?.plugins[0]
  if (first) openPluginDetail(first.id)
}

const detailPlugin = computed<PluginWithState | null>(() => {
  if (!detailPluginId.value) return null
  return pluginStore.getPlugin(detailPluginId.value) ?? null
})

function openPluginDetail(id: PluginId) {
  detailPluginId.value = id
  detailSheetOpen.value = true
  if (highlightedPluginId.value === id) {
    highlightedPluginId.value = null
    if (route.query.highlight) {
      const { highlight: _ignored, ...restQuery } = route.query
      void router.replace({ query: restQuery })
    }
  }
}

function openPluginSettings(id: PluginId, name: string) {
  editingPluginId.value = id
  editingPluginName.value = name
  settingsSheetOpen.value = true
}

function handleOpenSettingsFromDetail(plugin: PluginWithState) {
  detailSheetOpen.value = false
  openPluginSettings(plugin.id, plugin.name)
}

const resetting = ref(false)
const changedPlugins = computed(() =>
  pluginStore.toggleablePlugins.value.filter((p) => p.enabled !== p.defaultEnabled),
)
const resetBlocked = computed(() =>
  !pluginStore.hasHydrated.value || pluginStore.isHydrating.value || resetting.value ||
  Object.keys(pluginStore.savingPluginIds.value).length > 0 || !changedPlugins.value.length,
)
const resetConfirmOpen = ref(false)
const disablePluginId = ref<PluginId | null>(null)
const disableTarget = computed(() => disablePluginId.value ? pluginStore.getPlugin(disablePluginId.value) : null)

async function resetPlugins() {
  if (resetBlocked.value) return
  resetConfirmOpen.value = false
  resetting.value = true
  try {
    await pluginStore.resetPlugins()
  } finally {
    resetting.value = false
  }
}

function handleTogglePlugin(id: PluginId, enabled: boolean) {
  if (enabled) pluginStore.setPluginEnabled(id, true)
  else disablePluginId.value = id
}

function confirmDisable() {
  const target = disableTarget.value
  disablePluginId.value = null
  if (target?.enabled) pluginStore.setPluginEnabled(target.id, false)
}

function goServersOverview() {
  void router.push('/')
}

// ==================== 操作记录（精确保留 20 条折叠表） ====================

const audit = computed(() => summarizeAuditResults(opsStore.auditLogs.value))
const auditOptions = computed(() => [
  { value: 'all', label: `全部 (${audit.value.entries.length})` },
  ...AUDIT_RESULT_FILTERS.map((result) => ({
    value: result,
    label: `${AUDIT_RESULT_META[result].label} (${audit.value.counts[result]})`,
  })),
])
const filteredAuditLogs = computed(() => {
  if (auditFilter.value === 'all') return audit.value.entries
  return audit.value.entries.filter((entry) => entry.result === auditFilter.value)
})

const hasMoreAuditLogs = computed(() => filteredAuditLogs.value.length > DEFAULT_AUDIT_ROWS)

const visibleAuditLogs = computed(() =>
  auditExpanded.value
    ? filteredAuditLogs.value
    : filteredAuditLogs.value.slice(0, DEFAULT_AUDIT_ROWS),
)

const hiddenAuditCount = computed(() =>
  Math.max(0, filteredAuditLogs.value.length - DEFAULT_AUDIT_ROWS),
)

watch(auditFilter, () => {
  auditExpanded.value = false
})

function goHostAudit(hostId: string) {
  if (!hostId || hostId === 'global') return
  router.push({ path: `/hosts/${hostId}`, query: { tab: 'audit' } })
}
</script>

<template>
  <div class="plugin-page mx-auto max-w-[1360px] space-y-3 text-[13px] text-ink">
    <header ref="pageHeading" class="flex min-h-[36px] scroll-mt-[60px] flex-wrap items-center justify-between gap-2">
      <h1 class="font-hand text-[19px] font-semibold tracking-tight">插件与设置</h1>
      <div v-if="activeTab !== 'settings'" class="shortcuts flex items-center gap-2">
        <Button variant="ghost" title="以浏览模式重新打开初始化引导" aria-label="初始化引导" @click="openOnboardingRevisit">
          <Rocket :size="15" />
          <span><span class="full-label">初始化</span>引导</span>
        </Button>
        <Button
          v-if="kernelInfo?.addPubkeyCommand"
          variant="ghost"
          :aria-label="copiedPubkey ? '已复制公钥命令' : '复制主控 SSH 公钥命令'"
          @click="copyMasterPubkeyCommand"
        >
          <Check v-if="copiedPubkey" :size="15" class="text-status-ok" />
          <Copy v-else :size="15" />
          <span aria-live="polite">
            <span class="full-label">{{ copiedPubkey ? '已复制公钥命令' : '复制主控 SSH 公钥命令' }}</span>
            <span class="short-label">{{ copiedPubkey ? '已复制' : '复制公钥' }}</span>
          </span>
        </Button>
        <Button
          v-if="activeTab === 'plugins'"
          variant="outline"
          title="恢复默认插件与外观"
          :disabled="resetBlocked"
          :loading="resetting"
          @click="resetConfirmOpen = true"
        >
          <RotateCcw v-if="!resetting" :size="15" />
          <span>恢复默认</span>
        </Button>
      </div>
    </header>

    <Tabs :model-value="activeTab" class="gap-4" @update:model-value="handleTabChange">
      <TabsList variant="underline" aria-label="插件与设置" class="page-tabs">
        <TabsTrigger value="plugins">
          <Blocks class="tab-icon" :size="15" />插件中心
        </TabsTrigger>
        <TabsTrigger value="settings">
          <SlidersHorizontal class="tab-icon" :size="15" />系统设置
          <span
            v-if="claudeConfig?.globalWriteKillSwitch"
            class="inline-block size-2 rounded-full bg-status-danger"
            title="Claude 写权限已急停"
          />
          <span
            v-else-if="updateStore.hasAnyUpdate.value"
            class="inline-block size-2 rounded-full bg-status-warn"
            title="发现系统或探针更新"
          />
        </TabsTrigger>
        <TabsTrigger value="audit">
          <ScrollText class="tab-icon" :size="15" />操作记录
          <Badge v-if="audit.counts.blocked > 0" variant="danger" mono class="tab-extra">
            {{ audit.counts.blocked }} 拦截
          </Badge>
        </TabsTrigger>
      </TabsList>

      <TabsContent value="plugins" class="catalog-panel space-y-4">
        <div
          v-if="pluginStore.syncError.value"
          role="alert"
          class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[var(--ll-warn-border)] bg-status-warn-bg px-3 py-2 text-status-warn"
        >
          <div class="flex items-center gap-2">
            <AlertTriangle :size="16" class="shrink-0" />
            <span>
              {{ pluginStore.hasHydrated.value ? '同步失败，显示上次同步状态。' : '暂时无法确认插件状态。' }}
              {{ pluginStore.syncError.value }}
            </span>
          </div>
          <Button :disabled="pluginStore.isHydrating.value || resetting" @click="pluginStore.hydratePlugins()">
            <RefreshCw :size="14" :class="{ 'animate-spin': pluginStore.isHydrating.value }" />重试同步
          </Button>
        </div>

        <div class="catalog-tools">
          <PluginSearch
            v-model="searchQuery"
            label="搜索插件"
            placeholder="搜索插件或 ID"
            @submit="openFirstMatch"
          />
          <Select
            v-model="categoryFilter"
            :options="categoryOptions"
            size="default"
            aria-label="按插件分类筛选"
            class="h-[36px] w-[140px] min-w-0 max-md:h-[42px]"
            content-class="[&_[role=option]]:min-h-[40px] [&_[role=option]]:text-[13px]"
          />
          <div class="status-filter" role="group" aria-label="按启用状态筛选">
            <button
              v-for="option in pluginStatusOptions"
              :key="option.value"
              type="button"
              :aria-pressed="statusFilter === option.value"
              :disabled="option.value !== 'all' && !pluginStore.hasHydrated.value"
              @click="statusFilter = option.value"
            >
              {{ option.label }}
              <span v-if="option.value === 'all' || pluginStore.hasHydrated.value" class="font-mono-num">
                {{ option.count }}
              </span>
            </button>
          </div>
        </div>

        <div v-if="hasActivePluginFilters" class="flex items-center gap-2 text-ink-muted">
          <span role="status">找到 {{ filteredFunctionalPlugins.length }} 个插件</span>
          <Button variant="ghost" @click="resetPluginFilters">清空筛选</Button>
        </div>
        <InkCard
          v-if="!filteredFunctionalPlugins.length"
          seed="plugin-catalog-empty"
          class="py-6 text-center text-ink-muted"
        >
          <SearchX :size="20" class="mx-auto mb-2" />
          没有匹配的插件，请尝试其他关键词或分类。
        </InkCard>

        <section
          v-for="group in pluginCatalogGroups"
          :key="group.id"
          :aria-labelledby="`plugin-group-${group.id}`"
          class="space-y-2.5"
        >
          <h2 :id="`plugin-group-${group.id}`" class="font-hand text-[15px] font-semibold tracking-tight">
            {{ group.title }}
          </h2>
          <div class="plugin-grid">
            <InkCard
              v-for="plugin in group.plugins"
              :id="`plugin-${plugin.id}`"
              :key="plugin.id"
              :seed="`plugin-card:${plugin.id}`"
              as="article"
              density="crisp"
              padding="none"
              interactive
              :selected="highlightedPluginId === plugin.id || (detailSheetOpen && detailPluginId === plugin.id)"
              class="group scroll-mt-[64px] scroll-mb-4"
              @click="openPluginDetail(plugin.id)"
            >
              <button
                class="flex min-h-[44px] flex-1 scroll-mt-[64px] scroll-mb-[64px] cursor-pointer items-start gap-3 px-4 pt-4 pb-2 text-left focus-visible:outline-2 focus-visible:-outline-offset-4 focus-visible:outline-marker"
                type="button"
                :aria-label="`查看${plugin.name}详情`"
                @click.stop="openPluginDetail(plugin.id)"
              >
                <span
                  class="grid size-[34px] shrink-0 place-items-center rounded-md border"
                  :class="pluginStore.hasHydrated.value && plugin.enabled ? plugin.iconTileClass : 'border-border bg-muted text-ink-muted'"
                  aria-hidden="true"
                >
                  <component :is="plugin.icon" :size="17" />
                </span>
                <span class="min-w-0 flex-1">
                  <span class="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <span class="text-[14px] font-semibold text-ink group-hover:text-marker">{{ plugin.name }}</span>
                    <span class="text-ink-muted">{{ plugin.categoryLabel }}</span>
                  </span>
                  <span class="mt-1 block leading-relaxed text-ink-2">{{ plugin.shortDesc }}</span>
                </span>
                <ChevronRight :size="16" class="mt-0.5 shrink-0 text-ink-muted" />
              </button>
              <div class="mx-4 flex flex-wrap items-center justify-between gap-x-1 border-t border-border/70 py-1">
                <Button
                  v-if="plugin.hasGlobalSettings"
                  variant="ghost"
                  class="-ml-2 px-2 text-marker"
                  :aria-label="`打开${plugin.name}的全局配置`"
                  @click.stop="openPluginSettings(plugin.id, plugin.name)"
                >
                  <Settings2 :size="15" />{{ plugin.id === 'domains' || plugin.id === 'certificates' ? '共享 DNS 配置' : '全局配置' }}
                </Button>
                <Button
                  v-else-if="plugin.scope === 'host' && pluginStore.hasHydrated.value && plugin.enabled"
                  class="-ml-2 px-2 text-marker"
                  variant="ghost"
                  :aria-label="`前往主机列表配置${plugin.name}`"
                  @click.stop="goServersOverview"
                >
                  按主机配置<ArrowUpRight :size="14" />
                </Button>
                <span v-else class="text-ink-muted">
                  {{ plugin.scope === 'host' && pluginStore.hasHydrated.value ? '启用后按主机配置' : scopeLabel(plugin) }}
                </span>
                <PluginToggle :plugin="plugin" :resetting="resetting" @change="handleTogglePlugin(plugin.id, $event)" />
              </div>
            </InkCard>
          </div>
        </section>
      </TabsContent>

      <TabsContent value="settings">
        <SystemSettingsPane
          :section="activeSettingsSection"
          :kernel-info="kernelInfo"
          :kernel-loading="kernelLoading"
          :onboarding-ready="onboardingReady"
          :copied-pubkey="copiedPubkey"
          @update:section="handleSettingsSectionChange"
          @copy-pubkey="copyMasterPubkeyCommand"
          @refresh-kernel="refreshKernelInfo"
          @refresh-onboarding="refreshOnboarding"
          @open-onboarding="openOnboardingRevisit"
        />
      </TabsContent>

      <TabsContent value="audit" class="audit-panel">
        <section aria-label="操作记录" class="space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <Select
              v-model="auditFilter"
              :options="auditOptions"
              aria-label="筛选操作结果"
              size="default"
              class="min-h-[36px] max-md:min-h-[42px]"
              content-class="[&_[role=option]]:min-h-[40px] [&_[role=option]]:text-[13px]"
            />
            <Button
              v-if="hasMoreAuditLogs"
              :aria-expanded="auditExpanded"
              aria-controls="global-audit-table"
              @click="auditExpanded = !auditExpanded"
            >
              <ChevronUp v-if="auditExpanded" :size="14" />
              <ChevronDown v-else :size="14" />
              {{ auditExpanded ? `收起至最近 ${DEFAULT_AUDIT_ROWS} 条` : `展开全部 (${filteredAuditLogs.length})` }}
            </Button>
          </div>
          <InkCard seed="global-audit-table" density="crisp" padding="none">
            <p v-if="!filteredAuditLogs.length" class="p-4 text-ink-muted">暂无符合条件的操作记录。</p>
            <template v-else>
              <table id="global-audit-table" class="w-full table-fixed border-collapse text-left">
                <thead>
                  <tr class="border-b border-border bg-muted/50 text-ink-muted">
                    <th class="w-[13%]">时间</th>
                    <th class="w-[12%]">操作者</th>
                    <th class="w-[20%]">对象</th>
                    <th class="w-[18%]">动作</th>
                    <th class="w-[12%]">结果</th>
                    <th>说明</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-border">
                  <tr v-for="entry in visibleAuditLogs" :key="entry.id" class="align-top hover:bg-surface-hover/70">
                    <td class="font-mono-num text-ink-muted" :title="formatFullLocalTime(entry.timestamp)">
                      {{ formatTimeShort(entry.timestamp) }}
                    </td>
                    <td class="text-ink-2">{{ entry.actor }}</td>
                    <td class="audit-target">
                      <div class="flex flex-wrap items-center gap-1.5">
                        <Badge variant="outline">{{ formatAuditTargetType(entry.targetType) }}</Badge>
                        <span>{{ entry.targetLabel }}</span>
                        <button
                          v-if="entry.hostId && entry.hostId !== 'global'"
                          type="button"
                          class="inline-flex min-w-[40px] cursor-pointer items-center gap-1 text-marker hover:underline"
                          @click="goHostAudit(entry.hostId)"
                        >
                          {{ entry.hostId }}<ArrowUpRight class="shrink-0" :size="13" />
                        </button>
                      </div>
                    </td>
                    <td class="audit-action">
                      <span class="font-medium" :title="entry.action">{{ formatAuditAction(entry.action) }}</span>
                      <Badge v-if="entry.viaConfirmation && entry.result !== 'confirmed'" variant="secondary">已确认</Badge>
                    </td>
                    <td class="audit-result">
                      <InkBadge
                        :status="AUDIT_RESULT_META[entry.result]?.status ?? 'muted'"
                        :label="AUDIT_RESULT_META[entry.result]?.label ?? '未知'"
                      />
                    </td>
                    <td class="audit-description leading-relaxed text-ink-2">{{ entry.detail }}</td>
                  </tr>
                </tbody>
              </table>
              <div v-if="hasMoreAuditLogs" class="flex flex-wrap items-center justify-between gap-2 border-t border-border bg-muted/30 px-3 py-2 text-ink-muted">
                <span>已显示 {{ visibleAuditLogs.length }} / {{ filteredAuditLogs.length }} 条</span>
                <Button :aria-expanded="auditExpanded" aria-controls="global-audit-table" @click="auditExpanded = !auditExpanded">
                  {{ auditExpanded ? `收起至最近 ${DEFAULT_AUDIT_ROWS} 条` : `展开剩余 ${hiddenAuditCount} 条` }}
                </Button>
              </div>
            </template>
          </InkCard>
        </section>
      </TabsContent>
    </Tabs>

    <PluginDetailSheet
      v-model:open="detailSheetOpen"
      :plugin="detailPlugin"
      :resetting="resetting"
      @toggle-enabled="handleTogglePlugin"
      @open-settings="handleOpenSettingsFromDetail"
      @go-hosts="goServersOverview"
    />
    <PluginSettingsSheet
      v-model:open="settingsSheetOpen"
      :plugin-id="editingPluginId"
      :plugin-name="editingPluginName"
    />
    <Dialog
      :open="!!disableTarget"
      :title="`停用「${disableTarget?.name}」？`"
      tone="warn"
      :description="disableTarget?.disableImpactNote"
      confirm-text="确认停用"
      class="[&_p]:text-[13px] [&_button]:min-h-[42px] [&_button]:min-w-[42px] [&_button]:text-[13px]"
      @update:open="disablePluginId = null"
      @confirm="confirmDisable"
    >
      <p>停用不会删除历史数据或停止主机上的服务。</p>
    </Dialog>
    <Dialog
      v-model:open="resetConfirmOpen"
      title="恢复默认插件与外观？"
      description="以下插件将恢复默认启用状态。"
      tone="warn"
      confirm-text="恢复默认"
      :confirm-disabled="resetBlocked"
      class="[&_p]:text-[13px] [&_button]:min-h-[42px] [&_button]:min-w-[42px] [&_button]:text-[13px]"
      @confirm="resetPlugins"
    >
      <ul class="space-y-2">
        <li v-for="plugin in changedPlugins" :key="plugin.id">
          <strong>{{ plugin.defaultEnabled ? '启用' : '停用' }}「{{ plugin.name }}」</strong>
          <p v-if="!plugin.defaultEnabled" class="text-ink-muted">{{ plugin.disableImpactNote }}</p>
        </li>
      </ul>
    </Dialog>
  </div>
</template>

<style scoped>
.plugin-page { container: plugins / inline-size; }
.short-label { display: none; }
.plugin-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 305px), 1fr)); gap: 12px; }
.catalog-tools { display: grid; grid-template-columns: minmax(0, 360px) auto 1fr; gap: 10px; align-items: center; }
.status-filter {
  justify-self: end; display: flex; gap: 3px; padding: 3px;
  border: 1px solid var(--border); border-radius: var(--radius); background: var(--muted);
}
.status-filter button {
  flex: 1 0 auto; cursor: pointer; min-height: 30px; padding: 0 10px;
  border-radius: calc(var(--radius) - 2px); color: var(--ll-ink-muted);
}
.status-filter button[aria-pressed=true] {
  background: var(--card); color: var(--ll-ink); box-shadow: var(--ll-shadow-sm); font-weight: 600;
}
.status-filter button:disabled { cursor: default; opacity: .6; }
.status-filter button:enabled:hover { color: var(--ll-ink); }
th, td { padding: 10px; overflow-wrap: anywhere; }
th { font-weight: 500; }
@container plugins (max-width: 760px) {
  .catalog-tools { grid-template-columns: minmax(0, 1fr) clamp(110px, 34%, 150px); gap: 8px; }
  .catalog-tools :deep([role=combobox]) { width: 100%; gap: 4px; padding-inline: 7px; }
  .status-filter { grid-column: 1 / -1; justify-self: stretch; }
  .status-filter button { min-height: 40px; padding: 0 4px; }
  .shortcuts { gap: 4px; }
  .shortcuts :deep(button) { min-width: 42px; padding-inline: 6px; }
  .shortcuts .full-label { display: none; }
  .short-label { display: inline; }
  .page-tabs :deep(button) { flex: 1; padding-inline: 4px; }
  .tab-icon, .tab-extra { display: none; }
  .shortcuts :deep(button), .page-tabs :deep(button), .audit-panel :deep(button),
  .catalog-panel :deep(button:not([role=switch])), .catalog-panel :deep(input) { min-height: 42px; }
  table, tbody { display: block; }
  thead { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  tbody tr {
    display: grid; align-items: center; grid-template-columns: auto minmax(0, 1fr) auto;
    gap: 5px 10px; padding: 12px 14px;
  }
  td { padding: 0; }
  .audit-result { grid-area: 1 / 3; }
  .audit-action { grid-area: 2 / 1 / 3 / -1; }
  .audit-target, .audit-description { grid-column: 1 / -1; }
  .audit-description:empty { display: none; }
}
@container plugins (max-width: 410px) {
  .shortcuts svg:not(.ll-ink-svg) { display: none; }
}
</style>
