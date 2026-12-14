<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowUpRight, ChevronRight, Globe, RefreshCw, Search, Server, X } from 'lucide-vue-next'
import { InkCard } from '@/components/looseleaf'
import { Button, Input, Select, Sheet } from '@/components/ui'
import ServiceDetailPanel from '@/components/services/ServiceDetailPanel.vue'
import {
  buildHostServiceCard,
  extractHostname,
  getEntryCheckMeta,
  getInstanceStatusMeta,
  getRollupMeta,
  getRuntimeProviderMeta,
  isServiceCardAttention,
  matchesServiceCardFilter,
  sortHostServiceCards,
  type HostServiceCardModel,
  type ServiceRuntimeCategory,
} from '@/components/services/serviceFormat'
import { useOpsStore } from '@/stores/ops'
import type { DeploymentInstance } from '@/types/domain'

const route = useRoute()
const router = useRouter()
const opsStore = useOpsStore()
const hasPendingConfirm = computed(() => opsStore.pendingAction.value !== null)
const allServices = opsStore.services
const allServers = opsStore.servers

type ServiceStatus = 'all' | 'attention' | 'healthy'
const searchQuery = ref('')
const hostFilter = ref('all')
const runtimeFilter = ref<'all' | ServiceRuntimeCategory>('all')
const statusFilter = ref<ServiceStatus>('all')

function queryValue(raw: unknown) {
  const value = Array.isArray(raw) ? raw[0] : raw
  return typeof value === 'string' ? value.trim() : ''
}

watch(() => route.query, (query) => {
  // 同页全局搜索只传 focus 时，保留列表原来的状态筛选。
  if (queryValue(query.focus) && query.status === undefined) return
  const status = queryValue(query.status)
  statusFilter.value = status === 'attention' || status === 'healthy' ? status : 'all'
}, { immediate: true })

function setStatusFilter(next: ServiceStatus) {
  statusFilter.value = next
  void router.replace({ query: { ...route.query, status: next === 'all' ? undefined : next } })
}

const hostFilterOptions = computed(() => [
  { value: 'all', label: '全部主机' },
  ...allServers.value.map((srv) => ({ value: srv.id, label: srv.name })),
])

const runtimeFilterOptions = [
  { value: 'all', label: '全部类型' },
  { value: 'compose', label: 'Compose' },
  { value: 'standalone_pool', label: '独立与工作池' },
  { value: 'bt', label: '宝塔' },
  { value: 'systemd', label: 'systemd' },
] as const

const hasActiveFilters = computed(() => searchQuery.value.trim() !== '' || hostFilter.value !== 'all' ||
  runtimeFilter.value !== 'all' || statusFilter.value !== 'all')

function resetFilters() {
  searchQuery.value = ''
  hostFilter.value = 'all'
  runtimeFilter.value = 'all'
  setStatusFilter('all')
}

// 每台主机只列出本机实例；入口检查与跨主机汇总属于服务，不等同于本机运行状态。
const deployments = computed(() => {
  const byHost = new Map<string, HostServiceCardModel[]>(allServers.value.map((host) => [host.id, []]))
  const attention = new Set<string>()
  let instanceCount = 0
  let entryFailed = 0
  for (const service of allServices.value) {
    instanceCount += service.instances.length
    if (service.entryCheck.status === 'fail') entryFailed++
    const instances = new Map<string, DeploymentInstance[]>()
    for (const inst of service.instances) {
      const list = instances.get(inst.hostId) ?? []
      list.push(inst)
      instances.set(inst.hostId, list)
    }
    const project = opsStore.projectById(service.projectId)
    const linkedEndpoints = opsStore.getEndpointsByService(service.id)
    for (const [hostId, hostInstances] of instances) {
      const card = buildHostServiceCard({
        hostId, service, hostInstances, project, linkedEndpoints,
        resolveHostName: (id) => opsStore.serverById(id)?.name ?? id,
      })
      if (isServiceCardAttention(card)) attention.add(service.id)
      // 保留暂不在主机清单中的部署。
      const cards = byHost.get(hostId) ?? []
      cards.push(card)
      byHost.set(hostId, cards)
    }
  }
  return { byHost, instanceCount, entryFailed, attention: attention.size }
})

