<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import {
  AlertTriangle,
  Archive,
  ArrowUpRight,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  Download,
  Eye,
  FileKey2,
  FileText,
  Globe,
  History,
  Link2,
  Pencil,
  Play,
  RefreshCw,
  RotateCcw,
  Server,
  ShieldCheck,
  Sparkles,
  Trash2,
  XCircle,
} from 'lucide-vue-next'
import { Badge, Button, Sheet } from '@/components/ui'
import { formatTimeShort } from '@/components/host/hostFormat'
import CertificateDeployTargetsSection from './CertificateDeployTargetsSection.vue'
import {
  evaluateCertificateObservationDrift,
  matchEndpointsForCertificate,
  matchNginxSitesForCertificate,
  type CertificateDeployTargetPrefill,
  type ObservedEndpointRef,
  type ObservedNginxSiteRef,
} from './certificateObservation'
import {
  computeAcmeChallengeFqdn,
  getAcmeCaLabel,
  getCertKeyAlgoLabel,
  getCertStatusMeta,
  isManagedCertExpiringSoon,
  useCertificatesStore,
} from '@/stores/certificates'
import { useClaudeStore } from '@/stores/claude'
import { useOpsStore } from '@/stores/ops'
import { usePluginStore } from '@/stores/plugins'
import type {
  CertDownloadPart,
  CertificateDeployTargetDTO,
  CertificateRunDTO,
  ManagedCertificateDTO,
  VerifyCNAMEDelegationItemInput,
  VerifyCNAMEDelegationResultItem,
} from '@/types/domain'

const props = defineProps<{
  open: boolean
  cert: ManagedCertificateDTO | null
  initialTargetPrefill?: CertificateDeployTargetPrefill | null
}>()

const emit = defineEmits<{
  'update:open': [open: boolean]
  edit: [cert: ManagedCertificateDTO]
  diagnose: [cert: ManagedCertificateDTO]
  deleted: [certId: string]
  'target-prefill-consumed': []
}>()

const router = useRouter()
const certStore = useCertificatesStore()
const claudeStore = useClaudeStore()
const opsStore = useOpsStore()
const pluginStore = usePluginStore()
const hasPendingConfirm = computed(() => opsStore.pendingAction.value !== null)
const isDomainsEnabled = computed(() => pluginStore.isEnabled('domains'))
const isNginxEnabled = computed(() => pluginStore.isEnabled('nginx'))

function handleSheetOpenChange(next: boolean) {
  if (!next && hasPendingConfirm.value) return
  emit('update:open', next)
}

const loadingDetail = ref(false)
const detailLoadFailed = ref(false)
const expandedRunIds = ref<Record<string, boolean>>({})
const downloadingPart = ref<CertDownloadPart | null>(null)
const verifyingCname = ref(false)
const cnameResults = ref<VerifyCNAMEDelegationResultItem[]>([])
const cnameSummary = ref<string | null>(null)

const runs = computed<CertificateRunDTO[]>(() =>
  props.cert ? (certStore.activeCertificateRuns.value[props.cert.id] ?? []) : [],
)

const targets = computed<CertificateDeployTargetDTO[]>(() =>
  props.cert ? (certStore.activeCertificateTargets.value[props.cert.id] ?? []) : [],
)

const linkedRegisteredDomain = computed(() => {
  if (!props.cert?.registeredDomainId) return undefined
  return opsStore.registeredDomainById(props.cert.registeredDomainId)
})

const observedEndpoints = computed<ObservedEndpointRef[]>(() => {
  const c = props.cert
  if (!c) return []
  return matchEndpointsForCertificate(c, opsStore.hostnameEndpoints.value)
    .map((endpoint) => ({
      endpoint,
      drift: evaluateCertificateObservationDrift(c, {
        daysLeft: endpoint.tlsDaysLeft,
        tlsStatus: endpoint.tlsStatus,
        expectedHostname: endpoint.fqdn,
      }),
    }))
    .sort((a, b) => Number(b.drift.drifted) - Number(a.drift.drifted) || a.endpoint.fqdn.localeCompare(b.endpoint.fqdn))
})

const observedNginxSites = computed<ObservedNginxSiteRef[]>(() => {
  const c = props.cert
  if (!c) return []
  return matchNginxSitesForCertificate(
    c,
    targets.value,
    opsStore.hostDetails.value,
    opsStore.servers.value,
  )
})

