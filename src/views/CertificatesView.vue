<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  AlertTriangle,
  ArrowUpRight,
  Clock,
  KeyRound,
  Link2,
  Lock,
  Pencil,
  Play,
  PlugZap,
  Plus,
  RefreshCw,
  RotateCcw,
  Save,
  Search,
  ShieldCheck,
  Sparkles,
  Star,
  Trash2,
  X,
} from 'lucide-vue-next'
import { InkBadge, InkCard } from '@/components/looseleaf'
import { Badge, Button, Input, Switch, Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui'
import DnsAccountManager from '@/components/dns/DnsAccountManager.vue'
import ManagedCertificateDetailSheet from '@/components/certificates/ManagedCertificateDetailSheet.vue'
import ManagedCertificateFormSheet from '@/components/certificates/ManagedCertificateFormSheet.vue'
import {
  certCoversHostname,
  evaluateCertificateObservationDrift,
  matchEndpointsForCertificate,
  type CertificateDeployTargetPrefill,
  type ManagedCertificateFormPrefill,
} from '@/components/certificates/certificateObservation'
import { formatTimeShort } from '@/components/host/hostFormat'
import {
  ACME_CA_META,
  getAcmeCaLabel,
  getAcmeCaShortLabel,
  getBtSiteTypeLabel,
  getCertKeyAlgoLabel,
  getCertStatusMeta,
  getDeployTargetTypeShortLabel,
  isManagedCertExpiringSoon,
  isManagedCertNeedsAttention,
  useCertificatesStore,
} from '@/stores/certificates'
import { useClaudeStore } from '@/stores/claude'
import { useOpsStore } from '@/stores/ops'
import { usePluginStore } from '@/stores/plugins'
import type {
  ACMEAccountDTO,
  ACMECAProvider,
  BtSiteType,
  CertDeployTargetType,
  ManagedCertificateDTO,
  ManagedCertificateMutationResponse,
} from '@/types/domain'

type CertWorkspaceTab = 'managed' | 'acme' | 'dns'
type CertStatusFilter =
  | 'all'
  | 'attention'
  | 'expiring'
  | 'issue_failed'
  | 'pending_catchup'
  | 'deploy_failed'
  | 'issued'
  | 'pending'

const route = useRoute()
const router = useRouter()
const pluginStore = usePluginStore()
const opsStore = useOpsStore()
const certStore = useCertificatesStore()
const claudeStore = useClaudeStore()

const isCertificatesEnabled = computed(() => pluginStore.isEnabled('certificates'))
const isDomainsEnabled = computed(() => pluginStore.isEnabled('domains'))
const acmeAccounts = computed(() => certStore.acmeAccounts.value)
const dnsAccounts = computed(() => opsStore.dnsAccounts.value)
const managedCertificates = computed(() => certStore.managedCertificates.value)
const certSummary = computed(() => certStore.certificatesSummary.value)
const canCreate = computed(() => acmeAccounts.value.length > 0 && dnsAccounts.value.length > 0)
const loadingAccounts = computed(() => certStore.isLoadingAcmeAccounts.value || opsStore.isLoadingDnsAccounts.value)

function parseTabQuery(raw: unknown): CertWorkspaceTab {
  const val = typeof raw === 'string' ? raw.trim() : Array.isArray(raw) ? String(raw[0] ?? '').trim() : ''
  if (val === 'dns' || val === 'acme' || val === 'managed') return val
  return 'managed'
}

function parseFilterQuery(raw: unknown): CertStatusFilter {
  const val = typeof raw === 'string' ? raw.trim() : Array.isArray(raw) ? String(raw[0] ?? '').trim() : ''
  if (
    val === 'attention' ||
    val === 'expiring' ||
    val === 'issue_failed' ||
    val === 'pending_catchup' ||
    val === 'deploy_failed' ||
    val === 'issued' ||
    val === 'pending'
  ) {
    return val
  }
  return 'all'
}

function setStatusFilter(next: CertStatusFilter) {
  statusFilter.value = next
  const query = { ...route.query }
  if (next === 'all') {
    delete query.filter
  } else {
    query.filter = next
  }
  if (route.query.filter !== query.filter) {
    void router.replace({ query, hash: route.hash })
  }
}

function toggleSummaryFilter(target: CertStatusFilter) {
  const toggleable = target !== 'attention' && target !== 'pending'
  setStatusFilter(toggleable && statusFilter.value === target ? 'all' : target)
}

function clearFilters() {
  searchQuery.value = ''
  setStatusFilter('all')
}

const activeTab = ref<CertWorkspaceTab>(parseTabQuery(route.query.tab))
const statusFilter = ref<CertStatusFilter>(parseFilterQuery(route.query.filter))
const searchQuery = ref('')

watch(
  () => route.query.tab,
  (raw) => {
    const next = parseTabQuery(raw)
    if (next !== activeTab.value) {
      activeTab.value = next
    }
  },
)

watch(
  () => route.query.filter,
  (raw) => {
    // Searching from this page should not reset the list behind the sheet.
    if (raw === undefined && readRouteQueryString(route.query.focus)) return
    statusFilter.value = parseFilterQuery(raw)
  },
)

function handleTabChange(next: string | number) {
  const tab = parseTabQuery(String(next))
  activeTab.value = tab
  if (route.query.tab !== tab) {
    const query = { ...route.query }
    query.tab = tab
    if (tab !== 'managed') delete query.focus
    void router.replace({ query, hash: route.hash })
  }
}

// Managed Certificates Form, Detail Drawers & Cross-Page Prefill State
const formSheetOpen = ref(false)
const editingCert = ref<ManagedCertificateDTO | null>(null)
const formPrefill = ref<ManagedCertificateFormPrefill | null>(null)
const detailSheetOpen = ref(false)
const selectedCertId = ref<string | null>(null)
const pendingCertIdFromRoute = ref<string | null>(null)
const pendingBindTarget = ref<CertificateDeployTargetPrefill | null>(null)
const activeTargetPrefill = ref<CertificateDeployTargetPrefill | null>(null)

function readRouteQueryString(raw: unknown): string {
  if (typeof raw === 'string') return raw.trim()
  if (Array.isArray(raw) && typeof raw[0] === 'string') return raw[0].trim()
  return ''
}

function readRoutePositiveInt(raw: unknown): number | undefined {
  const str = readRouteQueryString(raw)
  if (!str) return undefined
  const num = Number(str)
  return Number.isSafeInteger(num) && num > 0 ? num : undefined
}

// A successful issue may immediately remove the row from the active filter.
const justIssuedId = ref('')
const justIssued = computed(() =>
  managedCertificates.value.find((c) => c.id === justIssuedId.value && c.hasCertificate && c.status !== 'failed'),
)

const selectedCert = computed<ManagedCertificateDTO | null>(() => {
  if (!selectedCertId.value) return null
  return managedCertificates.value.find((c) => c.id === selectedCertId.value) ?? null
})

// Keep focus in the URL while the sheet is open. Resolve against the unfiltered
// list; the plugin and its data may become available in either order.
const focusId = computed(() => activeTab.value === 'managed' ? readRouteQueryString(route.query.focus) : '')
const focusedCert = computed(() =>
  focusId.value ? managedCertificates.value.find((c) => c.id === focusId.value) : undefined,
)

function clearFocus() {
  if (!focusId.value) return
  const query = { ...route.query }
  delete query.focus
  if (query.filter === undefined && statusFilter.value !== 'all') query.filter = statusFilter.value
  void router.replace({ query, hash: route.hash })
}

function handleDetailChange(open: boolean) {
  detailSheetOpen.value = open
  if (!open) {
    activeTargetPrefill.value = null
    clearFocus()
  }
}

watch(
  [isCertificatesEnabled, focusId, () => focusedCert.value?.id],
  ([enabled, id], [, previousId]) => {
    if (id) pendingCertIdFromRoute.value = null
    if (enabled && focusedCert.value) {
      formSheetOpen.value = false
      openDetailCertSheet(focusedCert.value)
    } else if (id || (previousId && selectedCertId.value === previousId)) {
      detailSheetOpen.value = false
      activeTargetPrefill.value = null
    }
  },
  { immediate: true },
)

// Compute per-cert read-only observation drift count.
const certDriftCountMap = computed<Record<string, number>>(() => {
  const map: Record<string, number> = {}
  const endpoints = opsStore.hostnameEndpoints.value
  for (const cert of managedCertificates.value) {
    if (!cert.hasCertificate || cert.daysLeft === null) continue
    let count = 0
    for (const ep of matchEndpointsForCertificate(cert, endpoints)) {
      const drift = evaluateCertificateObservationDrift(cert, {
        daysLeft: ep.tlsDaysLeft,
        tlsStatus: ep.tlsStatus,
        expectedHostname: ep.fqdn,
      })
      if (drift.drifted) count += 1
    }
    if (count > 0) map[cert.id] = count
  }
  return map
})

const bindCandidateCerts = computed(() => {
  const bind = pendingBindTarget.value
  if (!bind) return []
  const sourceDomain = (bind.sourceDomain ?? '').trim().toLowerCase()
  return [...managedCertificates.value]
    .map((cert) => ({
      cert,
      domainMatched: Boolean(sourceDomain) && certCoversHostname(cert, sourceDomain),
    }))
    .sort((a, b) => {
      if (a.domainMatched !== b.domainMatched) return Number(b.domainMatched) - Number(a.domainMatched)
      const aIssued = a.cert.hasCertificate ? 1 : 0
      const bIssued = b.cert.hasCertificate ? 1 : 0
      if (aIssued !== bIssued) return bIssued - aIssued
      return a.cert.name.localeCompare(b.cert.name)
    })
})

const filteredCertificates = computed<ManagedCertificateDTO[]>(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return managedCertificates.value.filter((cert) => {
    if (statusFilter.value === 'issued' && cert.status !== 'issued' && cert.status !== 'renew_due') return false
    if (statusFilter.value === 'pending' && cert.status !== 'pending' && cert.status !== 'issuing') return false
    if (statusFilter.value === 'expiring' && !isManagedCertExpiringSoon(cert)) return false
    if (statusFilter.value === 'issue_failed' && cert.status !== 'failed') return false
    if (statusFilter.value === 'pending_catchup' && cert.targetSummary.pendingCatchup === 0) return false
    if (statusFilter.value === 'deploy_failed' && cert.targetSummary.failed === 0) return false
    if (statusFilter.value === 'attention' && !isManagedCertNeedsAttention(cert)) return false
    if (!q) return true
    return (
      cert.name.toLowerCase().includes(q) ||
      cert.domains.some((d) => d.toLowerCase().includes(q)) ||
      (cert.acmeAccountName ?? '').toLowerCase().includes(q) ||
      (cert.defaultDnsAccountName ?? '').toLowerCase().includes(q)
    )
  })
})