const statusOptions = computed(() => [
  { value: 'all', label: '全部', count: allServices.value.length },
  { value: 'attention', label: '需关注', count: deployments.value.attention },
  { value: 'healthy', label: '健康', count: allServices.value.length - deployments.value.attention },
] as const)

function instanceState(card: HostServiceCardModel) {
  const { abnormalCount, hostInstances, poolStats, service } = card
  if (abnormalCount) {
    if (hostInstances.length === 1) {
      const meta = getInstanceStatusMeta(card.firstInst.status)
      return { label: meta.label, dot: meta.dotClass }
    }
    return {
      label: `${abnormalCount} 个实例异常`,
      dot: abnormalCount === hostInstances.length ? 'bg-status-danger' : 'bg-status-warn',
    }
  }
  if (poolStats && poolStats.poolRunning < poolStats.poolSize) {
    return { label: '副本不足', dot: 'bg-status-warn' }
  }
  if (service.runtimeRollupStatus !== 'healthy') {
    return { label: `本机运行 · 服务${getRollupMeta(service.runtimeRollupStatus).label}`, dot: 'bg-status-warn' }
  }
  return { label: '运行中', dot: 'bg-status-ok' }
}

const hostSections = computed(() => {
  const sections = []
  for (const [hostId, cards] of deployments.value.byHost) {
    if (hostFilter.value !== 'all' && hostFilter.value !== hostId) continue
    const host = opsStore.serverById(hostId)
    const matches = cards.filter((card) => matchesServiceCardFilter(card, {
      keyword: searchQuery.value, runtime: runtimeFilter.value, status: statusFilter.value, host,
    }))
    if (hasActiveFilters.value && !matches.length) continue
    const region = host?.region.trim() ?? ''
    sections.push({
      hostId, host,
      region: [host?.name.trim().toLowerCase(), hostId.toLowerCase()].includes(region.toLowerCase()) ? '' : region,
      rows: sortHostServiceCards(matches).map((card) => {
        const check = card.service.entryCheck
        const runtimes = new Set(card.hostInstances.map((inst) => getRuntimeProviderMeta(inst).shortLabel))
        return {
          card,
          state: instanceState(card),
          runtime: runtimes.size > 1 ? [...runtimes].join(' + ') : card.runtimePill,
          entry: extractHostname(check.url) || card.entryHost,
          entryStatus: getEntryCheckMeta(check.status, check).label,
          provider: getRuntimeProviderMeta(card.firstInst),
        }
      }),
    })
  }
  return sections
})

const visibleIds = computed(() => new Set(hostSections.value.flatMap((section) =>
  section.rows.map(({ card }) => card.service.id),
)))

// URL 是详情选择的唯一来源。等待全量数据到达，不依赖当前筛选，也不在刷新时写入打开状态。
const focusId = computed(() => queryValue(route.query.focus))
const selectedServiceId = computed(() => focusId.value || queryValue(route.query.service))
const selectedService = computed(() => selectedServiceId.value ? opsStore.serviceById(selectedServiceId.value) : undefined)
const selectedHostId = ref('')
watch([selectedServiceId, focusId], ([id, focus]) => {
  if (!id || focus) selectedHostId.value = ''
})

function openServiceDrawer(card: HostServiceCardModel) {
  selectedHostId.value = card.hostId
  void router.replace({ query: { ...route.query, focus: undefined, service: card.service.id } })
}

function handleDrawerOpenChange(open: boolean) {
  if (open || hasPendingConfirm.value || !selectedServiceId.value) return
  const query = { ...route.query }
  delete query.focus
  delete query.service
  if (statusFilter.value !== 'all') query.status = statusFilter.value
  void router.replace({ query, hash: route.hash })
}

function handleDiscover(hostId?: string) {
  void opsStore.discoverHostAssets(hostId)
}
</script>

