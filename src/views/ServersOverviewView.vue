<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  AlertTriangle, ArrowUpRight, CheckCircle2, Clock, LayoutGrid, List, Plus,
  RefreshCw, Search, Server, ShieldCheck, SlidersHorizontal, WifiOff, X,
} from 'lucide-vue-next'
import { InkCard } from '@/components/looseleaf'
import { Button, Input, Select } from '@/components/ui'
import AddHostDialog from '@/components/host/AddHostDialog.vue'
import OverviewHost from '@/components/host/OverviewHost.vue'
import { formatClockOnly } from '@/components/host/hostFormat'
import { ohpApi } from '@/lib/api'
import { useCertificatesStore } from '@/stores/certificates'
import { useOpsStore } from '@/stores/ops'
import { usePluginStore } from '@/stores/plugins'
import type { HostTrendPoint, ServerNode } from '@/types/domain'

const route = useRoute()
const router = useRouter()
const ops = useOpsStore()
const plugins = usePluginStore()
const certs = useCertificatesStore()
const { servers, summaryStats: stats } = ops
const monitoring = computed(() => plugins.isEnabled('monitoring'))
const certificates = computed(() => plugins.isEnabled('certificates'))
const addHostOpen = ref(false)
const filtersOpen = ref(false)

// Keep overview links shareable and restore the same results on browser back.
function queryField(key: string, fallback = '') {
  return computed({
    get: () => {
      const raw = route.query[key]
      const value = Array.isArray(raw) ? raw[0] : raw
      return value || fallback
    },
    set: (value: string) => updateQuery({ [key]: value === fallback ? undefined : value }),
  })
}
function updateQuery(patch: Record<string, string | undefined>) {
  void router.replace({ query: { ...route.query, ...patch } })
}
const search = queryField('q')
const region = queryField('region')
const sort = queryField('sort', 'attention')
const onlyAbnormal = computed(() => route.query.filter === 'abnormal')
const probe = computed(() => {
  const status = route.query.probe
  return status === 'online' || status === 'disconnected' || status === 'stale' ? status : undefined
})
const hasFilters = computed(() => !!(search.value || region.value || onlyAbnormal.value || probe.value))
function clearFilters() {
  updateQuery({ q: undefined, region: undefined, probe: undefined, filter: undefined })
}

function needsAttention(host: ServerNode) {
  return host.probeStatus !== 'online' || host.isRepeatedSample || host.anomalies.length > 0
}
const summary = computed(() => [
  { key: 'all', label: '全部', value: stats.value.totalServers, icon: Server, tone: 'text-ink-2', selected: !probe.value && !onlyAbnormal.value },
  { key: 'online', label: '在线', value: stats.value.onlineServers, icon: CheckCircle2, tone: 'text-status-ok', selected: probe.value === 'online' },
  { key: 'disconnected', label: '断联', value: stats.value.disconnectedServers, icon: WifiOff, tone: 'text-status-danger', selected: probe.value === 'disconnected' },
  { key: 'stale', label: '旧样本', value: stats.value.staleServers, icon: Clock, tone: 'text-status-stale', selected: probe.value === 'stale' },
  { key: 'abnormal', label: '需关注', value: servers.value.filter(needsAttention).length, icon: AlertTriangle, tone: 'text-status-warn', selected: onlyAbnormal.value },
])
function filterBy(key: string) {
  if (key === 'all') updateQuery({ probe: undefined, filter: undefined })
  else if (key === 'abnormal') updateQuery({ filter: onlyAbnormal.value ? undefined : 'abnormal' })
  else updateQuery({ probe: probe.value === key ? undefined : key })
}
const regionOptions = computed(() => [
  { value: '', label: '全部地域' },
  ...Array.from(new Set(servers.value.map(s => s.region).filter(Boolean)), value => ({ value, label: value })),
])
const sortOptions = [
  { value: 'attention', label: '异常优先' },
  { value: 'name', label: '主机名称' },
  { value: 'original', label: '接入顺序' },
]
function priority(s: ServerNode) {
  if (s.anomalies.some(a => a.severity === 'critical')) return 3
  if (s.probeStatus === 'disconnected') return 2
  return needsAttention(s) ? 1 : 0
}
const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  const result = servers.value.filter(s => {
    if (probe.value && s.probeStatus !== probe.value) return false
    if (region.value && s.region !== region.value) return false
    if (onlyAbnormal.value && !needsAttention(s)) return false
    return !q || [s.name, s.id, s.hostname, s.ip, s.region, s.os, s.role, s.provider]
      .join(' ').toLowerCase().includes(q)
  })
  if (sort.value === 'name') return result.sort((a, b) => a.name.localeCompare(b.name, 'zh-CN', { numeric: true }))
  if (sort.value === 'original') return result
  return result.sort((a, b) => priority(b) - priority(a))
})