const certFilterTabs = computed(() => [
  { key: 'all' as const, label: '全部', count: certSummary.value.total, tone: 'neutral' as const },
  {
    key: 'attention' as const,
    label: '需关注',
    count: certSummary.value.attentionCount,
    tone:
      certSummary.value.issueFailed > 0 || certSummary.value.deployFailed > 0
        ? ('danger' as const)
        : certSummary.value.attentionCount > 0
          ? ('warn' as const)
          : ('neutral' as const),
  },
  {
    key: 'expiring' as const,
    label: '即将到期',
    count: certSummary.value.expiringSoon,
    tone: certSummary.value.expiringSoon > 0 ? ('warn' as const) : ('neutral' as const),
  },
  {
    key: 'issue_failed' as const,
    label: '签发失败',
    count: certSummary.value.issueFailed,
    tone: certSummary.value.issueFailed > 0 ? ('danger' as const) : ('neutral' as const),
  },
  {
    key: 'pending_catchup' as const,
    label: '待补发',
    count: certSummary.value.pendingCatchup,
    tone: certSummary.value.pendingCatchup > 0 ? ('warn' as const) : ('neutral' as const),
  },
  {
    key: 'deploy_failed' as const,
    label: '下发失败',
    count: certSummary.value.deployFailed,
    tone: certSummary.value.deployFailed > 0 ? ('danger' as const) : ('neutral' as const),
  },
  { key: 'issued' as const, label: '已签发', count: certSummary.value.issued, tone: 'neutral' as const },
  { key: 'pending' as const, label: '待签发', count: certSummary.value.pending, tone: 'neutral' as const },
])

function hasCnameDelegation(cert: ManagedCertificateDTO): boolean {
  return (
    cert.validationMode === 'cname_delegation' ||
    cert.validationRules.some((r) => r.mode === 'cname_delegation')
  )
}

function openCreateCertSheet(prefill: ManagedCertificateFormPrefill | null = null) {
  editingCert.value = null
  formPrefill.value = prefill
  formSheetOpen.value = true
}

function openEditCertSheet(cert: ManagedCertificateDTO) {
  if (focusId.value && !focusedCert.value) clearFocus()
  editingCert.value = cert
  formPrefill.value = null
  formSheetOpen.value = true
}

function openDetailCertSheet(
  cert: ManagedCertificateDTO,
  targetPrefill: CertificateDeployTargetPrefill | null = null,
) {
  if (focusId.value && focusId.value !== cert.id) clearFocus()
  if (justIssuedId.value === cert.id) justIssuedId.value = ''
  selectedCertId.value = cert.id
  activeTargetPrefill.value = targetPrefill
  detailSheetOpen.value = true
}

function handleCertSaved(saved: ManagedCertificateDTO) {
  formPrefill.value = null
  // Continue with issuance or target setup without issuing or deploying on save.
  if (formSheetOpen.value && managedCertificates.value.some((c) => c.id === saved.id)) {
    openDetailCertSheet(saved, pendingBindTarget.value)
  }
}

function handleCertDeleted(certId: string) {
  if (selectedCertId.value === certId) {
    selectedCertId.value = null
    handleDetailChange(false)
  }
}

function handleTargetPrefillConsumed() {
  activeTargetPrefill.value = null
  pendingBindTarget.value = null
}

function dismissPendingBindTarget() {
  pendingBindTarget.value = null
  activeTargetPrefill.value = null
}

function startCreateCertificate() {
  clearFocus()
  handleTabChange('managed')
  const bind = pendingBindTarget.value
  if (!bind) return openCreateCertSheet()
  const domain = (bind.sourceDomain ?? '').trim().toLowerCase()
  const matchedDom = domain
    ? opsStore.registeredDomains.value.find(
        (d) => domain === d.domain.toLowerCase() || domain.endsWith(`.${d.domain.toLowerCase()}`),
      )
    : undefined
  openCreateCertSheet({
    name: domain || undefined,
    domains: domain ? [domain] : [],
    registeredDomainId: matchedDom?.id,
    defaultDnsAccountId: matchedDom?.providerAccountId,
    sourceLabel: `主机站点「${bind.hostName || bind.hostId}」绑定引导`,
  })
}