<template>
  <div class="services space-y-3 text-[13px] text-ink">
    <header class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <h2 class="font-hand text-[19px] font-semibold tracking-tight">服务部署</h2>
        <span class="text-ink-muted tabular-nums">
          {{ allServers.length }} 台主机 · {{ deployments.instanceCount }} 个实例
        </span>
        <span v-if="deployments.entryFailed" class="font-medium text-status-danger">
          {{ deployments.entryFailed }} 个服务入口异常
        </span>
      </div>
      <Button class="control" :disabled="opsStore.isDiscovering.value" @click="handleDiscover()"
        title="扫描在线主机的 Docker、工作池、宝塔项目与 Nginx 域名">
        <RefreshCw :size="15" :class="{ 'animate-spin': opsStore.isDiscovering.value }" />
        {{ opsStore.isDiscovering.value ? '同步中…' : '发现并同步资产' }}
      </Button>
    </header>

    <div v-if="allServices.length || allServers.length" class="toolbar">
      <div class="states" role="group" aria-label="按服务状态筛选（跨主机服务只计一次）">
        <button v-for="item in statusOptions" :key="item.value" type="button"
          :aria-pressed="statusFilter === item.value"
          @click="setStatusFilter(statusFilter === item.value ? 'all' : item.value)">
          {{ item.label }}
          <strong class="tabular-nums" :class="{ 'text-status-warn': item.value === 'attention' && item.count }">{{ item.count }}</strong>
        </button>
      </div>
      <div class="search relative min-w-0 flex-1">
        <Search class="pointer-events-none absolute top-1/2 left-3 z-10 -translate-y-1/2 text-ink-muted" :size="15" />
        <Input v-model="searchQuery" type="search" class="control pl-[34px]" aria-label="搜索服务、主机、容器、端口、域名或目录"
          placeholder="搜索服务、主机、容器、端口或域名…" />
      </div>
      <div class="options flex gap-2">
        <Select v-if="allServers.length > 1" v-model="hostFilter" :options="hostFilterOptions" size="default"
          aria-label="按主机筛选" class="control w-[152px] min-w-0" content-class="max-w-[92vw] max-sm:[&_[role=option]]:min-h-11" />
        <Select :model-value="runtimeFilter" :options="runtimeFilterOptions" size="default" aria-label="按运行类型筛选"
          class="control w-[140px] min-w-0" content-class="max-sm:[&_[role=option]]:min-h-11"
          @update:model-value="runtimeFilter = $event as 'all' | ServiceRuntimeCategory" />
      </div>
    </div>
    <div v-if="hasActiveFilters" class="flex flex-wrap items-center gap-2 text-ink-muted">
      <span role="status">匹配 {{ visibleIds.size }} 项服务 · {{ hostSections.length }} 台主机</span>
      <Button variant="ghost" class="control" @click="resetFilters"><X :size="14" />清空筛选</Button>
    </div>

    <div v-if="selectedServiceId && !selectedService && opsStore.hasInitialized.value" class="flex items-center justify-between gap-2 text-ink-muted">
      <span role="status">暂未找到该服务。</span>
      <Button variant="ghost" class="control" @click="handleDrawerOpenChange(false)">取消定位</Button>
    </div>
    <InkCard v-if="!allServices.length && !allServers.length" seed="services-empty" class="py-8 text-center text-ink-muted">
      <p v-if="!opsStore.hasInitialized.value">正在加载服务…</p>
      <p v-else>暂无服务，请先在服务器总览接入主机并同步资产。</p>
    </InkCard>
    <InkCard v-else-if="!hostSections.length" seed="services-no-match" class="py-8 text-center text-ink-muted">
      没有符合当前筛选条件的服务
    </InkCard>

    <InkCard v-for="section in hostSections" :key="section.hostId" as="section" :seed="`deploy-${section.hostId}`" padding="none">
      <header class="host-bar flex items-center justify-between gap-2 bg-muted/40">
        <div class="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5">
          <h3 class="flex min-w-0 items-center gap-1.5 text-[14px] font-semibold">
            <Server :size="15" class="shrink-0 text-ink-muted" />
            <RouterLink v-if="section.host" :to="`/hosts/${section.hostId}`" class="inline-flex min-w-0 items-center gap-1 hover:underline"
              :title="`主机详情 · ${section.host.name}`">
              <span class="truncate">{{ section.host.name }}</span><ArrowUpRight :size="14" class="shrink-0" />
            </RouterLink>
            <span v-else class="truncate">{{ section.hostId }}</span>
          </h3>
          <span v-if="section.host?.probeStatus !== 'online'" class="font-medium text-status-warn">
            {{ !section.host ? '主机未知' : section.host.probeStatus === 'stale' ? '旧样本' : '探针断联' }}
          </span>
          <span v-if="section.host?.ip" class="font-mono-num truncate text-ink-muted">{{ section.host.ip }}</span>
          <span v-if="section.region" class="truncate text-ink-muted">{{ section.region }}</span>
          <span class="text-ink-muted">{{ section.rows.length ? `${section.rows.length} 项服务` : '尚未发现服务' }}</span>
        </div>
        <Button v-if="section.host" variant="ghost" class="control px-2" :disabled="opsStore.isDiscovering.value"
          :aria-label="`同步 ${section.host.name} 资产`" @click="handleDiscover(section.hostId)">
          <RefreshCw :size="14" :class="{ 'animate-spin': opsStore.isDiscovering.value }" />同步
        </Button>
      </header>
      <div v-for="{ card, state, runtime, entry, entryStatus, provider } in section.rows" :key="card.key"
        :data-focus-id="card.service.id" class="service-row border-t border-border hover:bg-muted/35"
        :class="{ 'bg-muted': selectedServiceId === card.service.id && (!selectedHostId || selectedHostId === section.hostId) }">
        <button type="button" class="service-info" aria-haspopup="dialog"
          @click="openServiceDrawer(card)">
          <span class="identity min-w-0">
            <span class="flex items-center gap-1.5">
              <span class="truncate text-[14px] font-semibold" :title="card.service.name">{{ card.service.name }}</span>
              <span v-if="card.uniqueHostCount > 1" class="shrink-0 rounded bg-muted px-1.5 text-[12px] text-ink-2"
                :title="`同时部署在 ${card.otherHostNames.join('、')}`">跨 {{ card.uniqueHostCount }} 机</span>
            </span>
            <span v-if="card.projectTag" class="block truncate text-ink-muted">{{ card.projectTag }}</span>
          </span>
          <span class="runtime min-w-0">
            <span class="flex items-center gap-1.5">
              <span class="size-2 shrink-0 rounded-full" :class="state.dot"></span>
              <span class="font-medium">{{ state.label }}</span>
            </span>
            <span class="block truncate text-ink-muted" :title="card.hostInstances.map(i => i.targetObjectId).join('、')">
              {{ runtime }}
              <span v-if="card.ports.length" class="font-mono-num"> · :{{ card.ports.join(' :') }}</span>
            </span>
          </span>
          <span class="entry min-w-0">
            <span v-if="entry" class="flex min-w-0 items-center gap-1.5">
              <Globe :size="14" class="shrink-0 text-ink-muted" />
              <span class="font-mono-num truncate" :title="card.service.entryCheck.url || entry">{{ entry }}</span>
            </span>
            <span v-if="entry || card.entryProbed" class="block truncate"
              :class="card.entryStatus === 'fail' ? 'text-status-danger' : card.entryStatus === 'warn' ? 'text-status-warn' : 'text-ink-muted'" :title="card.service.entryCheck.note">
              {{ entryStatus }}<span v-if="card.entryHttpCode !== null" class="font-mono-num"> · HTTP {{ card.entryHttpCode }}</span>
            </span>
            <span v-else class="block truncate text-ink-muted" :title="card.workdir">内部服务{{ card.workdir ? ` · ${card.workdir}` : '' }}</span>
          </span>
          <ChevronRight :size="16" class="detail-arrow text-ink-muted" />
        </button>
        <RouterLink class="runtime-link text-marker hover:underline"
          :to="{ path: `/hosts/${section.hostId}`, query: { tab: provider.hostTab, focus: card.firstInst.targetObjectId } }"
          :title="`前往 ${provider.label} · ${card.firstInst.targetObjectId}`">
          {{ provider.shortLabel }}<ArrowUpRight :size="14" class="shrink-0" />
        </RouterLink>
      </div>
    </InkCard>

    <Sheet :open="Boolean(selectedService)" :prevent-close="hasPendingConfirm" side="right" size="lg" title="服务详情"
      body-class="[overflow-wrap:anywhere] [&_p]:text-[13px] [&_button]:min-h-8 [&_button]:text-[13px] max-sm:px-3 max-sm:[&_button]:min-h-11"
      @update:open="handleDrawerOpenChange">
      <ServiceDetailPanel v-if="selectedService" :key="selectedService.id" :service="selectedService"
        :outside-filter="hasActiveFilters && !visibleIds.has(selectedService.id)" :focus-host-id="selectedHostId || undefined" />
    </Sheet>
  </div>
