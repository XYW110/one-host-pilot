<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import {
  ArrowUpCircle,
  Check,
  ChevronRight,
  Copy,
  Database,
  ExternalLink,
  Eye,
  EyeOff,
  KeyRound,
  RefreshCw,
  Rocket,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Trash2,
} from 'lucide-vue-next'
import ClaudePermissionsCenter from '@/components/claude/ClaudePermissionsCenter.vue'
import { InkCard } from '@/components/looseleaf'
import { Badge, Button, Dialog, Input, Select } from '@/components/ui'
import { ohpApi } from '@/lib/api'
import { formatFullLocalTime } from '@/components/host/hostFormat'
import { useClaudeStore } from '@/stores/claude'
import { useOnboardingStore } from '@/stores/onboarding'
import { useOpsStore } from '@/stores/ops'
import PluginSearch from './PluginSearch.vue'
import { usePluginStore } from '@/stores/plugins'
import { useThemeStore } from '@/stores/theme'
import { useUpdateStore } from '@/stores/update'
import type { KernelInfoResponse, ThemeSkin } from '@/types/domain'

export type SettingsSection = 'general' | 'security' | 'ai' | 'updates'

function safeReleaseUrl(raw?: string | null): string {
  if (!raw) return ''
  try {
    const u = new URL(raw)
    return u.protocol === 'https:' ? u.href : ''
  } catch {
    return ''
  }
}

const props = defineProps<{
  section: SettingsSection
  kernelInfo: KernelInfoResponse | null
  kernelLoading: boolean
  onboardingReady: boolean
  copiedPubkey: boolean
}>()

const emit = defineEmits<{
  'update:section': [section: SettingsSection]
  'copy-pubkey': []
  'refresh-kernel': []
  'refresh-onboarding': []
  'open-onboarding': []
}>()

const themeStore = useThemeStore()
const onboardingStore = useOnboardingStore()
const opsStore = useOpsStore()
const claudeStore = useClaudeStore()
const updateStore = useUpdateStore()

const pluginStore = usePluginStore()
const activeThemeChoice = themeStore.activeThemeChoice
const onboardingStatus = computed(() => props.onboardingReady ? onboardingStore.status.value : null)
const isDemo = import.meta.env.VITE_DEMO_MODE === 'true'
const claudeConfig = computed(() => claudeStore.config.value)

const NAV_ITEMS = [
  { id: 'general', label: '常规与外观', icon: SlidersHorizontal },
  { id: 'security', label: '安全与凭据', icon: ShieldCheck },
  { id: 'ai', label: 'Claude AI 与权限', icon: Sparkles },
  { id: 'updates', label: '版本与系统', icon: ArrowUpCircle },
] as const

// Only index public labels and aliases, never form fields, credentials or API responses.
interface SettingLink {
  section: SettingsSection
  id: string
  label: string
  keywords: string
}
const SETTINGS_INDEX: SettingLink[] = [
  { section: 'general', id: 'theme', label: '外观主题', keywords: '风格 皮肤 纸墨 手绘 looseleaf geist 极简' },
  { section: 'general', id: 'probe-url', label: '默认探针上报地址', keywords: '主控 IP URL 域名 probe server 安装 接入 探针地址 默认上报地址' },
  { section: 'general', id: 'onboarding', label: '初始化引导', keywords: '向导 首次 接入 onboarding' },
  { section: 'security', id: 'admin-key', label: '管理密钥', keywords: '管理员 登录 修改管理密钥 密码 轮换 admin key .env' },
  { section: 'security', id: 'ssh', label: '主控 SSH 公钥', keywords: '授权 免密 复制公钥命令 主控公钥 SSH公钥' },
  { section: 'ai', id: 'ai', label: 'Claude AI 与权限', keywords: '接口 模型 能力 审批 写权限 急停 命令 目录 白名单 API Key' },
  { section: 'updates', id: 'master', label: '控制面版本', keywords: '主控 更新 升级 部署 release' },
  { section: 'updates', id: 'probes', label: '受管主机探针', keywords: '升级 更新 批量 SSH probe' },
  { section: 'updates', id: 'retention', label: '数据保留与存储', keywords: '历史采样 天数 过期 自动清理 数据库 磁盘 快照 监控' },
  { section: 'updates', id: 'runtime', label: '运行信息', keywords: '内核 服务 监听地址 端口 心跳 上报间隔 旧样本 断联 阈值 架构 amd64 arm64' },
]
const query = ref('')
const matches = computed(() => {
  const terms = query.value.toLowerCase().trim().split(/\s+/)
  return SETTINGS_INDEX.filter((item) => {
    const group = NAV_ITEMS.find((nav) => nav.id === item.section)
    const text = `${group?.label} ${item.label} ${item.keywords}`.toLowerCase()
    return terms.every((term) => text.includes(term))
  })
})

async function locateSetting(item?: SettingLink) {
  if (!item) return
  query.value = ''
  emit('update:section', item.section)
  await nextTick()
  const target = document.getElementById(`setting-${item.id}`)
  if (!target) return
  if (target instanceof HTMLDetailsElement) target.open = true
  target.focus({ preventScroll: true })
  target.scrollIntoView({ block: 'nearest' })
}

const THEME_OPTIONS: Array<{ id: ThemeSkin; name: string }> = [
  { id: 'geist', name: 'Geist 极简' },
  { id: 'looseleaf', name: '纸墨手绘' },
]