function consumeCrossPageRouteIntent() {
  if (!isCertificatesEnabled.value) return

  const action = readRouteQueryString(route.query.action)
  const certId = readRouteQueryString(route.query.cert)

  if (certId) {
    activeTab.value = 'managed'
    const existing = managedCertificates.value.find((c) => c.id === certId)
    if (existing) {
      openDetailCertSheet(existing)
      pendingCertIdFromRoute.value = null
    } else {
      pendingCertIdFromRoute.value = certId
    }
    const nextQuery = { ...route.query }
    delete nextQuery.cert
    void router.replace({ query: nextQuery })
    return
  }

  if (action === 'create') {
    activeTab.value = 'managed'
    const rawDomain = readRouteQueryString(route.query.domain)
    const rawDomains = readRouteQueryString(route.query.domains)
    const includeWildcard =
      readRouteQueryString(route.query.wildcard) === '1' ||
      readRouteQueryString(route.query.wildcard).toLowerCase() === 'true'
    const domainList: string[] = []
    if (rawDomains) {
      for (const item of rawDomains.split(/[\s,;]+/)) {
        const clean = item.trim().toLowerCase()
        if (clean && !domainList.includes(clean)) domainList.push(clean)
      }
    }
    if (rawDomain) {
      const clean = rawDomain.toLowerCase()
      if (!domainList.includes(clean)) domainList.push(clean)
      if (includeWildcard && !clean.startsWith('*.') && !domainList.includes(`*.${clean}`)) {
        domainList.push(`*.${clean}`)
      }
    }
    const registeredDomainId = readRouteQueryString(route.query.registeredDomainId) || undefined
    const hostnameEndpointId = readRouteQueryString(route.query.hostnameEndpointId) || undefined
    const defaultDnsAccountId = readRouteQueryString(route.query.dnsAccountId) || undefined
    const customName =
      readRouteQueryString(route.query.name) ||
      (rawDomain && includeWildcard ? `${rawDomain} 通配符证书` : rawDomain || undefined)
    const source = readRouteQueryString(route.query.source)

    openCreateCertSheet({
      name: customName,
      domains: domainList,
      registeredDomainId,
      hostnameEndpointId,
      defaultDnsAccountId,
      sourceLabel: source === 'domains' ? '域名资产' : undefined,
    })

    const nextQuery = { ...route.query }
    delete nextQuery.action
    delete nextQuery.domain
    delete nextQuery.domains
    delete nextQuery.wildcard
    delete nextQuery.registeredDomainId
    delete nextQuery.hostnameEndpointId
    delete nextQuery.dnsAccountId
    delete nextQuery.name
    delete nextQuery.source
    void router.replace({ query: nextQuery })
    return
  }

  if (action === 'bind_target') {
    activeTab.value = 'managed'
    const rawType = readRouteQueryString(route.query.targetType)
    const targetType: CertDeployTargetType =
      rawType === 'one_panel_site' || rawType === 'bt_panel_site' ? rawType : 'managed_host_file'
    const hostId = readRouteQueryString(route.query.hostId)
    const hostName = opsStore.serverById(hostId)?.name || readRouteQueryString(route.query.hostName) || hostId
    const sourceDomain =
      readRouteQueryString(route.query.domain) ||
      readRouteQueryString(route.query.websiteName) ||
      readRouteQueryString(route.query.siteName) ||
      undefined

    const sslCertificatePath =
      readRouteQueryString(route.query.sslCertificatePath) ||
      readRouteQueryString(route.query.certPath) ||
      undefined
    const sslCertificateKeyPath =
      readRouteQueryString(route.query.sslCertificateKeyPath) ||
      readRouteQueryString(route.query.keyPath) ||
      undefined
    const siteName = readRouteQueryString(route.query.siteName) || undefined
    const websiteId = readRoutePositiveInt(route.query.websiteId)
    const sslId = readRoutePositiveInt(route.query.sslId)
    const websiteName = readRouteQueryString(route.query.websiteName) || undefined
    const btSiteId = readRoutePositiveInt(route.query.siteId)
    const btProjectType = readRouteQueryString(route.query.projectType) || undefined
    const rawBtSiteType = readRouteQueryString(route.query.siteType).toLowerCase()
    const btSiteType: BtSiteType =
      rawBtSiteType === 'docker' || (btProjectType ?? '').toLowerCase().includes('docker')
        ? 'docker'
        : 'classic'

    let suggestedName = ''
    if (targetType === 'managed_host_file') {
      suggestedName = siteName ? `${hostName} · ${siteName}` : `${hostName} · Nginx`
    } else if (targetType === 'one_panel_site') {
      suggestedName = `${hostName} · 1Panel ${websiteName || (sslId ? `SSL #${sslId}` : websiteId ? `站点 #${websiteId}` : '网站')}`
    } else {
      suggestedName = `${hostName} · 宝塔 ${siteName || '站点'}`
    }

    pendingBindTarget.value = {
      hostId,
      hostName,
      targetType,
      suggestedName,
      sourceDomain,
      certPath: sslCertificatePath,
      keyPath: sslCertificateKeyPath,
      sourceNginxSiteName: targetType === 'managed_host_file' ? siteName : undefined,
      reloadAction: targetType === 'managed_host_file' ? 'nginx_reload' : undefined,
      onePanelDeployMode: sslId ? 'ssl_id' : 'website_id',
      websiteId,
      websiteName,
      sslId,
      btSiteName: targetType === 'bt_panel_site' ? siteName : undefined,
      btSiteType,
      btSiteId,
      btProjectType,
    }

    const nextQuery = { ...route.query }
    delete nextQuery.action
    delete nextQuery.targetType
    delete nextQuery.hostId
    delete nextQuery.hostName
    delete nextQuery.domain
    delete nextQuery.siteName
    delete nextQuery.sslCertificatePath
    delete nextQuery.sslCertificateKeyPath
    delete nextQuery.certPath
    delete nextQuery.keyPath
    delete nextQuery.websiteId
    delete nextQuery.websiteName
    delete nextQuery.sslId
    delete nextQuery.siteType
    delete nextQuery.siteId
    delete nextQuery.projectType
    void router.replace({ query: nextQuery })
  }
}

function diagnoseIssue(cert: ManagedCertificateDTO) {
  if (!isCertificatesEnabled.value || cert.status !== 'failed' || opsStore.pendingAction.value) return
  // Only use generated identifiers, known CA labels, numbers and flags. Never
  // interpolate names, account data, error output, logs or the incoming URL.
  const id = /^cert-(?:[a-f0-9]{16}|demo-[a-z0-9-]{1,64})$/.test(cert.id) ? cert.id : ''
  const ca = CA_PROVIDER_LIST.find((provider) => provider === cert.acmeCaProvider)
  const scope = {
    type: 'global' as const,
    label: '自动证书',
    sublabel: '签发失败排查',
    routePath: `/certificates?tab=managed${id ? `&focus=${id}` : ''}`,
  }
  const prompt = [
    `请帮我排查托管证书${id ? `（ID：${id}）` : ''}的${cert.hasCertificate ? '续期或重签' : '首次签发'}失败。`,
    `CA：${ca ? ACME_CA_META[ca].shortLabel : '未知'}；DNS-01：${hasCnameDelegation(cert) ? '含 CNAME 委派' : '直连'}；${cert.domains.length} 个域名${cert.domains.some((d) => d.startsWith('*.')) ? '（含通配符）' : ''}。`,
    `连续失败 ${Number(cert.consecutiveFailures)} 次；${cert.autoRenew ? '已启用自动续期' : '手动续期'}${cert.daysLeft === null ? '' : `；当前证书剩余 ${Number(cert.daysLeft)} 天`}。`,
    '仅依据以上信息，按优先级给出 DNS 授权、TXT 传播、CA 限额与安全重试的只读检查步骤。不要调用工具、执行变更或索取凭据、私钥和原始日志。',
  ].join('\n')
  void claudeStore.openDraftWithScope(scope, prompt)
}

function isIssuing(cert: ManagedCertificateDTO) {
  return cert.status === 'issuing' || certStore.isIssuingCert(cert.id)
}

async function handleQuickIssue(cert: ManagedCertificateDTO) {
  if (isIssuing(cert)) return
  const onIssued = (result: ManagedCertificateMutationResponse) => {
    if (result.ok) justIssuedId.value = cert.id
  }
  const sanSet = new Set(cert.certSans.map((s) => s.toLowerCase()))
  const domainsCovered =
    cert.hasCertificate &&
    cert.certSans.length > 0 &&
    cert.domains.every((d) => sanSet.has(d.toLowerCase()))
  if (
    domainsCovered &&
    cert.status === 'issued' &&
    cert.daysLeft !== null &&
    cert.daysLeft > cert.renewBeforeDays
  ) {
    certStore.requestForceReissueCertificate(cert, onIssued)
    return
  }
  try {
    onIssued(await certStore.issueCertificate(cert))
  } catch {
    // feedback handled by store
  }
}

// One-click quick default Let's Encrypt form
const quickEmail = ref('')
const quickSaving = ref(false)
const quickError = ref<string | null>(null)

// Full Multi-ACME Account form
const acmeFormMode = ref<'create' | 'edit' | null>(null)
const editingAcme = ref<ACMEAccountDTO | null>(null)
const acmeProvider = ref<ACMECAProvider>('letsencrypt')
const acmeName = ref('')
const acmeEmail = ref('')
const acmeDirectoryUrl = ref(ACME_CA_META.letsencrypt.directoryUrl)
const acmeEabKid = ref('')
const acmeEabHmacKey = ref('')
const acmeIsDefault = ref(false)
const acmeFormSaving = ref(false)
const acmeFormError = ref<string | null>(null)
const refreshingAll = ref(false)

const CA_PROVIDER_LIST: ACMECAProvider[] = [
  'letsencrypt',
  'letsencrypt_staging',
  'zerossl',
  'google',
  'custom',
]

const currentCaMeta = computed(() => ACME_CA_META[acmeProvider.value])
const showEabFields = computed(
  () =>
    acmeProvider.value === 'zerossl' ||
    acmeProvider.value === 'google' ||
    acmeProvider.value === 'custom',
)

function isValidHttpsUrl(raw: string): boolean {
  try {
    const parsed = new URL(raw.trim())
    return parsed.protocol === 'https:' && Boolean(parsed.hostname) && !parsed.username && !parsed.password
  } catch {
    return false
  }
}

function isValidEmail(raw: string): boolean {
  const v = raw.trim()
  if (!v || v.length > 254 || /\s/.test(v)) return false
  const parts = v.split('@')
  if (parts.length !== 2 || !parts[0] || !parts[1]) return false
  return parts[1].includes('.') && !parts[1].startsWith('.') && !parts[1].endsWith('.')
}

function closeAcmeForm() {
  acmeFormMode.value = null
  editingAcme.value = null
  acmeFormError.value = null
}

function openCreateAcmeForm(provider: ACMECAProvider = 'letsencrypt') {
  acmeFormMode.value = 'create'
  editingAcme.value = null
  acmeProvider.value = provider
  acmeName.value = ''
  acmeEmail.value = ''
  acmeDirectoryUrl.value = ACME_CA_META[provider].directoryUrl
  acmeEabKid.value = ''
  acmeEabHmacKey.value = ''
  acmeIsDefault.value = acmeAccounts.value.length === 0
  acmeFormError.value = null
}