// Keep phone and desktop preferences independent. A blocked storage API is OK.
const phone = window.matchMedia('(max-width: 640px)')
const narrow = ref(phone.matches)
function resize() { narrow.value = phone.matches }
phone.addEventListener('change', resize)
onBeforeUnmount(() => phone.removeEventListener('change', resize))
const storageKey = computed(() => `ohp_overview_${narrow.value ? 'mobile' : 'desktop'}`)
const compact = ref(false)
watch(storageKey, key => {
  let view = null
  try { view = localStorage.getItem(key) } catch { /* session only */ }
  compact.value = view === 'list' || (view !== 'cards' && narrow.value)
}, { immediate: true })
function switchView(list: boolean) {
  compact.value = list
  try { localStorage.setItem(storageKey.value, list ? 'list' : 'cards') } catch { /* session only */ }
}

// Reuse the existing refresh cycle. No extra poller or per-host detail requests.
const trends = shallowRef<Record<string, HostTrendPoint[]>>({})
const trendError = ref(false)
watch(() => monitoring.value && !compact.value && servers.value.length ? servers.value : null,
  async (hosts, _, onCleanup) => {
    trendError.value = false
    if (!hosts) {
      trends.value = {}
      return
    }
    const request = new AbortController()
    onCleanup(() => request.abort())
    try {
      const result = await ohpApi.listHostTrends(request.signal)
      if (!request.signal.aborted) trends.value = result
    } catch {
      if (request.signal.aborted) return
      trends.value = {}
      trendError.value = true
    }
  }, { immediate: true })

function refresh() {
  void plugins.hydratePlugins()
  void ops.refreshAll()
  if (certificates.value && !certs.isLoadingCertificates.value) void certs.refreshCertificates()
}
</script>

