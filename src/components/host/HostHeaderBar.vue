<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  AlertCircle,
  AlertTriangle,
  ArrowDown,
  ArrowLeft,
  ArrowUp,
  ArrowUpRight,
  ChevronDown,
  Clock,
  Copy,
  ShieldAlert,
  Sparkles,
  Terminal,
  WifiOff,
} from 'lucide-vue-next'
import type { HostAnomaly, ServerNode } from '@/types/domain'
import { useOpsStore } from '@/stores/ops'
import { usePluginStore } from '@/stores/plugins'
import { useClaudeStore } from '@/stores/claude'
import { useThemeStore } from '@/stores/theme'
import { InkBadge, InkCard, MetricReading } from '@/components/looseleaf'
import { Badge, Button, Select } from '@/components/ui'
import {
  anomalyTabToDetailTab,
  formatClockOnly,
  formatFullLocalTime,
  formatSampleAge,
  getTabDefinition,
  type HostDetailTabId,
} from './hostFormat'

const props = defineProps<{
  host: ServerNode
  allServers: ServerNode[]
  activeTab: HostDetailTabId
}>()

const emit = defineEmits<{
  jumpAnomaly: [payload: { tab: HostDetailTabId; objectId: string }]
  switchHost: [hostId: string]
  selectTab: [tab: HostDetailTabId]
}>()

const route = useRoute()
const router = useRouter()
const opsStore = useOpsStore()
const pluginStore = usePluginStore()
const claudeStore = useClaudeStore()
const { isLooseleaf } = useThemeStore()
const monitoringEnabled = computed(() => pluginStore.isEnabled('monitoring'))
const isStale = computed(() => props.host.probeStatus === 'stale' || props.host.isRepeatedSample)
const isDisconnected = computed(() => props.host.probeStatus === 'disconnected')
const sampleTitle = computed(() => {
  const { lastSampleAt, lastSampleChangedAt } = props.host
  const received = `最近上报：${formatFullLocalTime(lastSampleAt)}`
  return lastSampleChangedAt === lastSampleAt ? received : `${received} · 内容变化：${formatFullLocalTime(lastSampleChangedAt)}`
})

const severity = {
  critical: { rank: 0, label: '严重', status: 'danger' },
  warning: { rank: 1, label: '告警', status: 'warn' },
  info: { rank: 2, label: '提示', status: 'muted' },
} as const
const alerts = computed(() => [...props.host.anomalies].sort((a, b) => severity[a.severity].rank - severity[b.severity].rank))
const alertsCollapsed = ref(false)
watch([() => props.host.id, () => route.query.focus], () => {
  const narrow = window.matchMedia('(max-width: 640px)').matches
  alertsCollapsed.value = (narrow && Boolean(route.query.focus)) || alerts.value.length > (narrow ? 2 : 4)
}, { immediate: true })

const headerCardStatus = computed(() => {
  if (isDisconnected.value) return 'offline'
  if (isStale.value) return 'stale'
  const first = alerts.value[0]
  return first ? severity[first.severity].status : 'ok'
})

const readings = computed(() => {
  const { cpuPct, memUsedGb, memTotalGb, diskMaxPct } = props.host.metrics
  const hasMemory = memUsedGb !== null && memTotalGb !== null && memTotalGb > 0
  return [
    { label: 'CPU', value: cpuPct, warnAt: 75 },
    {
      label: '内存',
      value: hasMemory ? Number((100 * memUsedGb / memTotalGb).toFixed(1)) : null,
      secondary: hasMemory ? `${memUsedGb.toFixed(1)} / ${memTotalGb.toFixed(1)} GB` : undefined,
      warnAt: 75,
    },
    { label: '磁盘峰值', value: diskMaxPct, warnAt: 80 },
  ]
})

const hostSwitchOptions = computed(() =>
  props.allServers.map((item) => {
    const suffix = item.probeStatus === 'disconnected' ? ' · 断联'
      : item.probeStatus === 'stale' || item.isRepeatedSample ? ' · 旧样本'
        : item.anomalies.length > 0 ? ` · ${item.anomalies.length} 异常` : ''
    return { value: item.id, label: `${item.name} (${item.id})${suffix}` }
  }),
)

function onHostSelectChange(nextId: string) {
  if (nextId && nextId !== props.host.id) emit('switchHost', nextId)
}