function openEditAcmeForm(acct: ACMEAccountDTO) {
  acmeFormMode.value = 'edit'
  editingAcme.value = acct
  acmeProvider.value = acct.caProvider
  acmeName.value = acct.name
  acmeEmail.value = acct.email
  acmeDirectoryUrl.value = acct.directoryUrl
  acmeEabKid.value = acct.eabKid ?? ''
  acmeEabHmacKey.value = ''
  acmeIsDefault.value = acct.isDefault
  acmeFormError.value = null
}

function selectAcmeProvider(provider: ACMECAProvider) {
  acmeProvider.value = provider
  acmeDirectoryUrl.value = ACME_CA_META[provider].directoryUrl
  acmeFormError.value = null
}

async function handleQuickCreateLetsEncrypt() {
  quickError.value = null
  const email = quickEmail.value.trim()
  if (!isValidEmail(email)) {
    quickError.value = '请输入有效的联系邮箱（例如 ops@example.com）。'
    return
  }
  quickSaving.value = true
  try {
    await certStore.createAcmeAccount({
      caProvider: 'letsencrypt',
      email,
      isDefault: true,
    })
    quickEmail.value = ''
    closeAcmeForm()
  } catch (err) {
    quickError.value = err instanceof Error ? err.message : "创建默认 Let's Encrypt 账户失败"
  } finally {
    quickSaving.value = false
  }
}

async function handleSaveAcmeAccount() {
  acmeFormError.value = null
  const email = acmeEmail.value.trim()
  if (!isValidEmail(email)) {
    acmeFormError.value = '请填写有效的联系邮箱。'
    return
  }

  const isCreate = acmeFormMode.value !== 'edit' || !editingAcme.value
  const dirUrl =
    acmeProvider.value === 'custom'
      ? acmeDirectoryUrl.value.trim()
      : ACME_CA_META[acmeProvider.value].directoryUrl

  if (!isValidHttpsUrl(dirUrl)) {
    acmeFormError.value = 'ACME Directory URL 必须是合法的 https:// 地址（不允许明文 http:// 或内嵌凭据）。'
    return
  }

  const kid = acmeEabKid.value.trim()
  const hmac = acmeEabHmacKey.value.trim()
  const requiresEab = currentCaMeta.value.requiresEab
  const hadEab = Boolean(editingAcme.value?.eabKid || editingAcme.value?.hasEabHmacKey)
  const shouldClearEab = !isCreate && acmeProvider.value === 'custom' && hadEab && !kid && !hmac

  if (requiresEab) {
    if (isCreate && (!kid || !hmac)) {
      acmeFormError.value = `${currentCaMeta.value.shortLabel} 必须完整填写 EAB KID 与 EAB HMAC 密钥。`
      return
    }
    if (!isCreate && !kid) {
      acmeFormError.value = `${currentCaMeta.value.shortLabel} 必须保留有效的 EAB KID。`
      return
    }
  } else if (acmeProvider.value === 'custom') {
    const hadHmac = Boolean(editingAcme.value?.hasEabHmacKey)
    if (isCreate && Boolean(kid) !== Boolean(hmac)) {
      acmeFormError.value = '自定义 CA 如需 EAB 认证，请同时填写 EAB KID 与 EAB HMAC 密钥。'
      return
    }
    if (!isCreate && kid && !hmac && !hadHmac) {
      acmeFormError.value = '填写 EAB KID 时请同时提供 EAB HMAC 密钥。'
      return
    }
    if (!isCreate && !kid && hmac) {
      acmeFormError.value = '填写 EAB HMAC 密钥时请同时提供 EAB KID。'
      return
    }
  }

  acmeFormSaving.value = true
  try {
    const payload = {
      name: acmeName.value.trim() || undefined,
      caProvider: acmeProvider.value,
      directoryUrl: dirUrl,
      email,
      ...(shouldClearEab ? { clearEab: true } : {}),
      ...(!shouldClearEab && showEabFields.value && kid ? { eabKid: kid } : {}),
      ...(!shouldClearEab && showEabFields.value && hmac ? { eabHmacKey: hmac } : {}),
      isDefault: acmeIsDefault.value,
    }
    if (isCreate) {
      await certStore.createAcmeAccount(payload)
    } else {
      await certStore.updateAcmeAccount(editingAcme.value!.id, payload)
    }
    closeAcmeForm()
  } catch (err) {
    acmeFormError.value = err instanceof Error ? err.message : '保存 ACME 账户失败'
  } finally {
    acmeFormSaving.value = false
  }
}

async function handleSetDefaultAcme(acct: ACMEAccountDTO) {
  if (acct.isDefault) return
  try {
    await certStore.updateAcmeAccount(acct.id, {
      email: acct.email,
      isDefault: true,
    })
  } catch (err) {
    opsStore.setFeedback('error', err instanceof Error ? err.message : '设置默认 ACME 账户失败')
  }
}

function handleDeleteAcme(acct: ACMEAccountDTO) {
  certStore.requestDeleteAcmeAccount(acct, () => {
    if (editingAcme.value?.id === acct.id) {
      closeAcmeForm()
    }
  })
}

function acmeStatusMeta(status: string): { label: string; variant: 'ok' | 'secondary' | 'danger' } {
  if (status === 'registered') return { label: '已注册', variant: 'ok' }
  if (status === 'error') return { label: '异常', variant: 'danger' }
  return { label: '就绪', variant: 'secondary' }
}

async function refreshWorkspace() {
  if (!isCertificatesEnabled.value || refreshingAll.value) return
  refreshingAll.value = true
  try {
    await Promise.allSettled([
      certStore.refreshCertificates(),
      certStore.refreshAcmeAccounts(),
      opsStore.refreshDnsAccounts(),
    ])
  } finally {
    refreshingAll.value = false
  }
}

function goToPlugins() {
  void router.push('/plugins')
}

onMounted(() => {
  if (isCertificatesEnabled.value) {
    void refreshWorkspace()
    consumeCrossPageRouteIntent()
  }
})

watch(isCertificatesEnabled, (enabled) => {
  if (enabled) {
    void refreshWorkspace()
    consumeCrossPageRouteIntent()
  }
})

watch(
  () => route.query,
  () => {
    consumeCrossPageRouteIntent()
  },
)

watch(managedCertificates, (certs) => {
  if (!pendingCertIdFromRoute.value) return
  const found = certs.find((c) => c.id === pendingCertIdFromRoute.value)
  if (found) {
    openDetailCertSheet(found)
    pendingCertIdFromRoute.value = null
  }
})
</script>