const driftCount = computed(
  () =>
    observedEndpoints.value.filter((item) => item.drift.drifted).length +
    observedNginxSites.value.filter((item) => item.drift.drifted).length,
)

const alignedCount = computed(
  () =>
    observedEndpoints.value.filter((item) => item.drift.kind === 'aligned').length +
    observedNginxSites.value.filter((item) => item.drift.kind === 'aligned').length,
)

const hasSevereDrift = computed(
  () =>
    observedEndpoints.value.some((item) => item.drift.severity === 'danger') ||
    observedNginxSites.value.some((item) => item.drift.severity === 'danger'),
)

function driftBadgeVariant(severity: 'ok' | 'warn' | 'danger' | 'muted'): 'ok' | 'warn' | 'danger' | 'secondary' {
  if (severity === 'ok') return 'ok'
  if (severity === 'danger') return 'danger'
  if (severity === 'warn') return 'warn'
  return 'secondary'
}

function formatObservedDays(days: number | null | undefined): string {
  if (days === null || days === undefined || !Number.isFinite(days)) return '缺测'
  if (days < 0) return `已过期 ${Math.abs(days)} 天`
  return `剩余 ${days} 天`
}

function ensureRelatedHostDetailsLoaded() {
  const hostIds = new Set<string>()
  for (const t of targets.value) {
    if (t.hostId) hostIds.add(t.hostId)
  }
  for (const epRef of observedEndpoints.value) {
    if (epRef.endpoint.linkedHostId) hostIds.add(epRef.endpoint.linkedHostId)
  }
  for (const hostId of hostIds) {
    if (!opsStore.hostDetailById(hostId)) {
      void opsStore.fetchHostDetail(hostId, { silent: true })
    }
  }
}

function goToDomain(domainId: string) {
  emit('update:open', false)
  void router.push({ path: '/domains', query: { domain: domainId } })
}

function goToEndpoint(endpointId: string) {
  emit('update:open', false)
  void router.push({ path: '/domains', query: { tab: 'endpoints', endpoint: endpointId } })
}

function goToHostNginx(hostId: string, siteId: string) {
  emit('update:open', false)
  void router.push({ path: `/hosts/${hostId}`, query: { tab: 'nginx', focus: siteId } })
}

const isIssuing = computed(() => props.cert?.status === 'issuing' || Boolean(props.cert && certStore.isIssuingCert(props.cert.id)))

const statusMeta = computed(() =>
  props.cert ? getCertStatusMeta(props.cert.status) : { label: '—', variant: 'secondary' as const },
)

const delegatedItems = computed<VerifyCNAMEDelegationItemInput[]>(() => {
  const c = props.cert
  if (!c) return []
  const ruleMap = new Map(c.validationRules.map((r) => [r.domain, r]))
  const out: VerifyCNAMEDelegationItemInput[] = []
  for (const dom of c.domains) {
    const rule = ruleMap.get(dom)
    const mode = rule?.mode ?? c.validationMode
    if (mode !== 'cname_delegation') continue
    const target = rule?.delegationTargetFqdn || c.delegationTargetFqdn || ''
    if (target) {
      out.push({ domain: dom, delegationTargetFqdn: target })
    }
  }
  return out
})

const canDirectIssue = computed(() => {
  const c = props.cert
  if (!c) return false
  if (!c.hasCertificate) return true
  if (c.status === 'failed' || c.status === 'renew_due' || c.status === 'pending') return true
  if (c.daysLeft !== null && c.daysLeft <= c.renewBeforeDays) return true
  // Allow direct issue when configured domains are not yet all present in issued SANs.
  const sanSet = new Set(c.certSans.map((s) => s.toLowerCase()))
  return c.domains.some((d) => !sanSet.has(d.toLowerCase()))
})

async function refreshDetail() {
  const id = props.cert?.id
  if (!id) return
  loadingDetail.value = true
  detailLoadFailed.value = false
  try {
    await certStore.loadCertificateDetail(id)
    if (props.open && props.cert?.id === id) ensureRelatedHostDetailsLoaded()
  } catch {
    if (props.cert?.id === id) detailLoadFailed.value = true
  } finally {
    if (props.cert?.id === id) loadingDetail.value = false
  }
}

watch(
  [() => props.open, () => props.cert?.id ?? null],
  ([openNow, certId]) => {
    if (openNow && certId) {
      cnameResults.value = []
      cnameSummary.value = null
      expandedRunIds.value = {}
      ensureRelatedHostDetailsLoaded()
      void refreshDetail()
    }
  },
  { immediate: true },
)

