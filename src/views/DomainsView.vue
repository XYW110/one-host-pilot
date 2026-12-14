<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  AlertTriangle,
  ArrowUpRight,
  ChevronRight,
  CloudDownload,
  Globe,
  PlugZap,
  RefreshCw,
  Search,
  Settings2,
  X,
} from 'lucide-vue-next'
import { InkBadge, InkCard } from '@/components/looseleaf'
import { Button, Input, Select, Sheet, Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui'
import EndpointDetailPanel from '@/components/domains/EndpointDetailPanel.vue'
import RegisteredDomainDetailPanel from '@/components/domains/RegisteredDomainDetailPanel.vue'
import PluginSettingsSheet from '@/components/plugins/PluginSettingsSheet.vue'
import {
  evaluateCertificateObservationDrift,
  matchCertificatesForEndpoint,
  matchCertificatesForRegisteredDomain,
} from '@/components/certificates/certificateObservation'
import {
  cleanRegistrarDisplay,
  formatObservedTime,
  formatTlsDaysLeft,
  getDnsProviderShortLabel,
  getDomainDnsStatus,
  getEndpointAlertReason,
  getEndpointDnsStatusMeta,
  getEndpointHealthMeta,
  getEndpointSortPriority,
  hasKnownDomainExpiry,
  isDomainExpiringSoon,
  isEndpointAttention,
  PENDING_REGISTRAR_HINT,
} from '@/components/domains/domainFormat'
import { getCertStatusMeta, useCertificatesStore } from '@/stores/certificates'
import { useOpsStore } from '@/stores/ops'
import { usePluginStore } from '@/stores/plugins'
import type { HostnameEndpoint, ManagedCertificateDTO, RegisteredDomain } from '@/types/domain'

const route = useRoute()
const router = useRouter()
const opsStore = useOpsStore()
const pluginStore = usePluginStore()
const certStore = useCertificatesStore()

const isDomainsEnabled = computed(() => pluginStore.isEnabled('domains'))
const isCertificatesEnabled = computed(() => pluginStore.isEnabled('certificates'))
const hasPendingConfirm = computed(() => opsStore.pendingAction.value !== null)

type DomainsTab = 'domains' | 'endpoints'
type DomOwnershipFilter = 'all' | 'managed' | 'external' | 'expiring'
type EpHealthFilter = 'all' | 'attention' | 'ok'

const DOM_OWNERSHIP_FILTERS = new Set<DomOwnershipFilter>(['all', 'managed', 'external', 'expiring'])
const EP_HEALTH_FILTERS = new Set<EpHealthFilter>(['all', 'attention', 'ok'])

function readQueryString(val: unknown): string {
  if (typeof val === 'string') return val.trim()
  if (Array.isArray(val) && typeof val[0] === 'string') return val[0].trim()
  return ''
}

function parseDomFilter(raw: string): DomOwnershipFilter {
  return DOM_OWNERSHIP_FILTERS.has(raw as DomOwnershipFilter)
    ? (raw as DomOwnershipFilter)
    : 'all'
}

function parseEpFilter(raw: string): EpHealthFilter {
  return EP_HEALTH_FILTERS.has(raw as EpHealthFilter)
    ? (raw as EpHealthFilter)
    : 'all'
}

// 默认进入「我的域名」页签，第二页签「站点观测」
const activeTab = ref<DomainsTab>('domains')
const providerConfigOpen = ref<boolean>(false)
const syncNeedsConfigHint = ref<string | null>(null)

const allDomains = computed(() => opsStore.registeredDomains.value)
const allEndpoints = computed(() => opsStore.hostnameEndpoints.value)
const dnsAccounts = computed(() => opsStore.dnsAccounts.value)
const allManagedCerts = computed(() => certStore.managedCertificates.value)

watch(isDomainsEnabled, (enabled) => {
  if (enabled) void opsStore.refreshDnsAccounts()
}, { immediate: true })

watch(() => isDomainsEnabled.value && isCertificatesEnabled.value, (enabled) => {
  if (enabled && !allManagedCerts.value.length && !certStore.isLoadingCertificates.value) {
    void certStore.refreshCertificates()
  }
}, { immediate: true })

const endpointsByDomain = computed(() => {
  const byDomain = new Map<string, HostnameEndpoint[]>()
  for (const ep of allEndpoints.value) {
    const list = byDomain.get(ep.registeredDomainId) ?? []
    list.push(ep)
    byDomain.set(ep.registeredDomainId, list)
  }
  return byDomain
})

interface DomainCertSummary {
  certCount: number
  primaryCert: ManagedCertificateDTO | null
  driftCount: number
  hasSevereDrift: boolean
}

const domainCertSummaryMap = computed<Record<string, DomainCertSummary>>(() => {
  if (!isCertificatesEnabled.value) return {}
  const map: Record<string, DomainCertSummary> = {}
  const certs = allManagedCerts.value
  for (const dom of allDomains.value) {
    const matched = matchCertificatesForRegisteredDomain(certs, dom)
    const eps = endpointsByDomain.value.get(dom.id) ?? []
    let driftCount = 0
    let hasSevereDrift = false
    for (const ep of eps) {
      const epCert = matchCertificatesForEndpoint(certs, ep)[0]
      if (!epCert) continue
      const drift = evaluateCertificateObservationDrift(epCert, {
        daysLeft: ep.tlsDaysLeft,
        tlsStatus: ep.tlsStatus,
        expectedHostname: ep.fqdn,
      })
      if (drift.drifted) {
        driftCount += 1
        if (drift.severity === 'danger') hasSevereDrift = true
      }
    }
    map[dom.id] = {
      certCount: matched.length,
      primaryCert: matched[0] ?? null,
      driftCount,
      hasSevereDrift,
    }
  }
  return map
})

function requestManagedCertForDomain(dom: RegisteredDomain) {
  const query: Record<string, string> = {
    action: 'create',
    domain: dom.domain,
    registeredDomainId: dom.id,
    wildcard: '1',
    source: 'domains',
  }
  if (dom.providerAccountId) {
    query.dnsAccountId = dom.providerAccountId
  }
  void router.push({ path: '/certificates', query })
}

function goToManagedCertificate(certId: string) {
  void router.push({ path: '/certificates', query: { cert: certId } })
}

// 我的域名筛选
const domOwnershipFilter = ref<DomOwnershipFilter>('all')
const domAccountFilter = ref<string>('all')
const domSearchQuery = ref<string>('')

const hasDomFilters = computed(
  () =>
    domOwnershipFilter.value !== 'all' ||
    domAccountFilter.value !== 'all' ||
    domSearchQuery.value.trim() !== '',
)

// 仅改动本页负责的参数；跳转关联资产和切换页签时必须同时释放旧的 focus。
function syncRouteQuery(selection?: { domain?: string; endpoint?: string }) {
  const query = { ...route.query }
  const tab = selection?.domain ? 'domains' : selection?.endpoint ? 'endpoints' : activeTab.value
  const filter = tab === 'endpoints' ? epHealthFilter.value : domOwnershipFilter.value
  if (tab === 'endpoints' || filter !== 'all') query.tab = tab
  else delete query.tab
  if (filter === 'all') delete query.filter
  else query.filter = filter
  if (selection) {
    delete query.focus
    delete query.domain
    delete query.endpoint
    Object.assign(query, selection)
  }
  void router.replace({ query, hash: route.hash })
}

function resetDomFilters() {
  domOwnershipFilter.value = 'all'
  domAccountFilter.value = 'all'
  domSearchQuery.value = ''
  syncRouteQuery()
}

const filteredDomains = computed<RegisteredDomain[]>(() => {
  const kw = domSearchQuery.value.trim().toLowerCase()
  return allDomains.value
    .filter((dom) => {
      const dns = getDomainDnsStatus(dom)
      if (domOwnershipFilter.value === 'managed' && !dns.managed) return false
      if (domOwnershipFilter.value === 'external' && dns.managed) return false
      if (domOwnershipFilter.value === 'expiring' && !isDomainExpiringSoon(dom)) return false
      if (domAccountFilter.value !== 'all' && dom.providerAccountId !== domAccountFilter.value) {
        return false
      }

      if (kw) {
        const hay = `${dom.domain} ${dom.registrar} ${dom.providerAccountName ?? ''} ${dom.nameservers.join(' ')} ${dns.badge} ${dns.hint}`.toLowerCase()
        if (!hay.includes(kw)) return false
      }
      return true
    })
    .sort((a, b) => {
      const aManaged = getDomainDnsStatus(a).managed ? 0 : 1
      const bManaged = getDomainDnsStatus(b).managed ? 0 : 1
      if (aManaged !== bManaged) return aManaged - bManaged
      return a.domain.localeCompare(b.domain)
    })
})

// 站点观测筛选
const epDomainFilter = ref<string>('all')
const epHealthFilter = ref<EpHealthFilter>('all')
const epSearchQuery = ref<string>('')

const hasEpFilters = computed(
  () =>
    epDomainFilter.value !== 'all' ||
    epHealthFilter.value !== 'all' ||
    epSearchQuery.value.trim() !== '',
)

function resetEpFilters() {
  epDomainFilter.value = 'all'
  epHealthFilter.value = 'all'
  epSearchQuery.value = ''
  syncRouteQuery()
}

const filteredEndpoints = computed<HostnameEndpoint[]>(() => {
  const kw = epSearchQuery.value.trim().toLowerCase()
  return allEndpoints.value
    .filter((ep) => {
      if (epDomainFilter.value !== 'all' && ep.registeredDomainId !== epDomainFilter.value) {
        return false
      }
      if (epHealthFilter.value === 'attention') {
        if (!isEndpointAttention(ep)) return false
      } else if (epHealthFilter.value === 'ok') {
        if (ep.endpointHealth !== 'ok') return false
      }

      if (kw) {
        const dom = opsStore.registeredDomainById(ep.registeredDomainId)
        const host = ep.linkedHostId ? opsStore.serverById(ep.linkedHostId) : undefined
        const dnsLabel = getEndpointDnsStatusMeta(ep).badgeLabel
        const reasonText = getEndpointAlertReason(ep).text
        const hay = `${ep.fqdn} ${ep.expectedValue} ${ep.observedValue ?? ''} ${dnsLabel} ${reasonText} ${dom?.domain ?? ''} ${host?.name ?? ''}`.toLowerCase()
        if (!hay.includes(kw)) return false
      }
      return true
    })
    .sort((a, b) => {
      const priorityDiff = getEndpointSortPriority(a) - getEndpointSortPriority(b)
      if (priorityDiff !== 0) return priorityDiff
      return a.fqdn.localeCompare(b.fqdn)
    })
})

const endpointRows = computed(() =>
  filteredEndpoints.value.map((ep) => {
    const health = getEndpointHealthMeta(ep.endpointHealth)
    const reason = getEndpointAlertReason(ep)
    const managedCert = isCertificatesEnabled.value
      ? (matchCertificatesForEndpoint(allManagedCerts.value, ep)[0] ?? null)
      : null
    const certDrift = managedCert
      ? evaluateCertificateObservationDrift(managedCert, {
          daysLeft: ep.tlsDaysLeft,
          tlsStatus: ep.tlsStatus,
          expectedHostname: ep.fqdn,
        })
      : null

    const observedLabel = ep.observedAt?.trim() ? formatObservedTime(ep.observedAt) : '尚未探测'
    const probeParts: string[] = []
    if (reason.isAlert) {
      if (ep.httpStatus !== null) probeParts.push(`HTTP ${ep.httpStatus}`)
      if (ep.tlsDaysLeft !== null && Number.isFinite(ep.tlsDaysLeft)) {
        probeParts.push(`TLS ${formatTlsDaysLeft(ep.tlsDaysLeft)}`)
      }
    }

    const hostName = ep.linkedHostId
      ? (opsStore.serverById(ep.linkedHostId)?.name ?? ep.linkedHostId)
      : '外部入口'

    return {
      ep,
      health,
      reason,
      reasonTooltip: reason.allReasons?.join('；') ?? reason.text,
      observedLabel,
      compactProbe: probeParts.join(' · '),
      hostName,
      managedCert,
      certDrift,
    }
  }),
)

const domainRows = computed(() => filteredDomains.value.map((domain) => {
  const dns = getDomainDnsStatus(domain)
  const summary = domainCertSummaryMap.value[domain.id]
  const cert = summary?.primaryCert
  return {
    domain, dns, summary, cert,
    certStatus: cert ? getCertStatusMeta(cert.status) : undefined,
    registrar: cleanRegistrarDisplay(domain.registrar),
    expiring: isDomainExpiringSoon(domain),
    endpointCount: endpointsByDomain.value.get(domain.id)?.length ?? 0,
  }
}))

interface FilterOption {
  value: DomOwnershipFilter | EpHealthFilter
  label: string
  count?: number
}

const domainFilters = computed<FilterOption[]>(() => {
  const managed = allDomains.value.filter((d) => getDomainDnsStatus(d).managed).length
  const expiring = allDomains.value.filter(isDomainExpiringSoon).length
  return [
    { value: 'all', label: '全部' },
    { value: 'managed', label: '托管', count: managed },
    { value: 'external', label: '外部', count: allDomains.value.length - managed },
    ...(expiring || domOwnershipFilter.value === 'expiring'
      ? [{ value: 'expiring' as const, label: '临期', count: expiring }]
      : []),
  ]
})
const endpointFilters = computed<FilterOption[]>(() => [
  { value: 'all', label: '全部' },
  { value: 'attention', label: '异常 / 告警', count: allEndpoints.value.filter(isEndpointAttention).length },
  { value: 'ok', label: '正常' },
])
const isDomainTab = computed(() => activeTab.value === 'domains')
const activeFilter = computed(() => isDomainTab.value ? domOwnershipFilter.value : epHealthFilter.value)
const hasFilters = computed(() => isDomainTab.value ? hasDomFilters.value : hasEpFilters.value)
const search = computed({
  get: () => isDomainTab.value ? domSearchQuery.value : epSearchQuery.value,
  set: (value: string) => {
    if (isDomainTab.value) domSearchQuery.value = value
    else epSearchQuery.value = value
  },
})

function setFilter(value: string) {
  if (isDomainTab.value) domOwnershipFilter.value = parseDomFilter(value)
  else epHealthFilter.value = parseEpFilter(value)
  syncRouteQuery()
}

// 全局搜索的 focus 指注册域。直接从完整数据集解析，异步到达即展示；关闭后轮询不会恢复选择。
const focusId = computed(() => readQueryString(route.query.focus))
const endpointId = computed(() => focusId.value ? '' : readQueryString(route.query.endpoint))
const domainId = computed(() => focusId.value || (endpointId.value ? '' : readQueryString(route.query.domain)))
const selectedDomain = computed(() => domainId.value ? opsStore.registeredDomainById(domainId.value) : undefined)
const selectedEndpoint = computed(() => endpointId.value ? opsStore.endpointById(endpointId.value) : undefined)
const selectionMissing = computed(() => Boolean((domainId.value || endpointId.value) && !selectedDomain.value && !selectedEndpoint.value))
const outsideFilter = computed(() => isDomainTab.value
  ? hasDomFilters.value && !filteredDomains.value.some((d) => d.id === domainId.value)
  : hasEpFilters.value && !filteredEndpoints.value.some((e) => e.id === endpointId.value))

watch(() => route.query, (query) => {
  const tab = readQueryString(query.tab)
  const filter = readQueryString(query.filter)
  const endpointTab = tab === 'endpoints' || (!tab && (filter === 'attention' || filter === 'ok'))
  if (endpointTab) epHealthFilter.value = parseEpFilter(filter)
  else if (tab === 'domains' || filter) domOwnershipFilter.value = parseDomFilter(filter)
  else if (!domainId.value && !endpointId.value) domOwnershipFilter.value = 'all'

  // 搜索、账号、所属域名与两个页签的筛选独立保留，无需为显示详情清空列表。
  activeTab.value = domainId.value ? 'domains' : endpointId.value || endpointTab ? 'endpoints' : 'domains'
}, { immediate: true })

function handleDrawerOpenChange(open: boolean) {
  if (open || hasPendingConfirm.value || providerConfigOpen.value) return
  const query = { ...route.query }
  delete query.domain
  delete query.endpoint
  delete query.focus
  if (!query.tab && !query.filter) {
    if (activeTab.value === 'endpoints' || activeFilter.value !== 'all') query.tab = activeTab.value
    if (activeFilter.value !== 'all') query.filter = activeFilter.value
  }
  void router.replace({ query, hash: route.hash })
}

function handleTabChange(next: string | number) {
  if (hasPendingConfirm.value) return
  activeTab.value = next === 'endpoints' ? 'endpoints' : 'domains'
  syncRouteQuery({})
}

function jumpToRegisteredDomain(id: string) {
  if (hasPendingConfirm.value || !opsStore.registeredDomainById(id)) return
  syncRouteQuery({ domain: id })
}

function jumpToEndpoint(id: string) {
  if (hasPendingConfirm.value || !opsStore.endpointById(id)) return
  syncRouteQuery({ endpoint: id })
}

function handleDiscover() {
  void opsStore.discoverHostAssets()
}

async function handleSyncProviders() {
  syncNeedsConfigHint.value = null
  const res = await opsStore.syncDomainsFromProviders()
  if (!res.ok && res.needsConfig) {
    syncNeedsConfigHint.value =
      res.error ?? '尚未配置域名商凭据，请先配置 Cloudflare、阿里云或腾讯云 / DNSPod。'
  }
}

function handleOpenProviderConfig() {
  syncNeedsConfigHint.value = null
  providerConfigOpen.value = true
}

function goToPlugins() {
  router.push('/plugins')
}

</script>

<template>
  <div class="assets space-y-3 text-[13px] text-ink">
    <!-- 插件停用状态 -->
    <template v-if="!isDomainsEnabled">
      <header class="flex items-center gap-2">
        <Globe class="h-4 w-4 text-ink-muted" />
        <h1 class="font-hand text-[18px] font-semibold tracking-tight text-ink">域名资产</h1>
        <InkBadge status="muted" label="已停用" size="xs" />
      </header>

      <div class="mx-auto mt-6 w-full max-w-lg">
        <InkCard seed="domains-plugin-disabled" status="muted" density="crisp" padding="md">
          <div class="flex flex-col gap-3">
            <div class="flex items-start gap-3">
              <div class="flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-border bg-muted/50 text-ink-muted">
                <PlugZap class="h-4 w-4" />
              </div>
              <div class="min-w-0">
                <h2 class="text-sm font-semibold text-ink">域名资产已停用</h2>
                <p class="mt-1 text-[13px] text-ink-muted">
                  插件已停用，历史数据已保留，主机上的服务不受影响。
                </p>
              </div>
            </div>
            <div class="flex justify-end border-t border-border pt-2.5">
              <Button variant="default" class="control" @click="goToPlugins">
                <span>前往插件与设置启用</span>
                <ArrowUpRight class="h-3.5 w-3.5" />
              </Button>
            </div>
          </div>
        </InkCard>
      </div>
    </template>

    <!-- 正常视图 -->
    <template v-else>
      <header class="flex flex-wrap items-center justify-between gap-2">
        <h2 class="font-hand text-[19px] font-semibold tracking-tight">域名与站点</h2>
        <div class="actions flex flex-wrap gap-2">
          <Button class="control" :disabled="opsStore.isSyncingDomains.value" @click="handleSyncProviders">
            <RefreshCw v-if="opsStore.isSyncingDomains.value" :size="15" class="animate-spin" />
            <CloudDownload v-else :size="15" />
            {{ opsStore.isSyncingDomains.value ? '同步中…' : '同步域名商' }}
          </Button>
          <Button class="control" @click="handleOpenProviderConfig">
            <Settings2 :size="15" /><span>配置<span class="action-object">域名商</span></span>
          </Button>
          <Button class="control" :disabled="opsStore.isDiscovering.value" @click="handleDiscover">
            <RefreshCw :size="15" :class="{ 'animate-spin': opsStore.isDiscovering.value }" />
            <span v-if="opsStore.isDiscovering.value">扫描中…</span>
            <span v-else>扫描<span class="action-object">主机</span>站点</span>
          </Button>
        </div>
      </header>
      <div v-if="syncNeedsConfigHint" role="alert"
        class="flex flex-wrap items-center gap-2 rounded-md border border-[var(--ll-warn-border)] bg-status-warn-bg px-3 py-2">
        <AlertTriangle :size="16" class="shrink-0 text-status-warn" />
        <span class="min-w-0 flex-1 [overflow-wrap:anywhere]">{{ syncNeedsConfigHint }}</span>
        <Button class="control" @click="handleOpenProviderConfig">配置域名商</Button>
      </div>
      <div v-if="selectionMissing && opsStore.hasInitialized.value" class="flex items-center justify-between gap-2 text-ink-muted">
        <span role="status">暂未找到该{{ domainId ? '域名' : '站点' }}。</span>
        <Button variant="ghost" class="control" @click="handleDrawerOpenChange(false)">取消定位</Button>
      </div>

      <Tabs :model-value="activeTab" @update:model-value="handleTabChange">
        <TabsList variant="underline">
          <TabsTrigger value="domains" class="min-h-11">
            <span class="text-[14px]">我的域名</span><span class="tabular-nums">{{ allDomains.length }}</span>
          </TabsTrigger>
          <TabsTrigger value="endpoints" class="min-h-11">
            <span class="text-[14px]">站点观测</span><span class="tabular-nums">{{ allEndpoints.length }}</span>
          </TabsTrigger>
        </TabsList>
        <div v-if="isDomainTab ? allDomains.length : allEndpoints.length" class="toolbar mt-3">
          <div class="states" role="group" :aria-label="isDomainTab ? '按 DNS 归属或到期时间筛选' : '按站点健康状态筛选'">
            <button v-for="opt in isDomainTab ? domainFilters : endpointFilters" :key="opt.value" type="button"
              :aria-pressed="activeFilter === opt.value" @click="setFilter(opt.value)">
              {{ opt.label }}
              <strong v-if="opt.count !== undefined" class="tabular-nums"
                :class="{ 'text-status-warn': opt.value === 'expiring' && opt.count, 'text-status-danger': opt.value === 'attention' && opt.count }">
                {{ opt.count }}
              </strong>
            </button>
          </div>
          <div class="search relative min-w-0 flex-1">
            <Search class="pointer-events-none absolute top-1/2 left-3 z-10 -translate-y-1/2 text-ink-muted" :size="15" />
            <Input v-model="search" type="search" class="control pl-[34px]"
              :aria-label="isDomainTab ? '搜索域名、账号或 NS' : '搜索站点域名、主机或 IP'"
              :placeholder="isDomainTab ? '搜索域名、账号或 NS…' : '搜索站点、主机或 IP…'" />
          </div>
          <Select v-if="isDomainTab && dnsAccounts.length >= 2" v-model="domAccountFilter" size="default"
            :options="[
              { value: 'all', label: '全部账号' },
              ...dnsAccounts.map((acct) => ({ value: acct.id, label: `${acct.name} (${getDnsProviderShortLabel(acct.provider) || acct.provider})` })),
            ]"
            aria-label="按域名商账号筛选" class="control scope min-w-0" content-class="max-w-[92vw] max-sm:[&_[role=option]]:min-h-11" />
          <Select v-else-if="!isDomainTab && allDomains.length > 1" v-model="epDomainFilter" size="default"
            :options="[{ value: 'all', label: '全部域名' }, ...allDomains.map((dom) => ({ value: dom.id, label: dom.domain }))]"
            aria-label="按所属域名筛选" class="control scope min-w-0" content-class="max-w-[92vw] max-sm:[&_[role=option]]:min-h-11" />
        </div>
        <div v-if="hasFilters" class="mt-2 flex items-center gap-2 text-ink-muted">
          <span role="status">匹配 {{ isDomainTab ? `${filteredDomains.length} 个域名` : `${filteredEndpoints.length} 个站点` }}</span>
          <Button variant="ghost" class="control" @click="isDomainTab ? resetDomFilters() : resetEpFilters()">
            <X :size="14" />清空筛选
          </Button>
        </div>

        <TabsContent value="domains">
          <InkCard v-if="!filteredDomains.length" seed="domains-empty" class="py-8 text-center text-ink-muted">
            <p v-if="!opsStore.hasInitialized.value">正在加载域名…</p>
            <p v-else-if="allDomains.length">没有匹配的域名。</p>
            <p v-else>暂无域名。配置域名商后可同步域名与解析，也可以扫描主机站点。</p>
          </InkCard>
          <InkCard v-else seed="domains-list" padding="none">
            <table class="domain-list w-full table-fixed text-left" aria-label="注册域名列表">
              <thead>
                <tr>
                  <th scope="col">域名</th>
                  <th scope="col" class="w-[22%]">DNS / 账号</th>
                  <th scope="col" class="w-[15%]">解析 / 站点</th>
                  <th scope="col" class="w-[16%]">域名到期</th>
                  <th v-if="isCertificatesEnabled" scope="col" class="w-[18%]">托管证书</th>
                  <th scope="col" class="w-10"><span class="sr-only">详情</span></th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="{ domain, dns, registrar, expiring, endpointCount, cert, certStatus, summary } in domainRows"
                  :key="domain.id" :data-focus-id="domain.id" :class="{ 'bg-muted': domainId === domain.id }"
                  @click="jumpToRegisteredDomain(domain.id)">
                  <td class="identity">
                    <button type="button" class="domain-name" :title="domain.domain"
                      :aria-label="`${domain.domain} · ${dns.managed ? '管理解析' : '查看域名详情'}`"
                      @click.stop="jumpToRegisteredDomain(domain.id)">{{ domain.domain }}</button>
                    <span v-if="domain.syncError" class="flex items-center gap-1 text-status-warn" :title="domain.syncError">
                      <AlertTriangle :size="13" />同步告警
                    </span>
                    <span v-else-if="registrar" class="registrar block truncate text-ink-muted" :title="registrar">{{ registrar }}</span>
                  </td>
                  <td class="dns" :title="[dns.hint, ...domain.nameservers].filter(Boolean).join(' · ')">
                    <span class="block truncate" :class="{ 'text-ink-muted': !dns.managed }">{{ dns.badge }}</span>
                    <span class="block truncate text-ink-muted" :title="dns.managed ? domain.providerAccountName : dns.hint">
                      {{ dns.managed ? domain.providerAccountName : '外部 DNS' }}
                    </span>
                  </td>
                  <td class="counts text-ink-2 tabular-nums">
                    <span v-if="dns.managed">{{ domain.recordCount ?? 0 }} 条解析</span>
                    <span class="block text-ink-muted">{{ endpointCount }} 个站点</span>
                  </td>
                  <td class="expiry tabular-nums" :class="expiring ? 'font-medium text-status-danger' : 'text-ink-2'">
                    <template v-if="hasKnownDomainExpiry(domain)">
                      <span class="block">{{ domain.expiresAt }}</span>
                      <span class="inline-flex items-center gap-1" :class="{ 'text-ink-muted': !expiring }">
                        <AlertTriangle v-if="expiring" :size="13" />
                        {{ domain.daysUntilExpiry < 0 ? '已过期' : `剩 ${domain.daysUntilExpiry} 天` }}
                      </span>
                    </template>
                    <span v-else class="text-ink-muted">{{ PENDING_REGISTRAR_HINT }}</span>
                  </td>
                  <td v-if="isCertificatesEnabled" class="certificate">
                    <button v-if="cert && certStatus" type="button" class="cert-link" :title="`查看托管证书 ${cert.name}`"
                      :aria-label="`查看托管证书 ${cert.name}`" @click.stop="goToManagedCertificate(cert.id)">
                      <span class="inline-flex items-center gap-1" :class="{
                        'text-status-danger': certStatus.variant === 'danger' || (cert.daysLeft !== null && cert.daysLeft < 0),
                        'text-status-warn': certStatus.variant === 'warn',
                      }">
                        <span class="cert-prefix">证书</span>
                        {{ cert.daysLeft !== null && certStatus.variant === 'ok' ? formatTlsDaysLeft(cert.daysLeft) : certStatus.label }}
                        <span v-if="summary && summary.certCount > 1">+{{ summary.certCount - 1 }}</span>
                        <ArrowUpRight :size="13" />
                      </span>
                      <span v-if="summary?.driftCount" class="block" :class="summary.hasSevereDrift ? 'text-status-danger' : 'text-status-warn'">
                        观测漂移 {{ summary.driftCount }}
                      </span>
                    </button>
                    <button v-else type="button" class="cert-link" :aria-label="`为 ${domain.domain} 申请托管证书`"
                      @click.stop="requestManagedCertForDomain(domain)">
                      <span class="inline-flex items-center gap-1">申请证书<ArrowUpRight :size="13" /></span>
                    </button>
                  </td>
                  <td class="arrow text-ink-muted"><ChevronRight :size="16" /></td>
                </tr>
              </tbody>
            </table>
          </InkCard>
        </TabsContent>

        <TabsContent value="endpoints">
          <InkCard v-if="!filteredEndpoints.length" seed="endpoints-empty" class="py-8 text-center text-ink-muted">
            <p v-if="!opsStore.hasInitialized.value">正在加载站点…</p>
            <p v-else-if="allEndpoints.length">没有匹配的站点。</p>
            <p v-else>暂无站点观测记录。扫描主机站点后可查看 DNS、TLS 和 HTTP 状态。</p>
          </InkCard>
          <InkCard v-else seed="endpoints-list" padding="none">
            <div class="endpoint-list">
              <div class="ep-row ep-heading" aria-hidden="true">
                <span>站点 / 主机</span><span>健康状态</span><span>观测结果</span><span>上次检查</span>
              </div>
              <button v-for="row in endpointRows" :key="row.ep.id" type="button" class="ep-row"
                :class="{ 'bg-muted': endpointId === row.ep.id }" @click="jumpToEndpoint(row.ep.id)">
                <span class="identity min-w-0">
                  <span class="block truncate text-[14px] font-semibold" :title="row.ep.fqdn">{{ row.ep.fqdn }}</span>
                  <span class="block truncate text-ink-muted" :title="row.hostName">{{ row.ep.recordType }} · {{ row.hostName }}</span>
                </span>
                <InkBadge class="health justify-self-start" :status="row.health.badgeStatus" :label="row.health.label" />
                <span class="observation min-w-0">
                  <span class="flex items-center gap-1.5" :title="row.reasonTooltip" :class="{
                    'text-status-danger': row.reason.tone === 'danger', 'text-status-warn': row.reason.tone === 'warn',
                  }">
                    <AlertTriangle v-if="row.reason.isAlert" :size="14" class="shrink-0" />
                    <span>{{ row.reason.text }}</span>
                    <span v-if="row.reason.extraCount" class="shrink-0">+{{ row.reason.extraCount }} 项</span>
                  </span>
                  <span v-if="row.compactProbe" class="block text-ink-muted">{{ row.compactProbe }}</span>
                  <span v-if="row.managedCert && row.certDrift?.drifted" class="block" :title="row.certDrift.detail"
                    :class="row.certDrift.severity === 'danger' ? 'text-status-danger' : 'text-status-warn'">
                    TLS 观测漂移 · 托管 {{ formatTlsDaysLeft(row.managedCert.daysLeft) }} / 观测 {{ formatTlsDaysLeft(row.ep.tlsDaysLeft) }}
                  </span>
                </span>
                <span class="observed text-ink-muted tabular-nums">
                  <span class="block">{{ row.observedLabel }}</span>
                  <span v-if="row.managedCert && !row.certDrift?.drifted && row.managedCert.daysLeft !== null" :title="row.managedCert.name">
                    托管证书 {{ formatTlsDaysLeft(row.managedCert.daysLeft) }}
                  </span>
                </span>
                <ChevronRight :size="16" class="arrow text-ink-muted" />
              </button>
            </div>
          </InkCard>
        </TabsContent>
      </Tabs>

      <Sheet :key="activeTab" :open="!providerConfigOpen && Boolean(selectedDomain || selectedEndpoint)"
        :size="isDomainTab ? 'xl' : 'lg'" side="right" :title="isDomainTab ? '域名详情' : '站点详情'"
        :prevent-close="hasPendingConfirm"
        body-class="max-sm:px-3 max-sm:[&_button]:min-h-11 max-sm:[&_input:not([type=checkbox])]:h-11 max-sm:[&_select]:h-11"
        @update:open="handleDrawerOpenChange">
        <p v-if="outsideFilter" class="mb-3 rounded bg-muted px-3 py-2 text-[13px] text-ink-muted">
          当前{{ isDomainTab ? '域名' : '站点' }}不在筛选结果中。
        </p>
        <RegisteredDomainDetailPanel v-if="selectedDomain" :key="selectedDomain.id" :domain="selectedDomain"
          @select-endpoint="jumpToEndpoint" @open-provider-config="handleOpenProviderConfig" />
        <EndpointDetailPanel v-else-if="selectedEndpoint" :key="selectedEndpoint.id" :endpoint="selectedEndpoint"
          @select-domain="jumpToRegisteredDomain" />
      </Sheet>
      <PluginSettingsSheet :open="providerConfigOpen" plugin-id="domains" plugin-name="域名资产"
        @update:open="providerConfigOpen = $event" />
    </template>
  </div>