</template>

<style scoped>
.services { container: services / inline-size; }
.toolbar, .states, .states button, .runtime-link { display: flex; align-items: center; gap: 8px; }
.toolbar { flex-wrap: wrap; }
.toolbar :deep(.control), .control { height: 36px; font-size: 13px; }
.search { min-width: 200px; max-width: 380px; margin-left: auto; }
.states { padding: 2px; gap: 2px; background: var(--muted); border: 1px solid var(--border); border-radius: 8px; }
.states button { height: 30px; padding: 0 12px; border-radius: 5px; cursor: pointer; color: var(--ll-ink-muted); }
.states button:hover, .states button[aria-pressed=true] { color: var(--ll-ink); background: var(--card); }
.states button[aria-pressed=true] { box-shadow: var(--ll-shadow-sm); font-weight: 600; }
.host-bar { padding: 4px 10px 4px 16px; }
.service-row { display: flex; align-items: center; gap: 8px; padding-right: 12px; }
.service-info {
  display: grid; grid-template-columns: minmax(0, 1.15fr) minmax(0, 1fr) minmax(0, 1.3fr) 16px;
  flex: 1; min-width: 0; align-items: center; gap: 12px; padding: 11px 8px 11px 16px; cursor: pointer; text-align: left;
}
.runtime-link { width: 100px; min-height: 36px; justify-content: center; gap: 3px; }
.states button:focus-visible, .service-info:focus-visible, .runtime-link:focus-visible { outline: 2px solid var(--ring); outline-offset: -2px; }
@container services (max-width: 840px) {
  .search { flex-basis: 100%; order: -1; max-width: none; }
  .options { margin-left: auto; }
}
@container services (max-width: 680px) {
  .toolbar :deep(.control), .control { height: 42px; }
  .search input { font-size: 16px; }
  .search input::placeholder { font-size: 13px; }
  .states, .options { width: 100%; }
  .states button, .options :deep(.control) { flex: 1; justify-content: center; padding-inline: 6px; }
  .states button { height: 38px; }
  .host-bar { padding: 6px 6px 6px 12px; }
  .host-bar a { min-height: 40px; }
  .host-bar h3 { max-width: 100%; }
  .service-row { position: relative; padding: 0; }
  .service-info { grid-template-columns: minmax(0, 1fr) auto; gap: 6px; padding: 12px; }
  .identity { padding-right: 80px; grid-column: 1 / -1; }
  .runtime { grid-column: 1; }
  .runtime, .entry { display: flex; flex-wrap: wrap; align-items: center; gap: 2px 10px; }
  .entry { grid-column: 1 / -1; }
  .runtime-link { position: absolute; top: 0; right: 4px; width: auto; max-width: 90px; min-height: 44px; padding: 0 6px; }
  .detail-arrow { grid-area: 2 / 2; }
}
</style>