// ==================== Group 1: 常规与外观 ====================
const probeUrlDraft = ref('')
const probeUrlTouched = ref(false)
const probeUrlSaving = ref(false)
const probeUrlError = ref<string | null>(null)

watch(
  () => onboardingStatus.value,
  (st) => {
    if (!st || probeUrlTouched.value) return
    probeUrlDraft.value = st.probeServerUrl || st.envProbeServerUrl || ''
  },
  { immediate: true },
)

async function handleSaveProbeServerUrl() {
  probeUrlError.value = null
  const clean = probeUrlDraft.value.trim().replace(/\/+$/, '')
  if (!clean) {
    probeUrlError.value = '请填写默认探针上报地址（如 http://203.0.113.10:19114）。'
    return
  }
  if (clean.toLowerCase().includes('your-master-ip')) {
    probeUrlError.value = '请将占位地址 your-master-ip 替换为实际可访问的主控 IP 或域名。'
    return
  }
  try {
    const parsed = new URL(clean)
    if ((parsed.protocol !== 'http:' && parsed.protocol !== 'https:') || !parsed.hostname) {
      probeUrlError.value = '探针上报地址需以 http:// 或 https:// 开头且包含有效主机名。'
      return
    }
  } catch {
    probeUrlError.value = '探针上报地址格式无效，请检查协议与端口。'
    return
  }

  probeUrlSaving.value = true
  try {
    const updated = await onboardingStore.updateConfig({ probeServerUrl: clean })
    probeUrlDraft.value = updated.probeServerUrl || clean
    probeUrlTouched.value = false
    opsStore.setFeedback('success', '默认探针上报地址已更新')
    emit('refresh-kernel')
  } catch (err) {
    probeUrlError.value = err instanceof Error ? err.message : '保存探针上报地址失败'
  } finally {
    probeUrlSaving.value = false
  }
}

// ==================== Group 2: 安全与凭据 ====================
const adminKeyFormOpen = ref(false)
const currentAdminKeyDraft = ref('')
const newAdminKeyDraft = ref('')
const confirmAdminKeyDraft = ref('')
const showCurrentAdminKey = ref(false)
const showNewAdminKey = ref(false)
const adminKeySaving = ref(false)
const adminKeyError = ref<string | null>(null)

const adminKeySourceLabel = computed(() => {
  const src = onboardingStatus.value?.adminKeySource
  if (src === 'db') return '数据库自定义'
  if (src === 'none') return '已关闭'
  if (src === 'env') return '.env 密钥'
  return '来源未知'
})

const masterPubkeyPreview = computed(() => {
  const raw = props.kernelInfo?.masterPublicKey?.trim() ?? ''
  if (!raw) return ''
  if (raw.length <= 68) return raw
  return `${raw.slice(0, 36)}…${raw.slice(-24)}`
})

function closeAdminKeyForm() {
  adminKeyFormOpen.value = false
  showCurrentAdminKey.value = false
  showNewAdminKey.value = false
  adminKeyError.value = null
  currentAdminKeyDraft.value = ''
  newAdminKeyDraft.value = ''
  confirmAdminKeyDraft.value = ''
}

watch(() => props.section, () => {
  query.value = ''
  closeAdminKeyForm()
})

async function handleRotateAdminKey() {
  adminKeyError.value = null
  const cur = currentAdminKeyDraft.value.trim()
  const next = newAdminKeyDraft.value.trim()
  const confirm = confirmAdminKeyDraft.value.trim()

  if (onboardingStatus.value?.adminKeySource !== 'none' && !cur) {
    adminKeyError.value = '请输入当前生效的管理密钥以验证身份。'
    return
  }
  if (next.length < 8) {
    adminKeyError.value = '新管理密钥长度不能少于 8 位。'
    return
  }
  if (next.length > 256) {
    adminKeyError.value = '新管理密钥长度不能超过 256 位。'
    return
  }
  if (next !== confirm) {
    adminKeyError.value = '两次输入的新管理密钥不一致，请重新核对。'
    return
  }

  adminKeySaving.value = true
  try {
    await onboardingStore.updateConfig({
      ...(cur ? { currentAdminKey: cur } : {}),
      newAdminKey: next,
    })
    closeAdminKeyForm()
    if (isDemo) opsStore.setFeedback('warn', '演示模式不会更改管理密钥。')
    else opsStore.setFeedback('success', '管理密钥已更新，当前浏览器会话已自动刷新。')
  } catch (err) {
    adminKeyError.value = err instanceof Error ? err.message : '修改管理密钥失败'
  } finally {
    adminKeySaving.value = false
  }
}

// ==================== Group 4: 版本与系统 ====================
const updateInfo = updateStore.updateInfo
const checkError = computed(() => updateStore.checkRequestError.value || updateInfo.value?.checkError)
const masterUpToDate = computed(() => {
  const info = updateInfo.value
  return info?.currentVersion && info.latestVersion && !info.hasUpdate &&
    !info.checkDisabled && !checkError.value && !updateStore.isChecking.value
})
const masterVersion = computed(() => updateInfo.value?.currentVersion || props.kernelInfo?.version)
const eligibleBatchProbeCount = computed(
  () => updateStore.outdatedProbes.value.filter((h) => h.sshConfigured).length,
)