<template>
  <div class="fleet space-y-4 max-sm:space-y-3">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h2 class="font-hand text-[19px] font-semibold tracking-tight text-ink">主机概况</h2>
        <span v-if="ops.lastSyncedAt.value" class="text-[12px] text-ink-muted">
          同步于 <span class="font-mono-num">{{ formatClockOnly(ops.lastSyncedAt.value) }}</span>
        </span>
      </div>
      <div class="flex items-center gap-2">
        <Button variant="outline" class="control w-[36px] px-0" :disabled="ops.isRefreshing.value" aria-label="刷新数据" title="刷新数据" @click="refresh">
          <RefreshCw :size="15" :class="{ 'animate-spin': ops.isRefreshing.value }" />
        </Button>
        <Button variant="default" class="control px-3 text-[13px]" @click="addHostOpen = true"><Plus :size="16" /> 添加主机</Button>
      </div>
    </div>
    <div v-if="ops.dataMode.value === 'error' && servers.length" role="alert" class="rounded-md bg-status-danger-bg px-3 py-2 text-[13px] text-status-danger">
      无法连接控制端，以下为上次同步的数据。
    </div>
    <template v-if="servers.length">
      <InkCard as="section" seed="fleet-health" padding="none" aria-label="主机状态筛选">
        <div class="grid grid-cols-5 divide-x divide-border">
          <button v-for="item in summary" :key="item.key" type="button" class="stat"
            :title="item.key === 'abnormal' ? '仅看异常主机（含断联和旧样本）' : `筛选${item.label}主机`"
            :aria-pressed="item.selected" @click="filterBy(item.key)">
            <span class="flex items-center gap-2 text-[13px] font-medium text-ink-2">
              <component :is="item.icon" :size="16" :class="item.value ? item.tone : 'text-ink-muted'" aria-hidden="true" />
              {{ item.label }}
            </span>
            <strong class="text-[24px] leading-none font-semibold tracking-tight text-ink tabular-nums">{{ item.value }}</strong>
          </button>
        </div>
        <div v-if="stats.degradedServices || (certificates && certs.totalAlertCount.value)" class="related flex flex-wrap items-center gap-x-5 border-t border-border px-4 text-[12.5px] text-ink-2">
          <RouterLink v-if="stats.degradedServices" to="/services?status=attention" class="flex items-center gap-1.5 hover:underline">
            <AlertTriangle :size="14" class="text-status-warn" /> {{ stats.degradedServices }} 个服务异常 <ArrowUpRight :size="13" />
          </RouterLink>
          <RouterLink v-if="certificates && certs.totalAlertCount.value" to="/certificates?tab=managed&filter=attention" class="flex items-center gap-1.5 hover:underline">
            <ShieldCheck :size="14" /> {{ certs.totalAlertCount.value }} 张证书需关注 <ArrowUpRight :size="13" />
          </RouterLink>
        </div>
      </InkCard>

      <div class="toolbar" role="group" aria-label="服务器筛选栏">
        <div class="relative min-w-0 flex-1">
          <Search class="pointer-events-none absolute top-1/2 left-3 z-10 -translate-y-1/2 text-ink-muted" :size="15" />
          <Input v-model="search" class="control pl-[34px]" type="search" placeholder="搜索主机、IP、地域…" aria-label="搜索主机" />
        </div>
        <Button variant="outline" class="control filter-toggle w-[42px] px-0" aria-label="地域与排序"
          :aria-expanded="filtersOpen" :class="{ 'bg-muted text-ink': filtersOpen || region || sort !== 'attention' }" @click="filtersOpen = !filtersOpen">
          <SlidersHorizontal :size="16" />
        </Button>
        <div class="options" :class="{ expanded: filtersOpen }">
          <Select v-model="region" :options="regionOptions" size="default" aria-label="按地域筛选" class="control w-[144px] min-w-0" />
          <Select v-model="sort" :options="sortOptions" size="default" aria-label="主机排序" class="control w-[122px] min-w-0" />
        </div>
        <div class="mode ml-auto flex shrink-0 items-center rounded-lg border border-border bg-muted p-[3px]" role="group" aria-label="视图切换">
          <button type="button" aria-label="卡片视图" title="卡片视图" :aria-pressed="!compact" @click="switchView(false)"><LayoutGrid :size="16" /></button>
          <button type="button" aria-label="紧凑列表" title="紧凑列表" :aria-pressed="compact" @click="switchView(true)"><List :size="17" /></button>
        </div>
      </div>
      <div v-if="hasFilters" class="flex flex-wrap items-center gap-2 text-[13px] text-ink-2">
        <span role="status">显示 {{ filtered.length }} / {{ servers.length }} 台</span>
        <span v-if="region">· {{ region }}</span>
        <Button variant="ghost" class="min-h-[32px] text-[13px]" @click="clearFilters"><X :size="14" /> 清空筛选</Button>
      </div>
      <p v-if="trendError" role="status" class="text-[12px] text-ink-muted">趋势暂不可用，当前读数仍按主机列表更新。</p>
    </template>

    <InkCard v-if="!servers.length" seed="fleet-empty" padding="md" class="text-center text-[14px]">
      <p v-if="!ops.hasInitialized.value">正在加载实时主机数据…</p>
      <div v-else-if="ops.dataMode.value === 'error'" role="alert">
        <p class="font-semibold text-status-danger">无法连接控制端</p>
        <p class="mt-1 text-ink-muted">{{ ops.apiError.value }}</p>
        <Button variant="outline" class="control mt-3" @click="refresh">重试连接</Button>
      </div>
      <div v-else class="py-8">
        <Server class="mx-auto mb-3 text-ink-muted" />
        <p class="font-semibold">还没有接入主机</p>
        <p class="mt-1 text-ink-muted">添加第一台主机，按引导安装探针后即可查看监控数据。</p>
        <Button class="control mt-4" @click="addHostOpen = true"><Plus :size="16" /> 添加第一台主机</Button>
      </div>
    </InkCard>
    <InkCard v-else-if="!filtered.length" seed="fleet-no-matches" padding="md" class="py-8 text-center text-[14px] text-ink-muted">
      没有符合当前筛选条件的主机
    </InkCard>
    <section v-else aria-label="服务器列表" :class="compact ? 'rows' : 'cards'">
      <InkCard v-for="host in filtered" :key="host.id" as="article" :seed="`host-${host.id}`"
        padding="none" interactive :stale="!compact && (host.probeStatus !== 'online' || host.isRepeatedSample)">
        <OverviewHost :host="host" :compact="compact" :monitoring="monitoring" :samples="trends[host.id]" />
      </InkCard>
    </section>
    <AddHostDialog v-model:open="addHostOpen" />
  </div>