<template>
  <div class="cert-workspace mx-auto flex w-full min-w-0 max-w-[1440px] flex-col gap-3 text-[13px]">
    <!-- 插件停用状态 -->
    <template v-if="!isCertificatesEnabled">
      <header class="flex items-center gap-2 border-b border-border pb-3">
        <ShieldCheck class="h-4 w-4 text-ink-muted" />
        <h1 class="font-hand text-[18px] font-semibold tracking-tight text-ink">自动证书</h1>
        <InkBadge status="muted" label="已停用" size="xs" />
      </header>

      <div class="mx-auto mt-6 w-full max-w-lg">
        <InkCard seed="certificates-plugin-disabled" status="muted" density="crisp" padding="md">
          <div class="flex flex-col gap-3">
            <div class="flex items-start gap-3">
              <div class="flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-border bg-muted/50 text-ink-muted">
                <PlugZap class="h-4 w-4" />
              </div>
              <div class="min-w-0">
                <h2 class="text-sm font-semibold text-ink">自动证书已停用</h2>
                <p class="mt-1 text-[13px] text-ink-muted">
                  停用后顶层入口隐藏、全部证书接口拒绝访问且后台自动续期暂停；已保存的托管证书、ACME 账户、共享 DNS 账号与目标主机证书文件全部保留。
                </p>
              </div>
            </div>
            <div class="flex justify-end border-t border-border pt-2.5">
              <Button variant="default" size="xs" @click="goToPlugins">
                <span>前往插件与设置启用</span>
                <ArrowUpRight class="h-3.5 w-3.5" />
              </Button>
            </div>
          </div>
        </InkCard>
      </div>
    </template>

    <!-- 正常工作区 -->
    <template v-else>
      <header class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-2">
          <ShieldCheck :size="18" class="text-ink-muted" />
          <h1 class="font-hand text-[19px] font-semibold tracking-tight text-ink">自动证书</h1>
          <Badge v-if="!isDomainsEnabled" variant="outline" title="域名资产已停用">独立模式</Badge>
        </div>
        <div class="flex items-center gap-2">
          <Button
            class="control w-[36px] px-0"
            :disabled="refreshingAll"
            title="刷新证书与账号"
            aria-label="刷新证书与账号"
            @click="refreshWorkspace"
          >
            <RefreshCw :size="15" :class="{ 'animate-spin': refreshingAll }" />
          </Button>
          <Button variant="default" class="control" :disabled="!canCreate" @click="startCreateCertificate">
            <Plus :size="16" />
            {{ pendingBindTarget ? '按站点新建证书' : '新建托管证书' }}
          </Button>
        </div>
      </header>

      <!-- 主工作区页签 -->
      <Tabs :model-value="activeTab" @update:model-value="handleTabChange">
        <TabsList class="cert-tabs max-w-full overflow-x-auto">
          <TabsTrigger value="managed">
            托管证书 <span class="tab-count">{{ certSummary.total }}</span>
          </TabsTrigger>
          <TabsTrigger value="acme">
            ACME 账户 <span class="tab-count">{{ acmeAccounts.length }}</span>
          </TabsTrigger>
          <TabsTrigger value="dns">
            共享 DNS 账号 <span class="tab-count">{{ dnsAccounts.length }}</span>
          </TabsTrigger>
        </TabsList>

        <!-- ==================== Tab 1: 托管证书生命周期 ==================== -->
        <TabsContent value="managed" class="mt-3 space-y-3">
          <!-- 主机站点快捷绑定部署目标引导卡 -->
          <InkCard
            v-if="pendingBindTarget"
            seed="cert-quick-bind-guide"
            density="crisp"
            padding="sm"
            status="ok"
          >
            <div class="space-y-2.5 text-[13px]">
              <div class="flex flex-wrap items-start justify-between gap-2">
                <div class="min-w-0 space-y-1">
                  <div class="flex flex-wrap items-center gap-1.5">
                    <Sparkles class="h-3.5 w-3.5 shrink-0 text-marker" />
                    <span class="font-semibold text-ink">快捷绑定证书部署目标</span>
                    <Badge variant="default" size="xs">
                      {{ getDeployTargetTypeShortLabel(pendingBindTarget.targetType) }}
                    </Badge>
                    <Badge variant="outline" size="xs" mono>
                      {{ pendingBindTarget.hostName || pendingBindTarget.hostId }}
                    </Badge>
                  </div>
                  <div class="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[13px] text-ink-2">
                    <span v-if="pendingBindTarget.sourceDomain" class="font-mono-num">
                      站点域名：<strong class="text-ink">{{ pendingBindTarget.sourceDomain }}</strong>
                    </span>
                    <template v-if="pendingBindTarget.targetType === 'managed_host_file'">
                      <span v-if="pendingBindTarget.certPath" class="font-mono-num">
                        fullchain：{{ pendingBindTarget.certPath }}
                      </span>
                      <span v-if="pendingBindTarget.keyPath" class="font-mono-num">
                        privkey：{{ pendingBindTarget.keyPath }}
                      </span>
                    </template>
                    <template v-else-if="pendingBindTarget.targetType === 'one_panel_site'">
                      <span v-if="pendingBindTarget.sslId" class="font-mono-num">
                        1Panel 证书 ID：#{{ pendingBindTarget.sslId }}
                      </span>
                      <span v-if="pendingBindTarget.websiteId" class="font-mono-num">
                        1Panel 网站 ID：#{{ pendingBindTarget.websiteId }}
                      </span>
                    </template>
                    <template v-else-if="pendingBindTarget.targetType === 'bt_panel_site'">
                      <span v-if="pendingBindTarget.btSiteName" class="font-mono-num">
                        宝塔站点：{{ pendingBindTarget.btSiteName }}（{{ getBtSiteTypeLabel(pendingBindTarget.btSiteType) }}）
                      </span>
                    </template>
                  </div>
                </div>

                <div class="flex shrink-0 items-center gap-1.5">
                  <button
                    type="button"
                    class="inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded text-ink-muted hover:bg-muted hover:text-ink"
                    aria-label="关闭快捷绑定引导"
                    @click="dismissPendingBindTarget"
                  >
                    <X class="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>

              <div v-if="bindCandidateCerts.length > 0" class="flex flex-wrap items-center gap-1.5 border-t border-border/70 pt-2">
                <span class="text-[13px] text-ink-muted">选择要绑定的托管证书：</span>
                <Button
                  v-for="item in bindCandidateCerts.slice(0, 6)"
                  :key="`bind-cand-${item.cert.id}`"
                  size="xs"
                  :variant="item.domainMatched ? 'default' : 'outline'"
                  class="min-w-0 max-w-full px-2"
                  @click="openDetailCertSheet(item.cert, pendingBindTarget)"
                >
                  <ShieldCheck class="h-3 w-3" />
                  <span class="truncate">{{ item.cert.name }}</span>
                  <span v-if="item.domainMatched" class="opacity-85">· 域名匹配</span>
                </Button>
              </div>
              <p v-else class="border-t border-border/70 pt-2 text-[13px] text-ink-muted">
                使用上方「按站点新建证书」，保存后可继续配置这个部署目标。
              </p>
            </div>
          </InkCard>

          <div
            v-if="!loadingAccounts && !canCreate"
            class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-muted/30 px-3 py-2"
          >
            <p class="flex items-center gap-2 text-ink-2">
              <KeyRound :size="15" class="shrink-0 text-ink-muted" />
              新建前需配置 ACME 账户用于签发，并接入共享 DNS 账号用于域名验证。
            </p>
            <div class="flex flex-wrap gap-2">
              <Button v-if="!acmeAccounts.length" @click="handleTabChange('acme')">配置 ACME 账户</Button>
              <Button v-if="!dnsAccounts.length" @click="handleTabChange('dns')">接入 DNS 账号</Button>
            </div>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <div class="cert-search relative">
              <Search :size="15" class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-muted" />
              <Input
                v-model="searchQuery"
                type="search"
                class="control pl-[34px]"
                placeholder="搜索证书、域名或账号"
                aria-label="搜索证书、域名或账号"
              />
            </div>
            <div role="group" aria-label="证书状态与告警筛选" class="cert-filters flex flex-wrap gap-1">
              <button
                v-for="tab in certFilterTabs"
                :key="tab.key"
                type="button"
                :aria-pressed="statusFilter === tab.key"
                :data-tone="tab.tone"
                class="inline-flex items-center justify-center gap-1 rounded-md border px-2 font-medium"
                @click="toggleSummaryFilter(tab.key)"
              >
                <Clock v-if="tab.key === 'expiring' && tab.count" :size="14" />
                <AlertTriangle v-else-if="tab.tone !== 'neutral'" :size="14" />
                {{ tab.label }}
                <span v-if="tab.count || tab.key === 'all'" class="tabular-nums">
                  {{ tab.count }}{{ tab.key === 'pending_catchup' || tab.key === 'deploy_failed' ? ' 目标' : '' }}
                </span>
              </button>
            </div>
          </div>
          <div v-if="searchQuery.trim() || statusFilter !== 'all'" class="flex flex-wrap items-center gap-2 text-ink-muted">
            <span role="status">显示 {{ filteredCertificates.length }} / {{ managedCertificates.length }} 张证书</span>
            <Button variant="ghost" @click="clearFilters"><X :size="14" />清空筛选</Button>
          </div>

          <div v-if="justIssued" role="status" class="flex flex-wrap items-center gap-2 rounded-md border border-border bg-muted/30 px-3 py-2">
            <ShieldCheck :size="16" class="text-status-ok" />
            <p class="min-w-0 flex-[1_1_220px] text-ink-2">
              「{{ justIssued.name }}」签发成功。{{ justIssued.targetSummary.enabled ? '手动签发不自动下发，请确认部署目标。' : '可在详情中添加部署目标或导出证书。' }}
            </p>
            <Button @click="openDetailCertSheet(justIssued)">查看详情 / 下发</Button>
            <Button variant="ghost" aria-label="关闭签发提示" @click="justIssuedId = ''"><X :size="15" /></Button>
          </div>

          <div v-if="certStore.certificatesLoadError.value" role="alert" class="flex items-center gap-2 rounded-md bg-status-danger-bg px-3 py-2 text-status-danger">
            <AlertTriangle :size="16" class="shrink-0" />
            {{ certStore.certificatesLoadError.value }}
          </div>
          <div
            v-else-if="focusId && !focusedCert && !certStore.isLoadingCertificates.value && !refreshingAll"
            class="flex items-center justify-between gap-2 rounded-md bg-status-warn-bg px-3 py-2 text-status-warn"
            role="status"
          >
            未找到指定的托管证书，请刷新列表或检查链接。
            <Button variant="ghost" aria-label="关闭证书定位提示" @click="clearFocus"><X :size="16" /></Button>
          </div>

          <div v-if="certStore.isLoadingCertificates.value && !managedCertificates.length" role="status" class="flex items-center gap-2 py-8 text-ink-muted">
            <RefreshCw :size="15" class="animate-spin" /> 正在加载托管证书…
          </div>
          <InkCard
            v-else-if="!filteredCertificates.length && !certStore.certificatesLoadError.value"
            seed="certificates-empty"
            density="crisp"
            padding="md"
          >
            <div class="flex flex-col items-center gap-2 py-6 text-center">
              <ShieldCheck :size="24" class="text-ink-muted" />
              <p class="text-[14px] font-medium text-ink">
                {{ !managedCertificates.length ? '还没有托管证书' : '没有符合当前筛选条件的托管证书' }}
              </p>
              <p v-if="!managedCertificates.length" class="max-w-md text-ink-muted">
                {{ canCreate ? '从上方新建证书，填写域名并选择 DNS 验证方式。' : '请先完成上方的账号配置。' }}
                签发后可按需下发到主机文件、1Panel 或宝塔站点。
              </p>
            </div>
          </InkCard>

          <InkCard v-else-if="filteredCertificates.length" seed="managed-certificates" padding="none" density="crisp">
            <div class="cert-grid cert-head rounded-t-lg bg-muted/40 text-ink-muted" aria-hidden="true">
              <span>证书 / 覆盖域名</span>
              <span>签发机构 / 算法</span>
              <span>签发状态 / 有效期</span>
              <span>部署目标</span>
              <span class="text-right">操作</span>
            </div>
            <ul aria-label="托管证书列表" class="divide-y divide-border">
              <li
                v-for="cert in filteredCertificates"
                :key="cert.id"
                :data-focus-id="cert.id"
                class="cert-grid cert-row text-ink"
                :class="{ 'bg-muted/50': selectedCertId === cert.id && detailSheetOpen }"
              >
                <button
                  type="button"
                  class="cert-name min-w-0 cursor-pointer text-left"
                  :title="`${cert.name} · ${cert.domains.join('、')}`"
                  @click="openDetailCertSheet(cert)"
                >
                  <span class="block truncate text-[14px] font-semibold hover:underline">{{ cert.name }}</span>
                  <span class="flex items-center gap-1 text-ink-muted">
                    <span class="truncate">{{ cert.domains.slice(0, 2).join('、') }}</span>
                    <span v-if="cert.domains.length > 2" class="shrink-0">+{{ cert.domains.length - 2 }}</span>
                  </span>
                </button>
                <div class="cert-ca">
                  <span :title="cert.acmeAccountName">{{ getAcmeCaShortLabel(cert.acmeCaProvider) }}</span>
                  <span class="text-ink-muted">{{ getCertKeyAlgoLabel(cert.keyAlgorithm) }}</span>
                  <span v-if="hasCnameDelegation(cert)" class="inline-flex items-center gap-1 text-ink-2"><Link2 :size="13" />CNAME 委派</span>
                </div>
                <div class="space-y-0.5">
                  <div class="flex flex-wrap items-center gap-1.5">
                    <Badge :variant="getCertStatusMeta(cert.status).variant" class="text-[13px]">
                      {{ getCertStatusMeta(cert.status).label }}
                    </Badge>
                    <span
                      v-if="cert.daysLeft !== null"
                      class="tabular-nums"
                      :title="`到期时间：${formatTimeShort(cert.certNotAfter)}`"
                      :class="cert.daysLeft < 0 ? 'font-medium text-status-danger' : isManagedCertExpiringSoon(cert) ? 'font-medium text-status-warn' : ''"
                    >
                      {{ cert.daysLeft < 0 ? `已过期 ${-cert.daysLeft} 天` : cert.daysLeft === 0 ? '不足 1 天' : `剩余 ${cert.daysLeft} 天` }}
                    </span>
                  </div>
                  <p class="text-ink-muted">{{ cert.autoRenew ? `提前 ${cert.renewBeforeDays} 天自动续期` : '手动续期' }}</p>
                  <p v-if="cert.status === 'failed' && cert.nextRetryAt && cert.autoRenew" class="text-[12px] text-status-warn">
                    {{ formatTimeShort(cert.nextRetryAt) }} 后可重试
                  </p>
                </div>
                <div class="space-y-0.5 tabular-nums">
                  <p v-if="!cert.targetSummary.total" class="text-ink-muted">仅托管</p>
                  <p v-else-if="!cert.targetSummary.enabled" class="text-ink-muted">目标均已停用</p>
                  <p v-else>已同步 {{ cert.targetSummary.synced }} / {{ cert.targetSummary.enabled }}</p>
                  <div class="flex flex-wrap gap-x-2 font-medium">
                    <span v-if="cert.targetSummary.failed" class="text-status-danger">下发失败 {{ cert.targetSummary.failed }}</span>
                    <span v-if="cert.targetSummary.pendingCatchup" class="text-status-warn">待补发 {{ cert.targetSummary.pendingCatchup }}</span>
                    <span v-if="certDriftCountMap[cert.id]" class="text-status-warn">观测漂移 {{ certDriftCountMap[cert.id] }}</span>
                  </div>
                </div>
                <div class="cert-actions flex flex-wrap items-center justify-end gap-1">
                  <Button v-if="pendingBindTarget" variant="default" @click="openDetailCertSheet(cert, pendingBindTarget)">
                    <Link2 :size="14" />绑定到此证书
                  </Button>
                  <Button
                    v-if="cert.status === 'failed'"
                    variant="ghost"
                    title="填入脱敏的排查草稿，不会自动发送"
                    :disabled="isIssuing(cert) || claudeStore.isResponding.value || claudeStore.preparingDraft.value"
                    @click="diagnoseIssue(cert)"
                  >
                    <Sparkles :size="14" />AI 排查
                  </Button>
                  <Button
                    variant="ghost"
                    :disabled="isIssuing(cert)"
                    title="手动签发后，仍需在详情中确认下发"
                    @click="handleQuickIssue(cert)"
                  >
                    <RefreshCw v-if="isIssuing(cert)" :size="14" class="animate-spin" />
                    <RotateCcw v-else-if="cert.hasCertificate" :size="14" />
                    <Play v-else :size="14" />
                    {{
                      isIssuing(cert) ? '签发中…'
                        : cert.status === 'failed' ? '重试签发'
                          : cert.status === 'renew_due' ? '续期'
                            : cert.hasCertificate ? '重签' : '签发'
                    }}
                  </Button>
                  <Button @click="openDetailCertSheet(cert)">详情 / 下发</Button>
                  <Button variant="ghost" :aria-label="`编辑证书 ${cert.name}`" title="编辑证书" @click="openEditCertSheet(cert)">
                    <Pencil :size="15" /><span class="action-label">编辑</span>
                  </Button>
                  <Button
                    variant="ghost"
                    class="hover:bg-status-danger-bg hover:text-status-danger"
                    :disabled="isIssuing(cert)"
                    :aria-label="`删除证书 ${cert.name}`"
                    title="删除证书"
                    @click="certStore.requestDeleteCertificate(cert, () => handleCertDeleted(cert.id))"
                  >
                    <Trash2 :size="15" /><span class="action-label">删除</span>
                  </Button>
                </div>
              </li>
            </ul>
          </InkCard>
        </TabsContent>

        <!-- ==================== Tab 2: 多 ACME 账户管理 ==================== -->
        <TabsContent value="acme" class="mt-3 space-y-3">
          <!-- 首次使用快捷体验：填邮箱一键创建默认 Let's Encrypt 账户 -->
          <InkCard
            v-if="!certStore.isLoadingAcmeAccounts.value && !certStore.acmeLoadError.value && acmeAccounts.length === 0 && !acmeFormMode"
            seed="cert-quick-le-onboarding"
            density="crisp"
            padding="md"
            status="ok"
          >
            <form
              class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between"
              @submit.prevent="handleQuickCreateLetsEncrypt"
            >
              <div class="flex min-w-0 items-start gap-2.5">
                <div class="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-[var(--ll-ok-border)] bg-status-ok-bg text-status-ok">
                  <Sparkles class="h-4 w-4" />
                </div>
                <div class="min-w-0 space-y-0.5">
                  <h2 class="text-[13.5px] font-semibold text-ink">
                    用联系邮箱创建默认 Let's Encrypt 账户
                  </h2>
                  <p class="text-[13px] text-ink-muted">
                    账户私钥由控制面生成并加密保存，不会回显。其他 CA 请使用「添加 ACME 账户」。
                  </p>
                  <p v-if="quickError" class="text-[13px] text-status-danger">{{ quickError }}</p>
                </div>
              </div>

              <div class="flex flex-wrap items-center gap-2 lg:shrink-0">
                <Input
                  v-model="quickEmail"
                  type="email"
                  size="sm"
                  class="w-full sm:w-64"
                  aria-label="Let's Encrypt 联系邮箱"
                  placeholder="输入通知邮箱，如 ops@example.com"
                />
                <Button type="submit" size="xs" variant="default" :disabled="quickSaving">
                  <RefreshCw v-if="quickSaving" class="h-3 w-3 animate-spin" />
                  <Sparkles v-else class="h-3 w-3" />
                  <span>{{ quickSaving ? '创建中…' : "一键创建 Let's Encrypt" }}</span>
                </Button>
              </div>
            </form>
          </InkCard>

          <div class="flex items-center gap-2 rounded-md border border-border bg-muted/35 px-3 py-2 text-[13px] text-ink-2">
            <Lock class="h-3.5 w-3.5 shrink-0 text-ink-muted" />
            <span>
              支持 Let's Encrypt、ZeroSSL、Google Trust Services 和自定义 CA。账户私钥与 EAB 密钥加密保存，仅显示掩码。
            </span>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-medium text-ink">签发账户</span>
            <Button
              size="xs"
              variant="default"
              @click="acmeFormMode === 'create' ? closeAcmeForm() : openCreateAcmeForm('letsencrypt')"
            >
              <X v-if="acmeFormMode === 'create'" class="h-3 w-3" />
              <Plus v-else class="h-3 w-3" />
              <span>{{ acmeFormMode === 'create' ? '收起表单' : '添加 ACME 账户' }}</span>
            </Button>
          </div>

          <div
            v-if="certStore.acmeLoadError.value"
            class="flex items-start gap-2 rounded-md border border-[var(--ll-danger-border)] bg-status-danger-bg px-3 py-2 text-[13px] text-status-danger"
          >
            <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" />
            <span>{{ certStore.acmeLoadError.value }}</span>
          </div>

          <!-- Add / Edit ACME Account Form -->
          <form
            v-if="acmeFormMode !== null"
            class="space-y-3 rounded-lg border border-[var(--ll-marker-border)] bg-card p-4 text-[13px] shadow-[var(--ll-shadow-sm)]"
            @submit.prevent="handleSaveAcmeAccount"
          >
            <div class="flex items-center justify-between gap-2">
              <span class="min-w-0 text-[13px] font-semibold text-ink">
                {{ acmeFormMode === 'edit' ? `编辑 ACME 账户 · ${editingAcme?.name}` : '添加 ACME 账户' }}
              </span>
              <button
                type="button"
                class="inline-flex h-5 w-5 cursor-pointer items-center justify-center rounded text-ink-muted hover:bg-muted hover:text-ink"
                aria-label="关闭 ACME 表单"
                @click="closeAcmeForm"
              >
                <X class="h-3.5 w-3.5" />
              </button>
            </div>

            <!-- CA Provider selector -->
            <div class="space-y-1.5">
              <span class="font-medium text-ink-muted">证书颁发机构（CA）</span>
              <div
                role="group"
                aria-label="选择 ACME CA"
                class="grid grid-cols-2 gap-1.5 rounded-[6px] border border-border bg-muted p-1 sm:grid-cols-5"
              >
                <button
                  v-for="ca in CA_PROVIDER_LIST"
                  :key="ca"
                  type="button"
                  :disabled="acmeFormMode === 'edit'"
                  :aria-pressed="acmeProvider === ca"
                  class="flex min-h-[32px] cursor-pointer items-center justify-center rounded-[4px] px-2 text-[13px] font-medium transition-all disabled:cursor-not-allowed disabled:opacity-65"
                  :class="
                    acmeProvider === ca
                      ? 'bg-card text-ink shadow-[var(--ll-shadow-sm)]'
                      : 'text-ink-muted hover:text-ink'
                  "
                  @click="selectAcmeProvider(ca)"
                >
                  <span class="truncate">{{ ACME_CA_META[ca].shortLabel }}</span>
                </button>
              </div>
              <p class="text-[13px] text-ink-muted">{{ currentCaMeta.description }}</p>
            </div>

            <div class="grid gap-3 sm:grid-cols-2">
              <label class="block space-y-1">
                <span class="text-[13px] font-medium text-ink-muted">联系邮箱（必填）</span>
                <Input
                  v-model="acmeEmail"
                  type="email"
                  size="sm"
                  placeholder="例如：ops@example.com"
                />
              </label>

              <label class="block space-y-1">
                <span class="text-[13px] font-medium text-ink-muted">账户名称（留空自动生成）</span>
                <Input
                  v-model="acmeName"
                  size="sm"
                  :placeholder="`例如：${currentCaMeta.label}`"
                />
              </label>
            </div>

            <!-- Directory URL -->
            <label class="block space-y-1">
              <span class="text-[13px] font-medium text-ink-muted">
                ACME Directory URL（强制 https://）
              </span>
              <Input
                v-model="acmeDirectoryUrl"
                size="sm"
                mono
                :disabled="acmeProvider !== 'custom'"
                placeholder="https://acme.example.com/directory"
              />
            </label>

            <!-- EAB Credentials -->
            <div
              v-if="showEabFields"
              class="space-y-2.5 rounded-md border border-border/80 bg-muted/20 p-3"
            >
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="text-[13px] font-medium text-ink">
                  External Account Binding (EAB)
                  <span class="text-ink-muted">
                    {{ currentCaMeta.requiresEab ? '（必填）' : '（可选）' }}
                  </span>
                </span>
                <Badge
                  v-if="acmeFormMode === 'edit' && editingAcme?.hasEabHmacKey && editingAcme.eabHmacKeyMasked"
                  variant="secondary"
                  size="xs"
                  mono
                >
                  已保存 HMAC {{ editingAcme.eabHmacKeyMasked }}
                </Badge>
              </div>

              <div class="grid gap-2.5 sm:grid-cols-2">
                <label class="block space-y-1">
                  <span class="text-[13px] font-medium text-ink-muted">EAB KID</span>
                  <Input
                    v-model="acmeEabKid"
                    size="sm"
                    mono
                    placeholder="输入 EAB Key Identifier"
                  />
                </label>

                <label class="block space-y-1">
                  <span class="text-[13px] font-medium text-ink-muted">EAB HMAC 密钥</span>
                  <Input
                    v-model="acmeEabHmacKey"
                    type="password"
                    size="sm"
                    mono
                    :placeholder="
                      acmeFormMode === 'edit' && editingAcme?.hasEabHmacKey
                        ? '留空保持原 EAB HMAC 密钥不变'
                        : '输入 Base64URL EAB HMAC Key'
                    "
                  />
                </label>
              </div>
            </div>

            <div class="flex items-center justify-between gap-2 rounded-md border border-border/80 bg-muted/25 px-3 py-2">
              <span class="text-[13px] font-medium text-ink">设为默认签发 ACME 账户</span>
              <Switch
                :model-value="acmeIsDefault"
                aria-label="设为默认 ACME 账户"
                @update:model-value="acmeIsDefault = $event"
              />
            </div>

            <p v-if="acmeFormError" class="text-[13px] text-status-danger">{{ acmeFormError }}</p>

            <div class="flex items-center justify-end gap-1.5 border-t border-border pt-2.5">
              <Button type="button" size="xs" variant="ghost" @click="closeAcmeForm">取消</Button>
              <Button type="submit" size="xs" variant="default" :disabled="acmeFormSaving">
                <RefreshCw v-if="acmeFormSaving" class="h-3 w-3 animate-spin" />
                <Save v-else class="h-3 w-3" />
                <span>{{ acmeFormSaving ? '保存中…' : '保存账户' }}</span>
              </Button>
            </div>
          </form>

          <!-- ACME Account Cards -->
          <div
            v-if="certStore.isLoadingAcmeAccounts.value && acmeAccounts.length === 0"
            class="flex items-center gap-2 py-6 text-[13px] text-ink-muted"
          >
            <RefreshCw class="h-3.5 w-3.5 animate-spin" />
            <span>正在加载 ACME 账户…</span>
          </div>

          <div
            v-else-if="acmeAccounts.length > 0"
            class="grid grid-cols-1 gap-3 lg:grid-cols-2"
          >
            <InkCard
              v-for="acct in acmeAccounts"
              :key="acct.id"
              :seed="`acme-acct:${acct.id}`"
              density="crisp"
              padding="sm"
              :selected="editingAcme?.id === acct.id"
            >
              <div class="flex h-full flex-col gap-2 text-[13px]">
                <div class="flex items-start justify-between gap-2">
                  <div class="min-w-0 flex-1 space-y-1">
                    <div class="flex flex-wrap items-center gap-1.5">
                      <span class="font-medium text-ink-2">{{ getAcmeCaLabel(acct.caProvider) }}</span>
                      <span class="min-w-0 truncate text-[13px] font-semibold text-ink" :title="acct.name">
                        {{ acct.name }}
                      </span>
                      <Badge v-if="acct.isDefault" variant="ok" size="xs" class="shrink-0">
                        默认
                      </Badge>
                    </div>

                    <div class="font-mono-num truncate text-[13px] text-ink-2" :title="acct.email">
                      {{ acct.email }}
                    </div>
                  </div>

                  <Badge :variant="acmeStatusMeta(acct.status).variant" size="xs" class="shrink-0">
                    {{ acmeStatusMeta(acct.status).label }}
                  </Badge>
                </div>

                <div class="space-y-1 rounded-md border border-border/60 bg-muted/20 px-2.5 py-2 text-[13px]">
                  <div class="flex items-center gap-1.5 text-ink-muted">
                    <span class="shrink-0">Directory:</span>
                    <span class="font-mono-num min-w-0 truncate text-ink-2" :title="acct.directoryUrl">
                      {{ acct.directoryUrl }}
                    </span>
                  </div>
                  <div class="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-ink-muted">
                    <span class="inline-flex items-center gap-1">
                      <KeyRound class="h-3 w-3 text-ink-faint" />
                      <span class="font-mono-num text-ink-2">{{ acct.accountKeyMasked || '已加密存储' }}</span>
                    </span>
                    <span v-if="acct.eabKid" class="font-mono-num text-ink-2">
                      EAB: {{ acct.eabKid }} ({{ acct.eabHmacKeyMasked || '已加密' }})
                    </span>
                    <span class="font-mono-num text-ink-2">
                      关联 {{ acct.certificateCount }} 张证书
                    </span>
                  </div>
                  <p v-if="acct.lastError" class="break-words text-status-danger">
                    {{ acct.lastError }}
                  </p>
                </div>

                <div class="mt-auto flex flex-wrap items-center justify-between gap-2 border-t border-border/70 pt-2">
                  <span class="font-mono-num text-[12px] text-ink-faint">
                    创建于 {{ formatTimeShort(acct.createdAt) }}
                  </span>

                  <div class="flex flex-wrap items-center gap-1">
                    <Button
                      v-if="!acct.isDefault"
                      size="xs"
                      variant="ghost"
                      class="h-6 gap-1 px-1.5 text-[13px]"
                      @click="handleSetDefaultAcme(acct)"
                    >
                      <Star class="h-3 w-3" />
                      <span>设为默认</span>
                    </Button>

                    <Button
                      size="xs"
                      variant="ghost"
                      class="h-6 gap-1 px-1.5 text-[13px]"
                      @click="openEditAcmeForm(acct)"
                    >
                      <Pencil class="h-3 w-3" />
                      <span>编辑</span>
                    </Button>

                    <Button
                      size="xs"
                      variant="ghost"
                      class="h-6 gap-1 px-1.5 text-[13px] text-ink-muted hover:bg-status-danger-bg hover:text-status-danger"
                      @click="handleDeleteAcme(acct)"
                    >
                      <Trash2 class="h-3 w-3" />
                      <span>删除</span>
                    </Button>
                  </div>
                </div>
              </div>
            </InkCard>
          </div>
        </TabsContent>

        <!-- ==================== Tab 3: 共享 DNS 账号池 ==================== -->
        <TabsContent value="dns" class="mt-3 space-y-3">
          <DnsAccountManager
            :active="activeTab === 'dns'"
            :show-sync-action="isDomainsEnabled"
            layout="grid"
          />
        </TabsContent>
      </Tabs>

      <!-- 新建 / 编辑托管证书抽屉 -->
      <ManagedCertificateFormSheet
        :open="formSheetOpen"
        :editing-cert="editingCert"
        :prefill="formPrefill"
        :acme-accounts="acmeAccounts"
        :dns-accounts="dnsAccounts"
        @update:open="(v) => { formSheetOpen = v; if (!v) formPrefill = null }"
        @saved="handleCertSaved"
      />

      <!-- 托管证书详情与执行历史 / PEM 导出抽屉 -->
      <ManagedCertificateDetailSheet
        :open="detailSheetOpen"
        :cert="selectedCert"
        :initial-target-prefill="activeTargetPrefill"
        @update:open="handleDetailChange"
        @edit="(c) => { handleDetailChange(false); openEditCertSheet(c) }"
        @diagnose="diagnoseIssue"
        @deleted="handleCertDeleted"
        @target-prefill-consumed="handleTargetPrefillConsumed"
      />
    </template>
  </div>