const ipText = ref<HTMLElement>()
async function copyIp() {
  const ip = props.host.ip
  if (!ip) return
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(ip)
    } else {
      // HTTP 自托管环境可能没有 Clipboard API；失败时保留选区方便手动复制。
      const selection = window.getSelection()
      if (!selection || !ipText.value) throw new Error()
      selection.selectAllChildren(ipText.value)
      if (!document.execCommand('copy')) throw new Error()
      selection.removeAllRanges()
    }
    opsStore.setFeedback('success', '主机 IP 已复制')
  } catch {
    opsStore.setFeedback('warn', '浏览器剪贴板受限，请选中主机 IP 手动复制。')
  }
}

function openClaudeForHost() {
  void claudeStore.openWithScope({
    type: 'host',
    targetId: props.host.id,
    label: props.host.name,
    sublabel: getTabDefinition(props.activeTab).label,
    routePath: `/hosts/${encodeURIComponent(props.host.id)}?tab=${encodeURIComponent(props.activeTab)}`,
  })
}

function askClaudeAboutAnomaly(anomaly: HostAnomaly) {
  const tab = anomalyTabToDetailTab(anomaly.targetTab)
  const query = new URLSearchParams({ tab, focus: anomaly.targetObjectId })
  void claudeStore.openDraftWithScope(
    {
      type: 'host',
      targetId: props.host.id,
      label: props.host.name,
      sublabel: getTabDefinition(tab).label,
      routePath: `/hosts/${encodeURIComponent(props.host.id)}?${query}`,
    },
    `请只读排查当前主机的异常「${anomaly.title}」（对象：${anomaly.targetLabel}）。先核实当前状态，再说明可能原因并给出修复建议，不执行变更。`,
  )
}
</script>