</template>

<style scoped>
.fleet { container: fleet / inline-size; }
.control, .options :deep(.control) { height: 36px; font-size: 13px; }
.stat {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding: 21px clamp(12px, 2cqi, 26px);
  cursor: pointer;
  transition: background-color .15s;
}
.stat:hover, .stat[aria-pressed=true] { background: var(--ll-surface-hover); }
.stat[aria-pressed=true]::after {
  content: ''; position: absolute; inset: auto 12px 0; height: 2px; background: var(--ll-marker);
}
.stat:focus-visible, .mode button:focus-visible { outline: 2px solid var(--ring); outline-offset: -3px; }
.related a { min-height: 36px; }
.toolbar, .options { display: flex; align-items: center; gap: 9px; }
.toolbar > div:first-child { max-width: 340px; }
.filter-toggle { display: none; }
.mode button {
  display: grid; place-items: center; color: var(--ll-ink-muted); border-radius: 5px;
  height: 28px; width: 36px; cursor: pointer;
}
.mode button[aria-pressed=true] { color: var(--ll-ink); background: var(--ll-surface); box-shadow: var(--ll-shadow-sm); }
.cards { display: grid; gap: 15px; grid-template-columns: repeat(auto-fit, minmax(min(100%, 338px), 1fr)); }
.cards:has(> :only-child) { max-width: 630px; }
.cards:has(> :nth-child(2):last-child) { max-width: 1040px; }
.rows { display: grid; gap: 6px; }
@container fleet (max-width: 760px) {
  .stat { padding: 13px 2px; flex-direction: column; }
  .stat strong { font-size: 21px; }
  .stat svg { display: none; }
  .toolbar { gap: 7px; flex-wrap: wrap; }
  .toolbar > div:first-child { max-width: none; }
  .filter-toggle { display: inline-flex; }
  .options { display: none; order: 1; width: 100%; }
  .options.expanded { display: flex; }
  .options :deep(.control) { flex: 1; min-width: 0; height: 42px; }
  .control { height: 42px; min-width: 42px; }
  input.control { font-size: 16px; }
  input.control::placeholder { font-size: 13px; }
  .mode button { height: 34px; width: 39px; }
  .related a { min-height: 40px; }
}
@container fleet (max-width: 430px) {
  .fleet > div:first-child > div:first-child { flex-direction: column; }
  .related { justify-content: space-between; gap: 2px; padding: 0 10px; font-size: 12px; }
  .stat span { font-size: 12px; }
}
</style>