</template>

<style scoped>
.cert-workspace { container: certificates / inline-size; overflow-wrap: anywhere; }
.control { height: 36px; }
.tab-count { color: var(--ll-ink-muted); font-variant-numeric: tabular-nums; }
.cert-search { flex: 1 1 220px; min-width: 0; max-width: 320px; }
.cert-filters button {
  min-height: 34px;
  color: var(--ll-ink-muted);
  border-color: transparent;
  cursor: pointer;
}
.cert-filters button:hover { background: var(--ll-surface-hover); color: var(--ll-ink); }
.cert-filters [data-tone="warn"] { color: var(--ll-warn); background: var(--ll-warn-bg); }
.cert-filters [data-tone="danger"] { color: var(--ll-danger); background: var(--ll-danger-bg); }
.cert-filters [aria-pressed="true"] {
  color: var(--ll-ink);
  background: var(--ll-marker-soft);
  border-color: var(--ll-marker-border);
  box-shadow: inset 0 -2px var(--ll-marker);
}
.cert-grid {
  display: grid;
  grid-template-columns: minmax(155px, 1.5fr) minmax(106px, .8fr) minmax(186px, 1fr) minmax(115px, 1fr) 226px;
  align-items: center;
  gap: 12px;
  padding: 10px 14px;
}
.cert-head { padding-block: 9px; border-bottom: 1px solid var(--border); }
.cert-row:hover { background: var(--ll-surface-hover); }
.cert-ca { display: grid; }
.cert-actions button { min-height: 32px; padding-inline: 7px; }
.action-label { display: none; }
@container certificates (max-width: 1100px) {
  .cert-search { flex-basis: 100%; max-width: none; }
}
@container certificates (max-width: 890px) {
  .cert-head { display: none; }
  .cert-row { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 10px; padding: 14px; }
  .cert-ca { justify-items: end; }
  .cert-actions { grid-column: 1 / -1; justify-content: start; padding-top: 8px; border-top: 1px solid var(--border); }
  .action-label { display: inline; }
  .cert-workspace :deep(button:not([role="switch"])), .control { min-height: 42px; min-width: 42px; }
}
@container certificates (max-width: 515px) {
  .cert-name, .cert-ca { grid-column: 1 / -1; }
  .cert-ca { display: flex; flex-wrap: wrap; gap: 3px 10px; }
  .cert-row { gap: 6px; }
  .cert-actions { margin-top: 4px; }
  .cert-tabs :deep([role="tab"]) { flex: 1 0 auto; padding-inline: 4px; }
  .cert-filters button { flex: 1 0 auto; }
}
@container certificates (max-width: 380px) {
  .tab-count, .action-label { display: none; }
  .cert-actions { justify-content: space-between; }
}
</style>