watch([observedEndpoints, targets], () => {
  if (props.open && props.cert) {
    ensureRelatedHostDetailsLoaded()
  }
})

function toggleRunOutput(runId: string) {
  expandedRunIds.value = {
    ...expandedRunIds.value,
    [runId]: !expandedRunIds.value[runId],
  }
}

function runActionLabel(action: string, triggerSource?: string): string {
  switch (action) {
    case 'issue':
      return '签发'
    case 'renew':
      return triggerSource === 'system:cert-renewer' ? '自动续期' : '续期 / 重签'
    case 'deploy':
      return triggerSource === 'system:cert-renewer' ? '续期自动下发' : '目标下发'
    case 'catchup_deploy':
      return '断联恢复补发'
    default:
      return action
  }
}

function runStatusVariant(status: string): 'ok' | 'danger' | 'warn' | 'secondary' {
  switch (status) {
    case 'success':
      return 'ok'
    case 'failed':
      return 'danger'
    case 'blocked':
      return 'warn'
    default:
      return 'secondary'
  }
}

function runStatusLabel(status: string): string {
  switch (status) {
    case 'success':
      return '成功'
    case 'failed':
      return '失败'
    case 'blocked':
      return '已拦截'
    case 'running':
      return '执行中'
    default:
      return status
  }
}

async function handleDirectIssue() {
  if (!props.cert || isIssuing.value) return
  try {
    await certStore.issueCertificate(props.cert)
  } catch {
    // feedback already handled by store
  }
}

function handleForceReissue() {
  if (!props.cert || isIssuing.value) return
  certStore.requestForceReissueCertificate(props.cert)
}

function handleDelete() {
  if (!props.cert) return
  const targetId = props.cert.id
  certStore.requestDeleteCertificate(props.cert, () => {
    emit('deleted', targetId)
    emit('update:open', false)
  })
}

async function handleVerifyCname() {
  if (delegatedItems.value.length === 0 || verifyingCname.value) return
  const certId = props.cert?.id
  verifyingCname.value = true
  cnameResults.value = []
  cnameSummary.value = null
  try {
    const resp = await certStore.verifyCnameDelegation({ items: delegatedItems.value })
    if (props.cert?.id === certId) {
      cnameResults.value = resp.results
      cnameSummary.value = resp.message
    }
  } catch (err) {
    if (props.cert?.id === certId) cnameSummary.value = err instanceof Error ? err.message : 'CNAME 检测失败'
  } finally {
    verifyingCname.value = false
  }
}

async function handleDownload(part: CertDownloadPart) {
  if (!props.cert || downloadingPart.value) return
  if (part === 'privkey' || part === 'bundle') {
    certStore.requestDownloadCertificatePemWithConfirm(props.cert, part, {
      onStart: () => {
        downloadingPart.value = part
      },
      onFinish: () => {
        downloadingPart.value = null
      },
    })
    return
  }
  downloadingPart.value = part
  try {
    await certStore.downloadCertificatePem(props.cert, part)
  } finally {
    downloadingPart.value = null
  }
}
</script>