const kernelArchSummary = computed(() => {
  const artifacts = props.kernelInfo?.availableArtifacts ?? []
  const archs: string[] = []
  if (artifacts.some((a) => a.includes('amd64'))) archs.push('amd64')
  if (artifacts.some((a) => a.includes('arm64'))) archs.push('arm64')
  return archs.length > 0 ? archs.join(' / ') : '暂无信息'
})

function handleBatchUpgradeProbes() {
  const targets = updateStore.outdatedProbes.value.filter((h) => h.sshConfigured)
  if (targets.length === 0) return
  const targetVer = updateStore.updateInfo.value?.embeddedProbeVersion || ''
  opsStore.requestConfirm({
    title: `一键升级 ${targets.length} 台主机探针`,
    description: `将通过主控 SSH 依次在 ${targets.map((h) => h.hostName).join('、')} 上执行 --upgrade-only，把探针升级至 v${targetVer}。`,
    riskLevel: 'medium',
    targetType: 'system',
    targetLabel: `${targets.length} 台主机探针`,
    actionCode: 'probe_remote_upgrade',
    confirmButtonText: '确认批量升级',
    commandPreview: 'install-probe.sh --upgrade-only',
    impactSummary:
      '仅替换探针二进制并平滑重启 ohp-probe.service，保留既有 /etc/ohp/probe.env 与认证密钥，不触发凭据轮换。',
    execute: async () => {
      await updateStore.upgradeAllEligibleProbes()
    },
  })
}

// ==================== Group 4b: 数据保留与存储 ====================
const BASE_RETENTION_OPTIONS = [
  { value: '7', label: '7 天（小盘推荐）' },
  { value: '14', label: '14 天' },
  { value: '30', label: '30 天（默认）' },
  { value: '90', label: '90 天' },
  { value: '180', label: '180 天' },
  { value: '365', label: '365 天' },
  { value: '0', label: '不自动清理（永久保留）' },
]

const retentionDraft = ref('')
const retentionTouched = ref(false)
const retentionSaving = ref(false)
const retentionFeedback = ref<string | null>(null)
const retentionError = ref<string | null>(null)
const pruneDialogOpen = ref(false)
const pruningSnapshots = ref(false)

watch(
  () => props.kernelInfo?.metricRetentionDays,
  (days) => {
    if (typeof days !== 'number' || retentionTouched.value) return
    retentionDraft.value = String(days)
  },
  { immediate: true },
)

const retentionSelectOptions = computed(() => {
  const cur = props.kernelInfo?.metricRetentionDays
  if (
    typeof cur === 'number' &&
    !BASE_RETENTION_OPTIONS.some((opt) => opt.value === String(cur))
  ) {
    return [
      ...BASE_RETENTION_OPTIONS,
      { value: String(cur), label: `${cur} 天（当前自定义）` },
    ]
  }
  return BASE_RETENTION_OPTIONS
})

const effectiveRetentionDays = computed(() => props.kernelInfo?.metricRetentionDays)

const retentionDirty = computed(
  () => retentionTouched.value && String(effectiveRetentionDays.value) !== retentionDraft.value,
)