<!-- Sheet and Select content are teleported out of the workspace. -->
<style>
.cert-sheet { overflow-wrap: anywhere; }
.cert-sheet summary { min-height: 32px; padding-block: 6px; }
.cert-sheet button > span, .cert-workspace button > span { min-width: 0; }
.cert-sheet [role="combobox"] span { min-width: 0; }
.cert-sheet :is(button:not([role="switch"]), input:not([type="hidden"]), textarea),
.cert-options [role="option"], .cert-workspace :is(button:not([role="switch"]), input:not([type="hidden"])) {
  font-size: 13px;
  min-height: 32px;
}
.cert-sheet [role="combobox"] { min-width: 0; max-width: 100%; }
.cert-options { max-width: calc(100vw - 32px); }
@media (max-width: 767px), (pointer: coarse) {
  :is(.cert-workspace, .cert-sheet) :is(button:not([role="switch"]), input:not([type="hidden"]), textarea),
  .cert-options [role="option"], .cert-sheet summary { min-height: 42px; min-width: 42px; }
  .cert-sheet summary { padding-block: 11px; }
  :is(.cert-workspace, .cert-sheet) :is(input, textarea) { font-size: 16px; }
  :is(.cert-workspace, .cert-sheet) :is(input, textarea)::placeholder { font-size: 13px; }
  :is(.cert-workspace, .cert-sheet) [role="switch"]::after {
    content: ''; position: absolute; inset: 50% auto auto 50%; transform: translate(-50%, -50%);
    width: 44px; height: 44px;
  }
}
</style>