<template>
  <div class="space-y-2">
    <InkCard
      :seed="`host-identity-${host.id}`"
      :status="headerCardStatus"
      status-position="left"
      density="crisp"
      :stale="isStale"
      padding="sm"
    >
      <div class="identity flex min-w-0 items-center gap-2">
        <Button
          variant="ghost"
          size="icon"
          aria-label="返回服务器总览"
          title="返回服务器总览"
          class="max-sm:size-10"
          @click="router.push('/')"
        >
          <ArrowLeft :size="17" />
        </Button>
        <div class="min-w-0 flex-1">
          <div class="flex min-w-0 items-center gap-2">
            <h1 class="truncate font-hand text-[18px] leading-tight font-semibold tracking-tight text-ink" :title="`${host.name} · ${host.id}`">
              {{ host.name }}
            </h1>
            <InkBadge
              :status="isDisconnected ? 'offline' : isStale ? 'stale' : 'online'"
              :label="isDisconnected ? '探针断联' : isStale ? '旧样本' : '在线'"
              :dashed="isStale"
              size="sm"
            />
            <span class="inline-flex shrink-0 items-center gap-1 text-[11.5px] text-ink-muted" :title="sampleTitle">
              <Clock :size="12" aria-hidden="true" />
              {{ host.lastSampleChangedAt ? formatSampleAge(host.sampleAgeSec) : '等待上报' }}
            </span>
          </div>
          <div class="flex min-w-0 items-center gap-1 text-xs text-ink-muted">
            <template v-if="host.ip">
              <span ref="ipText" class="max-w-[calc(100%-3rem)] shrink-0 font-mono-num wrap-anywhere text-ink-2 select-all">{{ host.ip }}</span>
              <Button
                size="icon-sm" variant="ghost" aria-label="复制 IP" :title="`复制 IP：${host.ip}`"
                class="max-sm:size-10" @click="copyIp"
              >
                <Copy :size="13" />
              </Button>
            </template>
            <span class="min-w-0 flex-1 truncate" :title="[host.region, host.os, host.kernel].filter(Boolean).join(' · ')">
              {{ [host.region, host.os].filter(Boolean).join(' · ') || '系统未知' }}
              <span v-if="host.kernel" class="kernel font-mono-num text-[11px]"> · {{ host.kernel }}</span>
            </span>
          </div>
        </div>
        <div class="actions flex min-w-0 items-center gap-2 max-sm:[&_button]:min-h-10">
          <Select
            v-if="allServers.length > 1"
            :model-value="host.id"
            :options="hostSwitchOptions"
            aria-label="切换管理的主机"
            size="default"
            class="host-picker min-w-0 max-sm:min-h-[40px]"
            content-class="max-w-[calc(100vw-24px)] max-sm:[&_[role=option]]:min-h-10"
            @update:model-value="onHostSelectChange"
          />
          <Button
            v-if="pluginStore.isEnabled('web-ssh') && activeTab !== 'terminal'"
            variant="default" title="打开 SSH 终端" aria-label="打开 SSH 终端"
            @click="emit('selectTab', 'terminal')"
          >
            <Terminal :size="15" /> SSH
          </Button>
          <Button variant="outline" @click="openClaudeForHost">
            <Sparkles :size="14" :class="isLooseleaf ? 'text-marker' : 'text-foreground'" />
            问 AI
          </Button>
        </div>
      </div>

      <dl
        v-if="monitoringEnabled"
        class="resources mt-2 grid items-center gap-y-2 border-t border-border/80 pt-2 text-xs text-ink-muted"
        :aria-label="isDisconnected ? '断联前资源快照' : isStale ? '旧样本资源快照' : '主机资源'"
      >
        <div v-for="item in readings" :key="item.label" class="reading" :title="item.secondary">
          <dt>{{ item.label }}</dt>
          <dd class="inline-flex min-w-0 items-baseline gap-1.5">
            <MetricReading
              layout="inline" :value="item.value" unit="%" :warn-at="item.warnAt"
              :stale="isStale || isDisconnected" class="[&>span]:text-sm [&>span]:font-semibold"
            />
            <span v-if="item.secondary" class="memory-detail truncate font-mono-num text-[11px]">{{ item.secondary }}</span>
          </dd>
        </div>
        <div class="load flex items-baseline gap-1.5" title="最近 1 分钟平均负载">
          <dt>负载</dt>
          <dd><MetricReading layout="inline" :value="host.metrics.load1" :decimals="2" :stale="isStale || isDisconnected" /></dd>
        </div>
        <div class="network flex flex-wrap items-center gap-x-1.5 gap-y-1">
          <dt class="sr-only">网络吞吐</dt>
          <dd class="inline-flex items-center gap-0.5">
            <ArrowDown :size="13" /><span class="sr-only">接收</span>
            <MetricReading layout="inline" :value="host.metrics.netRxMbps" :decimals="1" :stale="isStale || isDisconnected" />
          </dd>
          <dd class="inline-flex items-center gap-0.5">
            <ArrowUp :size="13" /><span class="sr-only">发送</span>
            <MetricReading layout="inline" :value="host.metrics.netTxMbps" :decimals="1" :stale="isStale || isDisconnected" />
          </dd>
          <dd class="text-[11px]">Mbps</dd>
        </div>
        <div v-if="host.metrics.uptimeDays !== null" class="uptime items-center gap-1">
          <dt>运行</dt>
          <dd class="font-mono-num">{{ Math.floor(host.metrics.uptimeDays) }} 天</dd>
        </div>
      </dl>
      <div v-else class="mt-2 flex items-center justify-between gap-2 border-t border-border/70 pt-2 text-xs text-ink-muted">
        <span>「监控与磁盘」插件已停用，顶部指标摘要已隐藏。</span>
        <RouterLink to="/plugins?highlight=monitoring" class="shrink-0 font-medium text-marker underline-offset-2 hover:underline">
          前往启用
        </RouterLink>
      </div>
    </InkCard>

    <!-- 探针状态独立于异常折叠，断联时仍可查看上次快照与未恢复的告警。 -->
    <div
      v-if="isDisconnected"
      :class="isLooseleaf ? 'll-ink-shadow-sm border-l-[4px] border-l-[var(--ll-danger-bar)]' : ''"
      class="flex items-center gap-2 rounded-[var(--ll-radius)] border border-[var(--ll-danger-border)] bg-status-danger-bg px-3 py-2 text-xs text-status-danger"
      role="alert"
    >
      <WifiOff class="h-3.5 w-3.5 shrink-0" />
      <span class="font-medium">探针已断联，展示断联前快照，暂不可执行写操作（上次心跳 {{ formatClockOnly(host.lastSampleAt) }}）</span>
    </div>
    <div
      v-else-if="isStale"
      :class="isLooseleaf ? 'll-stale-hatch ll-ink-shadow-sm' : ''"
      class="flex items-center gap-2 rounded-[var(--ll-radius)] border border-dashed border-[var(--ll-stale-border)] bg-status-stale-bg px-3 py-2 text-xs text-status-stale"
      role="status"
    >
      <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
      <span class="font-medium">探针数据已停滞 {{ formatSampleAge(host.sampleAgeSec) }}，上次更新 {{ formatClockOnly(host.lastSampleChangedAt) }}</span>
    </div>
    <div v-else-if="host.probeNote" class="flex items-start gap-2 rounded-md border border-border bg-muted/40 px-3 py-1.5 text-xs text-ink-2">
      <AlertCircle class="mt-0.5 h-3.5 w-3.5 shrink-0 text-ink-muted" />
      <p class="break-all leading-relaxed">{{ host.probeNote }}</p>
    </div>

    <InkCard v-if="alerts[0]" :seed="`host-alerts-${host.id}`" padding="none" class="px-3 py-1">
      <button
        type="button"
        class="flex min-h-10 w-full cursor-pointer items-center gap-2 text-[13px] text-ink sm:min-h-8"
        :aria-expanded="!alertsCollapsed" @click="alertsCollapsed = !alertsCollapsed"
      >
        <ShieldAlert :size="15" class="shrink-0" :class="alerts[0].severity === 'critical' ? 'text-status-danger' : 'text-status-warn'" />
        <span class="shrink-0 font-hand font-semibold">当前主机异常</span>
        <Badge :variant="severity[alerts[0].severity].status" size="xs" mono>{{ alerts.length }}</Badge>
        <span v-if="alertsCollapsed" class="truncate text-xs text-ink-2">{{ severity[alerts[0].severity].label }} · {{ alerts[0].title }}</span>
        <span class="ml-auto inline-flex shrink-0 items-center gap-1 text-xs text-ink-muted">
          {{ alertsCollapsed ? '展开' : '收起' }}
          <ChevronDown :size="14" :class="{ 'rotate-180': !alertsCollapsed }" />
        </span>
      </button>
      <ul v-show="!alertsCollapsed" class="divide-y divide-border border-t border-border">
        <li v-for="anom in alerts" :key="anom.id" class="flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1 py-1.5 text-xs">
          <div class="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1 break-all max-sm:basis-full max-sm:text-[13px]">
            <InkBadge :status="severity[anom.severity].status" :label="severity[anom.severity].label" />
            <span class="font-medium text-ink">{{ anom.title }}</span>
            <Badge v-if="anom.persistedBeforeDisconnect" variant="danger" size="xs">断联前告警</Badge>
            <span class="text-ink-muted">{{ anom.brief }}</span>
          </div>
          <div class="flex min-w-0 items-center gap-1.5 max-sm:w-full max-sm:justify-end max-sm:[&_button]:min-h-10">
            <Button
              size="sm" variant="ghost" :title="`为「${anom.title}」填写 AI 排查草稿`"
              :disabled="claudeStore.preparingDraft.value" @click="askClaudeAboutAnomaly(anom)"
            >
              <Sparkles class="h-3.5 w-3.5" /> AI 排查
            </Button>
            <Button
              size="sm" variant="outline" class="min-w-0 shrink [&>span]:min-w-0" :title="`定位 ${anom.targetLabel}`"
              @click="emit('jumpAnomaly', { tab: anomalyTabToDetailTab(anom.targetTab), objectId: anom.targetObjectId })"
            >
              <span class="truncate">定位 {{ anom.targetLabel }}</span>
              <ArrowUpRight class="h-3.5 w-3.5 shrink-0" />
            </Button>
          </div>
        </li>
      </ul>
    </InkCard>
  </div>
</template>

<style scoped>
.actions :deep(.host-picker) { width: 190px; }
.resources { grid-template-columns: auto minmax(0, auto) auto auto auto auto; column-gap: 12px; }
.resources > div:not(:first-child) { border-left: 1px solid var(--border); padding-left: 12px; }
.reading { display: flex; min-width: 0; align-items: baseline; gap: 6px; }
.uptime { display: flex; }
@container host (max-width: 900px) {
  .resources { grid-template-columns: repeat(5, auto); }
  .kernel, .memory-detail, .uptime { display: none; }
}
@container host (max-width: 720px) {
  .identity { flex-wrap: wrap; }
  .actions { width: 100%; justify-content: flex-end; }
  .actions :deep(.host-picker) { width: 0; flex: 1; }
  .resources { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .resources > .load { border: none; padding-left: 0; }
  .network { grid-column: span 2; }
}
@container host (max-width: 450px) {
  .identity { gap: 4px; }
  .reading { flex-direction: column; gap: 3px; }
  .reading dt { white-space: nowrap; }
  .resources { column-gap: 6px; }
  .resources > div:not(:first-child, .load) { padding-left: 8px; }
}
</style>