function formatStorageBytes(bytes: number | undefined): string {
  if (typeof bytes !== 'number' || !Number.isFinite(bytes) || bytes < 0) return '—'
  const n = bytes
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  if (n < 1024 * 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MB`
  return `${(n / (1024 * 1024 * 1024)).toFixed(2)} GB`
}

async function handleSaveMetricRetention() {
  retentionError.value = null
  retentionFeedback.value = null
  if (!props.kernelInfo || props.kernelLoading || retentionSaving.value || pruningSnapshots.value) return
  const days = Number.parseInt(retentionDraft.value, 10)
  if (!Number.isInteger(days) || days < 0 || days > 3650) {
    retentionError.value = '保留天数需为 0 到 3650 之间的整数。'
    return
  }
  retentionSaving.value = true
  try {
    const resp = await ohpApi.updateMetricRetention(days)
    if (resp.auditLog) {
      opsStore.upsertAuditLogLocal(resp.auditLog)
    }
    retentionTouched.value = false
    retentionDraft.value = String(resp.metricRetentionDays)
    retentionFeedback.value =
      resp.metricRetentionDays === 0
        ? '已关闭历史采样自动清理。'
        : `已保存：历史采样保留 ${resp.metricRetentionDays} 天（每小时自动分批清理）。`
    opsStore.setFeedback('success', retentionFeedback.value)
    emit('refresh-kernel')
  } catch (err) {
    retentionError.value = err instanceof Error ? err.message : '保存采样保留策略失败'
  } finally {
    retentionSaving.value = false
  }
}

async function handleConfirmPruneSnapshots() {
  retentionError.value = null
  retentionFeedback.value = null
  if (!effectiveRetentionDays.value || props.kernelLoading || retentionDirty.value || retentionSaving.value || pruningSnapshots.value) return
  pruningSnapshots.value = true
  try {
    const resp = await ohpApi.pruneMetricSnapshots(true)
    if (resp.auditLog) {
      opsStore.upsertAuditLogLocal(resp.auditLog)
    }
    pruneDialogOpen.value = false
    retentionFeedback.value =
      resp.deletedRows > 0
        ? `已清理 ${resp.deletedRows.toLocaleString()} 条过期采样，当前剩余 ${resp.metricSnapshotRows.toLocaleString()} 条（数据库 ${formatStorageBytes(resp.databaseSizeBytes)}）。`
        : `当前暂无超过 ${resp.retentionDays} 天的过期采样（共 ${resp.metricSnapshotRows.toLocaleString()} 条）。`
    opsStore.setFeedback('success', retentionFeedback.value)
    emit('refresh-kernel')
  } catch (err) {
    pruneDialogOpen.value = false
    retentionError.value = err instanceof Error ? err.message : '清理过期采样失败'
  } finally {
    pruningSnapshots.value = false
  }
}
</script>

<template>
  <div class="settings-layout text-[13px] text-ink">
    <aside class="settings-nav space-y-3">
      <PluginSearch
        v-model="query"
        label="搜索设置项"
        placeholder="搜索设置项"
        @submit="locateSetting(matches[0])"
      />
      <nav v-if="query.trim()" aria-label="设置搜索结果" class="space-y-1">
        <p v-if="!matches.length" role="status" class="text-ink-muted">没有匹配的设置项，请尝试其他关键词。</p>
        <button
          v-for="item in matches"
          :key="item.id"
          type="button"
          class="flex w-full cursor-pointer items-center justify-between gap-1 rounded-md px-2 text-left hover:bg-surface-hover"
          @click="locateSetting(item)"
        >
          {{ item.label }}<ChevronRight :size="15" class="shrink-0 text-ink-muted" />
        </button>
      </nav>
      <nav v-else aria-label="系统设置分类" class="settings-groups grid gap-1.5">
        <button
          v-for="item in NAV_ITEMS"
          :key="item.id"
          type="button"
          :aria-current="section === item.id ? 'page' : undefined"
          class="flex w-full cursor-pointer items-center gap-2 rounded-md border px-2.5 text-left transition-colors"
          :class="section === item.id
            ? 'border-border bg-muted font-semibold text-ink'
            : 'border-transparent text-ink-2 hover:bg-surface-hover hover:text-ink'"
          @click="emit('update:section', item.id)"
        >
          <component :is="item.icon" :size="16" class="shrink-0" aria-hidden="true" />
          <span class="flex-1">{{ item.label }}</span>
          <span
            v-if="item.id === 'ai' && claudeConfig?.globalWriteKillSwitch"
            class="size-2 shrink-0 rounded-full bg-status-danger"
            title="写权限已急停"
          />
          <span
            v-else-if="item.id === 'ai' && claudeConfig?.configured"
            class="size-2 shrink-0 rounded-full bg-status-ok"
            title="已配置接口"
          />
          <span
            v-else-if="item.id === 'updates' && updateStore.hasAnyUpdate.value"
            class="size-2 shrink-0 rounded-full bg-status-warn"
            title="发现系统或探针更新"
          />
        </button>
      </nav>
    </aside>

    <div class="min-w-0 space-y-3" :class="section === 'ai' ? 'max-w-4xl' : 'settings-content max-w-[850px]'">
      <div
        v-if="(section === 'general' || section === 'security') && !onboardingReady"
        class="flex flex-wrap items-center justify-between gap-2 rounded-md bg-muted px-3 py-2 text-ink-2"
        role="status"
      >
        <span v-if="onboardingStore.loading.value">正在读取设置…</span>
        <template v-else>
          <span>暂时无法读取初始化设置。</span>
          <Button @click="emit('refresh-onboarding')">重新加载</Button>
        </template>
      </div>

      <section v-if="section === 'general'" aria-labelledby="settings-general-heading" class="space-y-3">
        <h2 id="settings-general-heading" class="font-hand text-[16px] font-semibold">常规与外观</h2>
        <InkCard seed="settings-group-general" density="crisp" padding="none">
          <div class="divide-y divide-border">
            <div id="setting-theme" tabindex="-1" class="setting-row split-row">
              <div>
                <h3>外观主题</h3>
                <Button
                  v-if="!pluginStore.hasHydrated.value && pluginStore.syncError.value"
                  variant="ghost"
                  :disabled="pluginStore.isHydrating.value"
                  @click="pluginStore.hydratePlugins()"
                >同步失败，点击重试</Button>
              </div>
              <div role="group" aria-label="外观主题选择" class="flex flex-wrap items-center gap-2">
                <Button
                  v-for="opt in THEME_OPTIONS"
                  :key="opt.id"
                  :aria-pressed="activeThemeChoice === opt.id"
                  :variant="activeThemeChoice === opt.id ? 'default' : 'outline'"
                  :disabled="!pluginStore.hasHydrated.value || pluginStore.isSaving('looseleaf-theme') || pluginStore.isHydrating.value"
                  @click="themeStore.selectTheme(opt.id)"
                >
                  <Check v-if="activeThemeChoice === opt.id" :size="15" />{{ opt.name }}
                </Button>
              </div>
            </div>

            <div id="setting-probe-url" tabindex="-1" class="setting-row space-y-2.5">
              <div class="flex flex-wrap items-center gap-2">
                <h3><label for="settings-probe-url">默认探针上报地址</label></h3>
                <Badge v-if="onboardingStatus?.probeServerUrlIsPlaceholder" variant="warn">待配置</Badge>
                <span class="text-ink-muted">新增远端主机时自动填入</span>
              </div>
              <div class="flex items-center gap-2">
                <Input
                  id="settings-probe-url"
                  v-model="probeUrlDraft"
                  mono
                  class="min-w-0 flex-1"
                  :disabled="probeUrlSaving || !onboardingReady"
                  placeholder="http://203.0.113.10:19114"
                  @input="probeUrlTouched = true; probeUrlError = null"
                />
                <Button
                  :loading="probeUrlSaving"
                  :disabled="!onboardingReady || onboardingStore.saving.value"
                  variant="default"
                  @click="handleSaveProbeServerUrl"
                >
                  {{ probeUrlSaving ? '保存中…' : '保存地址' }}
                </Button>
              </div>
              <p v-if="probeUrlError" role="alert" class="text-status-danger">{{ probeUrlError }}</p>
            </div>

            <div id="setting-onboarding" tabindex="-1" class="setting-row split-row">
              <div class="setting-copy">
                <div class="flex flex-wrap items-center gap-2">
                  <h3>初始化引导</h3>
                  <Badge v-if="onboardingStatus" :variant="onboardingStatus.completed ? 'ok' : 'warn'">
                    {{ onboardingStatus.completed ? '已完成' : '未完成' }}
                  </Badge>
                </div>
                <p>以浏览模式查看接入步骤，不影响现有数据。</p>
              </div>
              <Button @click="emit('open-onboarding')"><Rocket :size="15" />重新打开引导</Button>
            </div>
          </div>
        </InkCard>
      </section>

      <section v-else-if="section === 'security'" aria-labelledby="settings-security-heading" class="space-y-3">
        <h2 id="settings-security-heading" class="font-hand text-[16px] font-semibold">安全与凭据</h2>
        <InkCard seed="settings-group-security" density="crisp" padding="none">
          <div class="divide-y divide-border">
            <div id="setting-admin-key" tabindex="-1" class="setting-row space-y-3">
              <div class="split-row">
                <div class="setting-copy">
                  <div class="flex flex-wrap items-center gap-2">
                    <h3>管理密钥</h3>
                    <Badge v-if="onboardingStatus" :variant="onboardingStatus.adminKeySource === 'db' ? 'ok' : 'secondary'">
                      {{ adminKeySourceLabel }}
                    </Badge>
                  </div>
                  <p v-if="onboardingStatus?.adminKeyUpdatedAt">
                    数据库密钥更新于 {{ formatFullLocalTime(onboardingStatus.adminKeyUpdatedAt) }}
                  </p>
                  <p v-else>用于登录主控面板和调用管理接口。</p>
                </div>
                <Button
                  :aria-expanded="adminKeyFormOpen"
                  :disabled="!onboardingReady || adminKeySaving"
                  @click="adminKeyFormOpen ? closeAdminKeyForm() : (adminKeyFormOpen = true)"
                >
                  <KeyRound :size="15" />{{ adminKeyFormOpen ? '收起' : '修改管理密钥' }}
                </Button>
              </div>
              <div v-if="adminKeyFormOpen" class="space-y-3 rounded-md border border-border bg-muted/30 p-3">
                <p v-if="isDemo" class="text-status-warn">演示模式不会更改管理密钥。请勿输入真实密钥。</p>
                <div v-if="onboardingStatus?.adminKeySource !== 'none'" class="space-y-1.5">
                  <label for="settings-cur-key" class="block font-medium">当前管理密钥</label>
                  <div class="relative">
                    <Input
                      id="settings-cur-key"
                      v-model="currentAdminKeyDraft"
                      :type="showCurrentAdminKey ? 'text' : 'password'"
                      :disabled="adminKeySaving"
                      class="font-mono-num pr-[44px]"
                      autocomplete="current-password"
                      placeholder="输入当前生效的管理密钥"
                    />
                    <button
                      type="button"
                      class="reveal-key"
                      :aria-label="showCurrentAdminKey ? '隐藏当前管理密钥' : '显示当前管理密钥'"
                      @click="showCurrentAdminKey = !showCurrentAdminKey"
                    >
                      <EyeOff v-if="showCurrentAdminKey" :size="16" /><Eye v-else :size="16" />
                    </button>
                  </div>
                </div>
                <div class="grid grid-cols-[repeat(auto-fit,minmax(min(100%,210px),1fr))] gap-3">
                  <div class="space-y-1.5">
                    <label for="settings-new-key" class="block font-medium">新管理密钥（8–256 位）</label>
                    <div class="relative">
                      <Input
                        id="settings-new-key"
                        v-model="newAdminKeyDraft"
                        :type="showNewAdminKey ? 'text' : 'password'"
                        :disabled="adminKeySaving"
                        class="font-mono-num pr-[44px]"
                        autocomplete="new-password"
                        placeholder="输入新管理密钥"
                      />
                      <button
                        type="button"
                        class="reveal-key"
                        :aria-label="showNewAdminKey ? '隐藏新管理密钥和确认输入' : '显示新管理密钥和确认输入'"
                        @click="showNewAdminKey = !showNewAdminKey"
                      >
                        <EyeOff v-if="showNewAdminKey" :size="16" /><Eye v-else :size="16" />
                      </button>
                    </div>
                  </div>
                  <div class="space-y-1.5">
                    <label for="settings-confirm-key" class="block font-medium">确认新管理密钥</label>
                    <Input
                      id="settings-confirm-key"
                      v-model="confirmAdminKeyDraft"
                      :type="showNewAdminKey ? 'text' : 'password'"
                      :disabled="adminKeySaving"
                      class="font-mono-num"
                      autocomplete="new-password"
                      placeholder="再次输入新密钥"
                    />
                  </div>
                </div>
                <p class="leading-relaxed text-ink-muted">
                  新密钥以 PBKDF2-SHA256 哈希存入数据库。保存后刷新当前会话，默认优先使用数据库密钥。
                  如需紧急回退，可在 <code>.env</code> 中设置 <code class="break-all">OHP_FORCE_ENV_ADMIN_KEY=true</code>。
                </p>
                <p v-if="adminKeyError" role="alert" class="text-status-danger">{{ adminKeyError }}</p>
                <div class="flex flex-wrap items-center justify-end gap-2">
                  <Button variant="ghost" :disabled="adminKeySaving" @click="closeAdminKeyForm">取消</Button>
                  <Button
                    variant="default"
                    :loading="adminKeySaving"
                    :disabled="!onboardingReady || onboardingStore.saving.value"
                    @click="handleRotateAdminKey"
                  >
                    {{ adminKeySaving ? '保存中…' : '保存新密钥' }}
                  </Button>
                </div>
              </div>
            </div>

            <div id="setting-ssh" tabindex="-1" class="setting-row split-row">
              <div class="setting-copy">
                <h3>主控 SSH 公钥</h3>
                <p v-if="masterPubkeyPreview" class="font-mono-num break-all" :title="kernelInfo?.masterPublicKey">
                  {{ masterPubkeyPreview }}
                </p>
                <p v-else-if="kernelLoading">正在读取公钥…</p>
                <p v-else>暂未获取到公钥。</p>
              </div>
              <Button v-if="kernelInfo?.addPubkeyCommand" :variant="copiedPubkey ? 'default' : 'outline'" @click="emit('copy-pubkey')">
                <Check v-if="copiedPubkey" :size="15" /><Copy v-else :size="15" />
                {{ copiedPubkey ? '已复制' : '复制公钥命令' }}
              </Button>
              <Button v-else :disabled="kernelLoading" @click="emit('refresh-kernel')">重新获取</Button>
            </div>
          </div>
        </InkCard>
      </section>

      <!-- ==================== Group 3: Claude AI 与权限 ==================== -->
      <section
        v-else-if="section === 'ai'"
        id="claude"
        aria-labelledby="settings-ai-heading"
        class="scroll-mt-16 space-y-3"
      >
        <div id="setting-ai" tabindex="-1" class="setting-row">
          <h2 id="settings-ai-heading" class="font-hand text-[16px] font-semibold tracking-tight text-ink">
            Claude AI 与权限
          </h2>
          <p class="mt-0.5 text-[13px] text-ink-muted">
            模型接口、能力权限矩阵与命令 / 目录白名单管理
          </p>
        </div>

        <ClaudePermissionsCenter />
      </section>

      <section v-else aria-labelledby="settings-updates-heading" class="space-y-3">
        <div class="split-row">
          <h2 id="settings-updates-heading" class="font-hand text-[16px] font-semibold">版本与系统</h2>
          <Button :disabled="updateStore.isChecking.value" @click="updateStore.checkUpdates(true)">
            <RefreshCw :size="15" :class="{ 'animate-spin': updateStore.isChecking.value }" />
            {{ updateStore.isChecking.value ? '检查中…' : '检查更新' }}
          </Button>
        </div>
        <InkCard seed="settings-group-updates" density="crisp" padding="none">
          <div class="divide-y divide-border">
            <div id="setting-master" tabindex="-1" class="setting-row space-y-2">
              <div class="split-row">
                <div class="setting-copy">
                  <div class="flex flex-wrap items-center gap-2">
                    <h3>控制面版本</h3>
                    <span v-if="masterVersion" class="font-mono-num">v{{ masterVersion }}</span>
                    <Badge v-if="updateStore.hasMasterUpdate.value && updateInfo?.latestVersion" variant="warn">
                      可更新至 v{{ updateInfo.latestVersion }}
                    </Badge>
                    <Badge v-else-if="masterUpToDate" variant="ok">已是最新</Badge>
                  </div>
                  <p v-if="updateInfo?.checkedAt && !checkError && !updateInfo.checkDisabled">
                    检查于 {{ formatFullLocalTime(updateInfo.checkedAt) }}
                  </p>
                </div>
                <div class="flex flex-wrap items-center gap-3">
                  <a
                    v-if="safeReleaseUrl(updateInfo?.releaseUrl)"
                    :href="safeReleaseUrl(updateInfo?.releaseUrl)"
                    target="_blank"
                    rel="noopener noreferrer"
                    class="inline-flex items-center gap-1 text-ink-muted hover:text-ink"
                  >
                    Release 说明<ExternalLink :size="14" />
                  </a>
                  <Button
                    :variant="updateStore.hasMasterUpdate.value ? 'default' : 'outline'"
                    @click="updateStore.openMasterUpdateDialog()"
                  >
                    {{ updateInfo?.canSelfUpgrade ? '一键更新 / 部署' : '手动更新说明' }}
                  </Button>
                </div>
              </div>
              <p v-if="checkError" role="alert" class="text-status-warn">
                版本检查暂不可用：{{ checkError }}<span v-if="updateStore.checkRequestError.value && updateInfo">。当前显示上次检查结果。</span>
              </p>
              <p v-else-if="updateInfo?.checkDisabled" class="text-ink-muted">
                已关闭联网检查（<code class="break-all">OHP_UPDATE_CHECK_DISABLED</code>），仍可查看手动更新说明。
              </p>
            </div>

            <div id="setting-probes" tabindex="-1" class="setting-row space-y-2.5">
              <div class="split-row">
                <div class="setting-copy">
                  <div class="flex flex-wrap items-center gap-2">
                    <h3>受管主机探针</h3>
                    <span v-if="updateInfo?.embeddedProbeVersion" class="font-mono-num text-ink-muted">
                      内置 v{{ updateInfo.embeddedProbeVersion }}
                    </span>
                  </div>
                  <p v-if="updateStore.outdatedProbeCount.value">{{ updateStore.outdatedProbeCount.value }} 台可升级，批量升级仅包含已配置 SSH 的主机。</p>
                  <p v-else-if="updateStore.isChecking.value">正在检查探针版本…</p>
                  <p v-else-if="updateInfo?.embeddedProbeVersion && !updateStore.checkRequestError.value">本次检查未列出待升级探针。</p>
                  <p v-else>暂未获取到探针版本信息。</p>
                </div>
                <Button
                  v-if="eligibleBatchProbeCount > 0"
                  variant="default"
                  :loading="updateStore.batchUpgradingProbes.value"
                  :disabled="updateStore.isChecking.value"
                  @click="handleBatchUpgradeProbes"
                >
                  {{ updateStore.batchUpgradingProbes.value ? '批量升级中…' : `批量升级 (${eligibleBatchProbeCount})` }}
                </Button>
              </div>
              <ul v-if="updateStore.outdatedProbeCount.value" class="max-h-[240px] divide-y divide-border overflow-y-auto rounded-md border border-border">
                <li
                  v-for="host in updateStore.outdatedProbes.value"
                  :key="host.hostId"
                  class="flex flex-wrap items-center justify-between gap-2 bg-muted/20 px-3 py-2"
                >
                  <div class="min-w-0 flex-1">
                    <span class="font-medium break-words">{{ host.hostName }}</span>
                    <p class="font-mono-num text-ink-muted">
                      {{ host.currentVersion || '版本未知' }} → v{{ host.targetVersion }}
                    </p>
                  </div>
                  <Button
                    :loading="updateStore.isProbeUpgrading(host.hostId)"
                    :disabled="updateStore.batchUpgradingProbes.value"
                    :aria-label="`升级 ${host.hostName} 的探针`"
                    @click="updateStore.openProbeUpgradeDialog(host)"
                  >
                    {{ updateStore.isProbeUpgrading(host.hostId) ? '升级中…' : host.sshConfigured ? 'SSH 升级' : '手动升级' }}
                  </Button>
                </li>
              </ul>
            </div>
          </div>
        </InkCard>

        <InkCard seed="settings-group-retention" density="crisp" padding="none">
          <div id="setting-retention" tabindex="-1" class="setting-row space-y-3">
            <div class="flex flex-wrap items-center gap-2">
              <Database :size="16" class="text-ink-muted" aria-hidden="true" />
              <h3>数据保留与存储</h3>
              <Badge v-if="kernelInfo?.metricRetentionSource === 'db'" variant="secondary">界面自定义</Badge>
              <Badge v-else-if="kernelInfo?.metricRetentionSource === 'env'" variant="outline">环境变量默认</Badge>
            </div>
            <template v-if="kernelInfo && effectiveRetentionDays !== undefined">
              <p class="flex flex-wrap gap-x-4 gap-y-1 text-ink-2">
                <span>数据库 {{ formatStorageBytes(kernelInfo.databaseSizeBytes) }}</span>
                <span>历史采样表 {{ formatStorageBytes(kernelInfo.metricTableSizeBytes) }}（{{ kernelInfo.metricSnapshotRows.toLocaleString() }} 条）</span>
              </p>
              <div class="split-row">
                <div class="setting-copy">
                  <h4 class="font-medium">历史采样保留天数</h4>
                  <p v-if="effectiveRetentionDays > 0">当前保留 {{ effectiveRetentionDays }} 天，每小时分批清理。每台主机始终保留最新快照。</p>
                  <p v-else>当前已关闭自动清理，历史采样永久保留。</p>
                </div>
                <div class="flex w-full min-w-0 items-center gap-2 sm:w-auto">
                  <Select
                    :model-value="retentionDraft"
                    :options="retentionSelectOptions"
                    size="default"
                    aria-label="选择历史采样保留天数"
                    class="min-w-0 flex-1 sm:w-[200px]"
                    content-class="[&_[role=option]]:min-h-[40px] [&_[role=option]]:text-[13px]"
                    :disabled="kernelLoading || retentionSaving || pruningSnapshots"
                    @update:model-value="
                      (val) => {
                        retentionDraft = val
                        retentionTouched = true
                        retentionError = null
                        retentionFeedback = null
                      }
                    "
                  />
                  <Button
                    :disabled="!retentionDirty || kernelLoading || pruningSnapshots"
                    :loading="retentionSaving"
                    variant="default"
                    @click="handleSaveMetricRetention"
                  >保存</Button>
                </div>
              </div>
              <div class="split-row border-t border-border pt-2">
                <div class="setting-copy" role="status">
                  <span v-if="retentionError" class="text-status-danger">{{ retentionError }}</span>
                  <span v-else-if="retentionFeedback" class="text-status-ok">{{ retentionFeedback }}</span>
                  <span v-else-if="retentionDirty" class="text-ink-muted">保留天数尚未保存。</span>
                </div>
                <Button
                  variant="destructive-outline"
                  :disabled="kernelLoading || effectiveRetentionDays <= 0 || retentionSaving || retentionDirty"
                  :loading="pruningSnapshots"
                  @click="pruneDialogOpen = true"
                >
                  <Trash2 v-if="!pruningSnapshots" :size="15" />{{ pruningSnapshots ? '清理中…' : '立即清理过期采样' }}
                </Button>
              </div>
            </template>
            <div v-else class="split-row text-ink-muted" role="status">
              <span>{{ kernelLoading ? '正在读取运行信息…' : '暂未获取到数据保留策略与运行信息。' }}</span>
              <Button v-if="!kernelLoading" @click="emit('refresh-kernel')">重新加载</Button>
            </div>
          </div>
        </InkCard>

        <Dialog
          v-if="kernelInfo && effectiveRetentionDays"
          v-model:open="pruneDialogOpen"
          title="确认清理过期历史采样"
          :description="`将立即删除超过 ${effectiveRetentionDays} 天的历史监控采样记录。每台主机的最新快照会始终保留，断联主机状态不受影响。`"
          tone="warn"
          size="sm"
          confirm-text="确认清理"
          :confirm-disabled="kernelLoading || retentionSaving || retentionDirty"
          :confirm-loading="pruningSnapshots"
          :prevent-close="pruningSnapshots"
          class="[&_p]:text-[13px] [&_button]:min-h-[42px] [&_button]:min-w-[42px] [&_button]:text-[13px]"
          audit-note="该操作将写入系统操作记录。"
          @confirm="handleConfirmPruneSnapshots"
        >
          <p>历史采样表共 {{ kernelInfo.metricSnapshotRows.toLocaleString() }} 条，占 {{ formatStorageBytes(kernelInfo.metricTableSizeBytes) }}。清理按小批次执行，不会中断探针上报或面板访问。</p>
        </Dialog>

        <details id="setting-runtime" tabindex="-1" class="rounded-md border border-border bg-card px-4">
          <summary class="min-h-[44px] cursor-pointer py-3 text-[14px] font-medium">运行信息</summary>
          <dl v-if="kernelInfo" class="grid grid-cols-[repeat(auto-fit,minmax(min(100%,165px),1fr))] gap-3 pb-4">
            <div>
              <dt class="text-ink-muted">服务监听地址</dt>
              <dd class="font-mono-num break-all">{{ kernelInfo.listenAddr || '—' }}</dd>
            </div>
            <div>
              <dt class="text-ink-muted">心跳 · 旧样本 · 断联</dt>
              <dd class="font-mono-num">{{ kernelInfo.reportIntervalSec }}s · {{ kernelInfo.staleThresholdSec }}s · {{ kernelInfo.disconnectThresholdSec }}s</dd>
            </div>
            <div>
              <dt class="text-ink-muted">探针包架构</dt>
              <dd class="font-mono-num">{{ kernelArchSummary }}</dd>
            </div>
          </dl>
          <p v-else class="pb-4 text-ink-muted">{{ kernelLoading ? '正在读取运行信息…' : '暂未获取到服务运行信息。' }}</p>
        </details>
      </section>
    </div>
  </div>
</template>

<style scoped>
.settings-layout {
  display: grid; grid-template-columns: 210px minmax(0, 1fr); align-items: start; gap: 24px;
}
.settings-nav { position: sticky; top: 60px; }
.settings-nav button { min-height: 42px; }
.settings-groups [aria-current] { box-shadow: inset 3px 0 var(--ll-marker); }
.settings-content { overflow-wrap: anywhere; }
.settings-content .setting-row { padding: 17px 18px; }
.settings-content h3 { font-size: 14px; font-weight: 600; }
.split-row { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 12px; }
.setting-copy { flex: 1 1 225px; min-width: 0; }
.setting-copy p { margin-top: 4px; color: var(--ll-ink-muted); line-height: 1.55; }
.setting-row, #setting-runtime { scroll-margin-block: 68px 12px; }
.setting-row:focus, #setting-runtime:focus {
  outline: 2px solid var(--ll-marker); outline-offset: -4px; border-radius: var(--radius);
}
.settings-content :deep(button), .settings-content :deep(input), .settings-content a {
  min-height: 36px; font-size: 13px;
}
.reveal-key {
  position: absolute; inset: 0 0 0 auto; width: 42px; cursor: pointer;
  display: grid; place-items: center; color: var(--ll-ink-muted);
}
.reveal-key:hover { color: var(--ll-ink); }
@container plugins (max-width: 760px) {
  .settings-layout { grid-template-columns: minmax(0, 1fr); gap: 14px; }
  .settings-nav { position: static; }
  .settings-groups { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .settings-groups button { padding: 4px 7px; gap: 5px; }
  #settings-general-heading, #settings-security-heading {
    position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%);
  }
  .settings-content .setting-row { padding: 14px; }
  .settings-content :deep(button), .settings-content :deep(input), .settings-content a { min-height: 42px; }
  .split-row { gap: 9px; }
}
@container plugins (max-width: 365px) {
  .settings-groups svg { display: none; }
}
</style>