<template>
  <Sheet
    :open="open"
    size="xl"
    class="cert-sheet"
    :prevent-close="hasPendingConfirm"
    :title="cert?.name || '托管证书详情'"
    :description="cert ? `${cert.domains.length} 个域名 · ${getAcmeCaLabel(cert.acmeCaProvider)}` : ''"
    @update:open="handleSheetOpenChange"
  >
    <template v-if="cert" #headerExtra>
      <Badge :variant="statusMeta.variant" size="xs">
        {{ statusMeta.label }}
      </Badge>
    </template>

    <div v-if="cert" class="space-y-3 text-[13px] text-ink">
      <div v-if="detailLoadFailed" role="alert" class="flex flex-wrap items-center justify-between gap-2 rounded-md bg-status-danger-bg px-3 py-2 text-status-danger">
        <span>证书详情加载失败，部署目标与执行历史可能不是最新状态。</span>
        <Button @click="refreshDetail">重试加载</Button>
      </div>
      <!-- 快捷操作栏 -->
      <div class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-muted/20 p-2.5">
        <div class="flex flex-wrap items-center gap-1.5">
          <Button
            v-if="canDirectIssue"
            size="xs"
            variant="default"
            :disabled="isIssuing"
            @click="handleDirectIssue"
          >
            <RefreshCw v-if="isIssuing" class="h-3 w-3 animate-spin" />
            <Play v-else class="h-3 w-3" />
            <span>{{ isIssuing ? 'DNS-01 签发中…' : cert.status === 'failed' ? '重试签发' : cert.hasCertificate ? '立即续期 / 签发' : '立即签发证书' }}</span>
          </Button>

          <Button
            v-if="cert.hasCertificate"
            size="xs"
            variant="outline"
            :disabled="isIssuing"
            @click="handleForceReissue"
          >
            <RefreshCw v-if="isIssuing && !canDirectIssue" :size="14" class="animate-spin" />
            <RotateCcw v-else :size="14" />
            <span>{{ isIssuing && !canDirectIssue ? '重签中…' : '强制重签（需确认）' }}</span>
          </Button>

          <Button size="xs" variant="outline" @click="emit('edit', cert)">
            <Pencil class="h-3 w-3" />
            <span>编辑配置</span>
          </Button>
        </div>

        <Button
          size="xs"
          variant="ghost"
          class="text-ink-muted hover:bg-status-danger-bg hover:text-status-danger"
          :disabled="isIssuing"
          @click="handleDelete"
        >
          <Trash2 class="h-3 w-3" />
          <span>删除证书</span>
        </Button>
      </div>

      <p v-if="isIssuing" role="status" class="text-ink-2">正在验证 DNS 记录并向 CA 申请证书，可能需要几分钟，请勿重复提交。</p>
      <div
        v-else-if="cert.status === 'failed' || cert.lastError"
        role="alert"
        class="space-y-1.5 rounded-md border border-[var(--ll-danger-border)] bg-status-danger-bg px-3 py-2 text-status-danger"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <strong class="inline-flex items-center gap-1.5">
            <AlertTriangle :size="15" />{{ cert.hasCertificate ? '续期 / 重签失败' : '签发失败' }}
            <span v-if="cert.consecutiveFailures">· 连续 {{ cert.consecutiveFailures }} 次</span>
          </strong>
          <Button
            v-if="cert.status === 'failed'"
            :disabled="hasPendingConfirm || claudeStore.isResponding.value || claudeStore.preparingDraft.value"
            title="只填入脱敏上下文，不含凭据、私钥或原始错误，不自动发送"
            @click="emit('diagnose', cert)"
          >
            <Sparkles :size="14" />AI 排查 · 填入草稿
          </Button>
        </div>
        <p v-if="cert.lastError" class="break-words">{{ cert.lastError }}</p>
        <p class="text-ink-2">
          请核对 ACME 账户和 DNS 写入权限，{{ delegatedItems.length ? '检测 CNAME 委派是否生效，' : '' }}再重试签发。
          <template v-if="cert.autoRenew && cert.nextRetryAt">自动巡检最早于 {{ formatTimeShort(cert.nextRetryAt) }} 重试。</template>
          <template v-if="cert.hasCertificate">当前仍保留上次签发的证书，请先确认有效期。</template>
        </p>
      </div>
      <p v-else-if="!cert.hasCertificate" class="text-ink-2">
        {{ cert.autoRenew ? '可等待后台巡检首次签发，也可立即手动签发。' : '自动续期已关闭，请手动签发。' }}
        {{ delegatedItems.length ? '建议先检测 CNAME 委派。' : '请确认 DNS 账号能写入验证用的 TXT 记录。' }}
      </p>
      <p v-else-if="!canDirectIssue" class="text-ink-muted">当前证书仍在有效期内。强制重签会轮换私钥并消耗 CA 签发配额。</p>

      <section class="space-y-2 rounded-lg border border-border bg-card p-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="inline-flex items-center gap-1.5 font-semibold">
            <ShieldCheck :size="16" class="text-ink-muted" />有效期与续期
          </span>
          <span class="text-ink-2">{{ cert.autoRenew ? `到期前 ${cert.renewBeforeDays} 天自动续期` : '手动续期' }}</span>
        </div>
        <p
          class="font-medium tabular-nums"
          :class="cert.daysLeft !== null && cert.daysLeft < 0 ? 'text-status-danger' : isManagedCertExpiringSoon(cert) ? 'text-status-warn' : ''"
        >
          <template v-if="cert.daysLeft !== null">{{ formatObservedDays(cert.daysLeft) }} · 至 {{ formatTimeShort(cert.certNotAfter) }}</template>
          <template v-else>尚未签发</template>
        </p>
        <div class="flex flex-wrap items-center gap-1.5">
          <span class="text-ink-muted">覆盖域名</span>
          <span v-for="d in cert.domains" :key="d" class="rounded bg-muted px-1.5 py-0.5 font-mono-num">{{ d }}</span>
          <Button
            v-if="isDomainsEnabled && linkedRegisteredDomain"
            variant="ghost"
            class="max-w-full text-marker"
            @click="goToDomain(linkedRegisteredDomain.id)"
          >
            <Globe :size="14" />
            <span class="truncate">域名资产 · {{ linkedRegisteredDomain.domain }}</span>
            <ArrowUpRight :size="14" />
          </Button>
        </div>
        <div class="text-ink-2">ACME 账户：{{ cert.acmeAccountName || cert.acmeAccountId }} · {{ getCertKeyAlgoLabel(cert.keyAlgorithm) }}</div>
        <details v-if="cert.hasCertificate" class="border-t border-border pt-1">
          <summary class="cursor-pointer font-medium text-ink-2">颁发者、序列号与 SHA-256 指纹</summary>
          <div class="space-y-1 pt-1 font-mono-num text-ink-muted">
            <p>颁发者：{{ cert.certIssuer || '—' }} · 序列号：{{ cert.certSerial || '—' }}</p>
            <p>SHA-256：{{ cert.certFingerprint || '—' }}</p>
            <p>上次签发：{{ formatTimeShort(cert.lastIssuedAt) }} · 创建：{{ formatTimeShort(cert.createdAt) }}</p>
          </div>
        </details>
      </section>

      <!-- 证书部署目标管理与下发 -->
      <CertificateDeployTargetsSection
        :key="cert.id"
        :cert="cert"
        :loading="loadingDetail"
        :load-failed="detailLoadFailed"
        :initial-target-prefill="initialTargetPrefill"
        @prefill-consumed="emit('target-prefill-consumed')"
      />

      <!-- DNS-01 验证与 CNAME 委派详情 -->
      <section class="space-y-2.5 rounded-lg border border-border bg-card p-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="inline-flex items-center gap-1.5 font-semibold text-ink">
            <Link2 class="h-3.5 w-3.5 text-ink-muted" />
            <span>DNS-01 验证与委派配置</span>
          </span>
          <Button
            v-if="delegatedItems.length > 0"
            size="xs"
            variant="outline"
            :disabled="verifyingCname"
            @click="handleVerifyCname"
          >
            <RefreshCw class="h-3 w-3" :class="verifyingCname ? 'animate-spin' : ''" />
            <span>{{ verifyingCname ? '检测中…' : '检测 CNAME 生效' }}</span>
          </Button>
        </div>

        <div class="text-[13px] text-ink-2">
          默认方式：
          <strong class="text-ink">{{ cert.validationMode === 'cname_delegation' ? 'CNAME 验证委派' : '直连 DNS 账号' }}</strong>
          <span v-if="cert.defaultDnsAccountName">
            · 默认账号 <strong class="text-ink">{{ cert.defaultDnsAccountName }}</strong> ({{ cert.defaultDnsProvider }})
          </span>
        </div>

        <div v-if="delegatedItems.length > 0" class="space-y-1.5">
          <div
            v-for="item in delegatedItems"
            :key="item.domain"
            class="rounded border border-border/70 bg-muted/20 px-2.5 py-1.5 font-mono-num text-[13px] text-ink"
          >
            {{ computeAcmeChallengeFqdn(item.domain) }} CNAME {{ item.delegationTargetFqdn }}
          </div>
        </div>

        <p v-if="cnameSummary" role="status" class="font-medium" :class="!cnameResults.length && 'text-status-danger'">{{ cnameSummary }}</p>
        <div v-if="cnameResults.length > 0" class="space-y-1.5 pt-1">
          <div
            v-for="res in cnameResults"
            :key="res.domain"
            class="flex items-start gap-2 rounded border px-2.5 py-1.5 text-[13px]"
            :class="
              res.matched
                ? 'border-[var(--ll-ok-border)] bg-status-ok-bg text-ink'
                : 'border-[var(--ll-danger-border)] bg-status-danger-bg text-status-danger'
            "
          >
            <CheckCircle2 v-if="res.matched" class="mt-0.5 h-3.5 w-3.5 shrink-0 text-status-ok" />
            <XCircle v-else class="mt-0.5 h-3.5 w-3.5 shrink-0 text-status-danger" />
            <span>{{ res.message }}</span>
          </div>
        </div>
      </section>

      <!-- 控制面已签发 vs 独立只读 TLS 观测对照（严禁覆写只读观测） -->
      <section class="space-y-2.5 rounded-lg border border-border bg-card p-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="inline-flex items-center gap-1.5 font-semibold text-ink">
            <Eye class="h-3.5 w-3.5 text-ink-muted" />
            <span>只读 TLS 观测对照</span>
          </span>
          <div class="flex flex-wrap items-center gap-1.5">
            <Badge
              v-if="driftCount > 0"
              :variant="hasSevereDrift ? 'danger' : 'warn'"
              size="xs"
            >
              发现 {{ driftCount }} 处观测漂移
            </Badge>
            <Badge
              v-else-if="alignedCount > 0"
              variant="ok"
              size="xs"
            >
              观测一致
            </Badge>
            <Badge
              v-else-if="observedEndpoints.length > 0 || observedNginxSites.length > 0"
              variant="secondary"
              size="xs"
            >
              {{ cert.hasCertificate ? '观测缺测' : '待签发比对' }}
            </Badge>
            <Badge variant="outline" size="xs">独立只读 · 绝不覆写</Badge>
          </div>
        </div>

        <!-- 并排对照总览 -->
        <div class="grid gap-2 sm:grid-cols-2">
          <div class="rounded-md border border-border/70 bg-muted/15 px-2.5 py-2">
            <div class="text-[12px] text-ink-muted">控制面已签发证书（意图状态）</div>
            <div class="font-mono-num mt-0.5 text-[13px] font-semibold text-ink">
              <template v-if="cert.hasCertificate && cert.daysLeft !== null">
                {{ formatObservedDays(cert.daysLeft) }}
                <span class="font-normal text-ink-muted">（至 {{ formatTimeShort(cert.certNotAfter) }}）</span>
              </template>
              <template v-else>尚未签发</template>
            </div>
            <div class="mt-0.5 truncate text-[12px] text-ink-muted">
              {{ cert.certIssuer || getAcmeCaLabel(cert.acmeCaProvider) }}
            </div>
          </div>

          <div class="rounded-md border border-border/70 bg-muted/15 px-2.5 py-2">
            <div class="text-[12px] text-ink-muted">独立只读 TLS 观测（线上实际生效）</div>
            <div class="font-mono-num mt-0.5 text-[13px] font-semibold text-ink">
              {{ observedEndpoints.length }} 个主机名入口 · {{ observedNginxSites.length }} 个探针 Nginx 站点
            </div>
            <div class="mt-0.5 text-[12px] text-ink-muted">
              实时比对线上 HTTPS 探活与探针本地证书观测，定位未下发或未重载漂移。
            </div>
          </div>
        </div>

        <!-- 漂移告警条 -->
        <div
          v-if="driftCount > 0"
          class="flex items-start gap-2 rounded-md border px-2.5 py-2 text-[13px]"
          :class="
            hasSevereDrift
              ? 'border-[var(--ll-danger-border)] bg-status-danger-bg text-status-danger'
              : 'border-[var(--ll-warn-border)] bg-status-warn-bg text-status-warn'
          "
        >
          <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" />
          <div class="space-y-0.5">
            <div class="font-semibold">
              检测到 {{ driftCount }} 处控制面证书与线上 / 探针只读 TLS 观测不一致
            </div>
            <p class="text-[13px] opacity-90">
              控制面签发或下发后绝不覆写只读观测值；请核对上方目标主机是否已完成下发并重载服务（或检查上游 CDN / 代理缓存）。
            </p>
          </div>
        </div>

        <div
          v-if="observedEndpoints.length === 0 && observedNginxSites.length === 0"
          class="rounded-md border border-dashed border-border bg-muted/10 px-3 py-2.5 text-[13px] text-ink-muted"
        >
          暂未匹配到覆盖该证书域名的主机名入口或探针 Nginx 站点；后续接入域名观测或绑定主机站点后将自动在此并排比对。
        </div>

        <div v-else class="space-y-1.5">
          <!-- 主机名入口公网 HTTPS 观测 -->
          <div
            v-for="item in observedEndpoints"
            :key="`obs-ep-${item.endpoint.id}`"
            class="rounded-md border px-2.5 py-2 text-[13px]"
            :class="
              item.drift.drifted
                ? item.drift.severity === 'danger'
                  ? 'border-[var(--ll-danger-border)] bg-status-danger-bg/50'
                  : 'border-[var(--ll-warn-border)] bg-status-warn-bg/50'
                : 'border-border/70 bg-muted/15'
            "
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="flex min-w-0 flex-wrap items-center gap-1.5">
                <Globe class="h-3 w-3 shrink-0 text-ink-muted" />
                <span class="font-mono-num font-semibold text-ink">{{ item.endpoint.fqdn }}</span>
                <Badge variant="outline" size="xs">入口 HTTPS 观测</Badge>
                <Badge :variant="driftBadgeVariant(item.drift.severity)" size="xs">
                  {{ item.drift.label }}
                </Badge>
              </div>
              <Button
                v-if="isDomainsEnabled"
                size="xs"
                variant="ghost"
                class="h-5.5 px-1.5 text-[13px] text-marker hover:text-ink"
                @click="goToEndpoint(item.endpoint.id)"
              >
                <span>查看入口</span>
                <ArrowUpRight class="h-3 w-3" />
              </Button>
            </div>
            <div class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[12px] text-ink-2">
              <span class="font-mono-num">
                控制面：<strong class="text-ink">{{ formatObservedDays(cert.daysLeft) }}</strong>
              </span>
              <span class="font-mono-num">
                入口观测：<strong :class="item.drift.drifted ? 'text-status-danger' : 'text-ink'">{{ formatObservedDays(item.endpoint.tlsDaysLeft) }}</strong>
              </span>
              <span v-if="item.endpoint.tlsIssuer" class="truncate text-ink-muted">
                观测颁发者：{{ item.endpoint.tlsIssuer }}
              </span>
            </div>
            <p v-if="item.drift.drifted" class="mt-1 text-[12px] text-ink-2">
              {{ item.drift.detail }}
            </p>
          </div>

          <!-- 探针 Nginx 本地证书只读观测 -->
          <div
            v-for="item in observedNginxSites"
            :key="`obs-nginx-${item.hostId}-${item.site.id}`"
            class="rounded-md border px-2.5 py-2 text-[13px]"
            :class="
              item.drift.drifted
                ? item.drift.severity === 'danger'
                  ? 'border-[var(--ll-danger-border)] bg-status-danger-bg/50'
                  : 'border-[var(--ll-warn-border)] bg-status-warn-bg/50'
                : 'border-border/70 bg-muted/15'
            "
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="flex min-w-0 flex-wrap items-center gap-1.5">
                <Server class="h-3 w-3 shrink-0 text-ink-muted" />
                <span class="font-mono-num font-semibold text-ink">{{ item.hostName }} · {{ item.site.name }}</span>
                <Badge variant="outline" size="xs">探针 Nginx 观测</Badge>
                <Badge :variant="driftBadgeVariant(item.drift.severity)" size="xs">
                  {{ item.drift.label }}
                </Badge>
              </div>
              <Button
                v-if="isNginxEnabled"
                size="xs"
                variant="ghost"
                class="h-5.5 px-1.5 text-[13px] text-marker hover:text-ink"
                @click="goToHostNginx(item.hostId, item.site.id)"
              >
                <span>主机站点</span>
                <ArrowUpRight class="h-3 w-3" />
              </Button>
            </div>
            <div class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[12px] text-ink-2">
              <span class="font-mono-num">
                控制面：<strong class="text-ink">{{ formatObservedDays(cert.daysLeft) }}</strong>
              </span>
              <span class="font-mono-num">
                探针观测：<strong :class="item.drift.drifted ? 'text-status-danger' : 'text-ink'">{{ formatObservedDays(item.site.tlsDaysLeft) }}</strong>
              </span>
              <span v-if="item.site.tlsCertDomain" class="font-mono-num text-ink-muted">
                证书主体：{{ item.site.tlsCertDomain }}
              </span>
            </div>
            <p v-if="item.drift.drifted" class="mt-1 text-[12px] text-ink-2">
              {{ item.drift.detail }}
            </p>
          </div>
        </div>
      </section>

      <!-- 审计化 PEM 导出 -->
      <section class="space-y-2.5 rounded-lg border border-border bg-card p-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="inline-flex items-center gap-1.5 font-semibold text-ink">
            <Download class="h-3.5 w-3.5 text-ink-muted" />
            <span>PEM 证书导出（审计留痕 · no-store）</span>
          </span>
          <Badge variant="outline" size="xs">私钥加密落库</Badge>
        </div>

        <p class="text-ink-muted">
          {{ cert.hasCertificate ? '导出私钥或 ZIP 包需二次确认，操作将写入审计。请妥善保管下载的文件。' : '成功签发后才能导出证书和私钥。' }}
        </p>

        <div class="flex flex-wrap items-center gap-2">
          <Button
            size="xs"
            variant="outline"
            :disabled="!cert.hasCertificate || downloadingPart !== null"
            @click="handleDownload('fullchain')"
          >
            <FileText class="h-3 w-3" />
            <span>{{ downloadingPart === 'fullchain' ? '导出中…' : '下载 fullchain.pem' }}</span>
          </Button>

          <Button
            size="xs"
            variant="outline"
            :disabled="!cert.hasCertificate || downloadingPart !== null"
            @click="handleDownload('privkey')"
          >
            <FileKey2 class="h-3 w-3" />
            <span>{{ downloadingPart === 'privkey' ? '导出中…' : '导出 privkey.pem（需确认）' }}</span>
          </Button>

          <Button
            size="xs"
            variant="outline"
            :disabled="!cert.hasCertificate || downloadingPart !== null"
            @click="handleDownload('bundle')"
          >
            <Archive class="h-3 w-3" />
            <span>{{ downloadingPart === 'bundle' ? '打包中…' : '下载打包 ZIP（需确认）' }}</span>
          </Button>
        </div>
      </section>

      <!-- 执行历史 -->
      <section class="space-y-2.5 rounded-lg border border-border bg-card p-3">
        <div class="flex items-center justify-between gap-2">
          <span class="inline-flex items-center gap-1.5 font-semibold text-ink">
            <History class="h-3.5 w-3.5 text-ink-muted" />
            <span>签发与执行历史</span>
            <Badge variant="secondary" size="xs" mono>{{ runs.length }}</Badge>
          </span>
          <Button size="xs" variant="ghost" :disabled="loadingDetail" @click="refreshDetail">
            <RefreshCw class="h-3 w-3" :class="loadingDetail ? 'animate-spin' : ''" />
            <span>刷新详情</span>
          </Button>
        </div>

        <div v-if="runs.length === 0" class="py-4 text-center text-ink-muted">
          {{ loadingDetail ? '正在加载执行记录…' : detailLoadFailed ? '未能加载执行记录' : '暂无执行记录' }}
        </div>

        <div v-else class="space-y-2">
          <div
            v-for="run in runs"
            :key="run.id"
            class="rounded-md border border-border/80 bg-muted/15 p-2.5"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="flex flex-wrap items-center gap-1.5">
                <Badge :variant="runStatusVariant(run.status)" size="xs">
                  {{ runStatusLabel(run.status) }}
                </Badge>
                <span class="font-medium text-ink">{{ runActionLabel(run.action, run.triggerSource) }}</span>
                <Badge
                  v-if="run.actor === 'system:cert-renewer' || run.triggerSource === 'system:cert-renewer'"
                  variant="default"
                  size="xs"
                >
                  自动巡检
                </Badge>
                <Badge v-if="run.targetName" variant="outline" size="xs">
                  {{ run.targetName }}
                </Badge>
                <span class="font-mono-num text-[13px] text-ink-muted">· {{ run.actor }}</span>
              </div>
              <span class="font-mono-num inline-flex items-center gap-1 text-[12px] text-ink-faint">
                <Clock class="h-3 w-3" />
                {{ formatTimeShort(run.startedAt) }}
              </span>
            </div>

            <p class="mt-1 text-[13px] text-ink-2">{{ run.summary }}</p>
            <p v-if="run.errorMessage" class="mt-1 break-words text-[13px] text-status-danger">
              {{ run.errorMessage }}
            </p>

            <div v-if="run.output" class="mt-1.5">
              <button
                type="button"
                class="inline-flex cursor-pointer items-center gap-1 text-[13px] text-ink-muted hover:text-ink"
                :aria-expanded="Boolean(expandedRunIds[run.id])"
                @click="toggleRunOutput(run.id)"
              >
                <ChevronDown v-if="expandedRunIds[run.id]" class="h-3 w-3" />
                <ChevronRight v-else class="h-3 w-3" />
                <span>{{ expandedRunIds[run.id] ? '收起执行日志' : '查看执行日志' }}</span>
              </button>
              <pre
                v-if="expandedRunIds[run.id]"
                class="font-mono-num mt-1.5 max-h-48 overflow-auto whitespace-pre-wrap break-all rounded border border-border bg-card p-2 text-[12px] leading-relaxed text-ink-2"
              >{{ run.output }}</pre>
            </div>
          </div>
        </div>
      </section>
    </div>
  </Sheet>
</template>