</template>

<style scoped>
.assets { container: assets / inline-size; }
.control, .toolbar :deep(.control) { height: 36px; font-size: 13px; }
.toolbar, .states, .states button { display: flex; align-items: center; gap: 8px; }
.toolbar { flex-wrap: wrap; }
.states { padding: 2px; gap: 2px; background: var(--muted); border: 1px solid var(--border); border-radius: 8px; }
.states button { height: 30px; padding: 0 12px; border-radius: 5px; cursor: pointer; color: var(--ll-ink-muted); }
.states button:hover, .states button[aria-pressed=true] { color: var(--ll-ink); background: var(--card); }
.states button[aria-pressed=true] { box-shadow: var(--ll-shadow-sm); font-weight: 600; }
.search { margin-left: auto; max-width: 340px; }
.toolbar :deep(.scope) { width: 170px; }
.domain-list th, .ep-heading { background: var(--muted); color: var(--ll-ink-muted); font-weight: 500; }
.domain-list th, .domain-list td { padding: 8px 12px; }
.domain-list tbody tr, button.ep-row { border-top: 1px solid var(--border); cursor: pointer; }
.domain-list tbody tr:hover, button.ep-row:hover { background: var(--ll-surface-hover); }
.domain-name { display: block; max-width: 100%; text-align: left; overflow-wrap: anywhere; font-size: 14px; font-weight: 600; cursor: pointer; }
.domain-name:hover, .cert-link:hover { text-decoration: underline; }
.cert-link { color: var(--ll-marker); cursor: pointer; text-align: left; min-height: 36px; }
.cert-prefix { display: none; }
.ep-row {
  display: grid; grid-template-columns: minmax(0, 1fr) 84px minmax(0, 1.35fr) 138px 16px;
  width: 100%; align-items: center; gap: 12px; padding: 10px 14px; text-align: left; overflow-wrap: anywhere;
}
.ep-heading { padding-block: 8px; }
.assets button:focus-visible { outline: 2px solid var(--ring); outline-offset: -2px; }
@container assets (max-width: 790px) {
  .states { width: 100%; }
  .states button { justify-content: center; flex: 1; padding-inline: 4px; gap: 4px; }
  .search { max-width: none; }
  .toolbar :deep(.scope) { width: min(38%, 200px); }
  .domain-list, .domain-list tbody { display: block; }
  .domain-list thead { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  .domain-list tbody tr {
    position: relative; display: grid; grid-template-columns: minmax(0, 1fr) auto;
    gap: 5px 10px; align-items: center; padding: 10px 12px; overflow-wrap: anywhere;
  }
  .domain-list tbody tr:first-child, button.ep-row:first-of-type { border: none; }
  .domain-list td { display: block; min-width: 0; padding: 0; }
  .domain-list .identity { grid-area: 1 / 1; }
  .domain-list .registrar { display: none; }
  .domain-list .expiry { grid-area: 1 / 2; max-width: 116px; text-align: right; padding-right: 18px; font-size: 12px; }
  .domain-list .dns { grid-area: 2 / 1; }
  .domain-list .counts { grid-area: 2 / 2; text-align: right; }
  .domain-list .certificate { grid-column: 1 / -1; margin-block: -5px -6px; }
  .domain-list .arrow { position: absolute; top: 17px; right: 9px; }
  .cert-prefix { display: inline; }
  .cert-link { display: flex; align-items: center; gap: 12px; min-height: 42px; }
  .ep-heading { display: none; }
  button.ep-row { grid-template-columns: minmax(0, 1fr) auto 16px; gap: 6px 8px; padding: 12px; }
  .ep-row .arrow { grid-area: 1 / 3; }
  .ep-row .observation, .ep-row .observed { grid-column: 1 / -1; }
  .ep-row .observed { display: flex; flex-wrap: wrap; gap: 8px; font-size: 12px; }
}
@container assets (max-width: 640px) {
  .control, .toolbar :deep(.control) { height: 42px; }
  .search input { font-size: 16px; }
  .search input::placeholder { font-size: 13px; }
  .states button { height: 38px; }
  .actions { width: 100%; }
  .actions .control { flex: 1; padding-inline: 6px; }
}
@container assets (max-width: 410px) {
  .actions { gap: 5px; }
  .action-object { display: none; }
  .states button { padding-inline: 2px; }
  .toolbar :deep(.scope) { width: 110px; padding-inline: 8px; }
}
</style>
