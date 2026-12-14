<script setup lang="ts">
import { computed } from 'vue'
import { AlertTriangle, ArrowDown, ArrowUp, ArrowUpRight, CheckCircle2, Clock, Server, WifiOff } from 'lucide-vue-next'
import { InkBadge } from '@/components/looseleaf'
import type { HostAnomaly, HostTrendPoint, ServerNode } from '@/types/domain'
import { formatClockOnly, formatFullLocalTime, formatSampleAge } from './hostFormat'
import HostMetricTrend from './HostMetricTrend.vue'

const props = defineProps<{
  host: ServerNode
  compact: boolean
  monitoring: boolean
  samples?: HostTrendPoint[]
}>()

const offline = computed(() => props.host.probeStatus === 'disconnected')
const stale = computed(() => props.host.probeStatus === 'stale' || props.host.isRepeatedSample)
const frozen = computed(() => offline.value || stale.value)
const target = computed(() => ({ name: 'host-detail', params: { hostId: props.host.id } }))
const primary = computed(() => {
  const rank: Record<HostAnomaly['severity'], number> = { critical: 3, warning: 2, info: 1 }
  return props.host.anomalies.reduce<HostAnomaly | undefined>((top, next) =>
    !top || rank[next.severity] > rank[top.severity] ? next : top, undefined)
})
const issueLink = computed(() => {
  const event = primary.value
  if (event) return { ...target.value, query: { tab: event.targetTab, focus: event.targetObjectId } }
  if (frozen.value && props.monitoring) return { ...target.value, query: { tab: 'monitoring' } }
  return target.value
})
const memory = computed(() => {
  const { memTotalGb, memUsedGb } = props.host.metrics
  if (memUsedGb === null || !memTotalGb || memTotalGb < 0) return null
  return 100 * memUsedGb / memTotalGb
})
const readings = computed(() => {
  const m = props.host.metrics
  return [
    { label: 'CPU', key: 'cpuPct', value: m.cpuPct, note: m.load1 === null ? '负载缺测' : `Load ${m.load1.toFixed(2)}` },
    { label: '内存', key: 'memPct', value: memory.value, note: memory.value === null ? '容量缺测' : `${m.memUsedGb?.toFixed(1)} / ${m.memTotalGb?.toFixed(1)} GB` },
  ] as const
})

function percent(value: number | null) {
  return value === null ? '缺测' : `${Number(value.toFixed(1))}%`
}
</script>

<template>
  <div class="node" :class="{ compact, frozen, unmonitored: !monitoring }">
    <div class="identity flex min-w-0 items-center gap-2.5">
      <div v-if="!compact" class="grid size-[36px] shrink-0 place-items-center rounded-lg border border-border bg-muted/50 text-ink-2">
        <Server :size="18" aria-hidden="true" />
      </div>
      <div class="min-w-0">
        <h2 class="truncate font-hand text-[16px] leading-tight font-semibold tracking-tight text-ink">
          <RouterLink :to="target" class="host-link" :title="`${host.name} · ${host.id} · ${host.os}`">{{ host.name }}</RouterLink>
        </h2>
        <p class="mt-1 truncate text-[12px] text-ink-muted" :title="`${host.region} · ${host.os} · ${host.ip}`">
          {{ host.region || '未分区' }} <span aria-hidden="true">·</span> <span class="font-mono-num">{{ host.ip || '—' }}</span>
        </p>
      </div>
    </div>
    <div class="state flex flex-col items-end gap-1">
      <InkBadge :status="offline ? 'offline' : host.probeStatus === 'stale' ? 'stale' : 'online'" :label="offline ? '断联' : host.probeStatus === 'stale' ? '旧样本' : '在线'" size="sm" />
      <span class="text-[11.5px] whitespace-nowrap text-ink-muted" :title="`最后变化：${formatFullLocalTime(host.lastSampleChangedAt)}`">
        {{ host.lastSampleChangedAt ? formatSampleAge(host.sampleAgeSec) : '等待上报' }}
      </span>
    </div>

    <div v-if="frozen" class="snapshot flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-[12px] font-medium text-status-stale">
      <span class="inline-flex items-center gap-1"><WifiOff v-if="offline" :size="14" /><Clock v-else :size="14" />{{ offline ? '断联前快照' : '采样停滞' }}</span>
      <span v-if="host.lastSampleAt" :title="formatFullLocalTime(host.lastSampleAt)">收到 {{ formatClockOnly(host.lastSampleAt) }}</span>
      <span v-if="host.lastSampleChangedAt" :title="formatFullLocalTime(host.lastSampleChangedAt)">变化 {{ formatClockOnly(host.lastSampleChangedAt) }}</span>
    </div>

    <div v-else-if="!compact" class="snapshot truncate text-[12px] text-ink-muted" :title="`${host.os} · ${host.id}`">
      {{ host.os || '系统未知' }} · {{ host.id }}
    </div>

    <template v-if="monitoring">
      <div class="usage">
        <div v-for="item in readings" :key="item.key" class="reading min-w-0" :title="compact ? item.note : undefined">
          <div class="reading-top flex flex-wrap items-baseline justify-between gap-x-1">
            <span class="text-[12px] text-ink-muted">{{ item.label }}</span>
            <span v-if="!compact" class="font-mono-num text-[11px] text-ink-muted">{{ item.note }}</span>
          </div>
          <strong class="figure" :class="item.value === null ? 'text-ink-muted' : frozen ? 'text-ink-2' : item.value >= 90 ? 'text-status-danger' : item.value >= 75 ? 'text-status-warn' : ''">{{ percent(item.value) }}</strong>
          <HostMetricTrend v-if="!compact && samples?.length" :samples="samples" :metric="item.key" :label="item.label" class="mt-1 h-[40px]" />
          <div v-else-if="!compact" class="mt-1 flex h-[40px] items-center text-[12px] text-ink-muted">暂无趋势</div>
        </div>
        <div class="disk flex items-center gap-2" :title="`磁盘峰值 ${percent(host.metrics.diskMaxPct)}`">
          <span class="shrink-0 text-[12px] text-ink-muted">磁盘峰值</span>
          <span v-if="!compact && host.metrics.diskMaxPct !== null" class="h-[5px] flex-1 overflow-hidden rounded-full bg-muted" aria-hidden="true">
            <span class="block h-full rounded-r-full" :class="host.metrics.diskMaxPct >= 90 ? 'bg-status-danger' : host.metrics.diskMaxPct >= 80 ? 'bg-status-warn' : 'bg-ink-2'"
              :style="{ width: `${Math.max(0, Math.min(100, host.metrics.diskMaxPct))}%` }" />
          </span>
          <strong class="figure" :class="host.metrics.diskMaxPct === null ? 'text-ink-muted' : host.metrics.diskMaxPct >= 90 ? 'text-status-danger' : host.metrics.diskMaxPct >= 80 ? 'text-status-warn' : ''">
            {{ percent(host.metrics.diskMaxPct) }}
          </strong>
        </div>
      </div>
      <div class="network flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-[12px] text-ink-muted">
        <span class="inline-flex items-center gap-1"><ArrowDown :size="13" /><span class="sr-only">接收</span><span class="font-mono-num text-ink-2">{{ host.metrics.netRxMbps?.toFixed(1) ?? '缺测' }}</span></span>
        <span class="inline-flex items-center gap-1"><ArrowUp :size="13" /><span class="sr-only">发送</span><span class="font-mono-num text-ink-2">{{ host.metrics.netTxMbps?.toFixed(1) ?? '缺测' }}</span> Mbps</span>
        <span v-if="!compact" class="ml-auto">{{ host.hostedProjectIds.length }} 个项目</span>
      </div>
    </template>
    <span v-else class="usage text-[12px] text-ink-muted">监控插件已停用</span>

    <RouterLink v-if="primary || frozen" :to="issueLink"
      class="issue relative inline-flex min-h-[42px] min-w-0 items-center gap-1.5 rounded-md px-2.5 py-1.5 text-[12.5px] font-medium hover:underline"
      :class="primary?.severity === 'critical' || (offline && !primary) ? 'bg-status-danger-bg text-status-danger' : 'bg-status-warn-bg text-status-warn'"
      :title="primary ? `${primary.title} · 直达 ${primary.targetLabel}` : '查看主机状态'">
      <AlertTriangle :size="15" class="shrink-0" aria-hidden="true" />
      <span v-if="primary?.persistedBeforeDisconnect && !primary.title.includes('断联前')" class="shrink-0">断联前</span>
      <span class="truncate">{{ primary?.title ?? (offline ? '探针断联，查看主机' : '连续收到旧样本，查看主机') }}</span>
      <span v-if="host.anomalies.length > 1" class="shrink-0 font-mono-num">+{{ host.anomalies.length - 1 }}</span>
      <ArrowUpRight class="ml-auto shrink-0" :size="15" aria-hidden="true" />
    </RouterLink>
    <div v-else class="issue healthy flex items-center gap-1.5 text-[12px] text-ink-muted">
      <CheckCircle2 :size="15" class="text-status-ok" aria-hidden="true" /> 无活跃异常
      <span v-if="!compact" class="ml-auto flex items-center gap-1 text-ink-2">查看详情 <ArrowUpRight :size="14" /></span>
    </div>
  </div>
</template>

<style scoped>
.node {
  display: grid;
  position: relative;
  height: 100%;
  padding: 17px;
  gap: 13px 8px;
  grid-template-columns: minmax(0, 1fr) auto;
  grid-template-areas: 'id state' 'snapshot snapshot' 'usage usage' 'net net' 'issue issue';
  grid-template-rows: auto auto 1fr auto auto;
  align-items: center;
}
.identity { grid-area: id; }
.host-link::after { content: ''; position: absolute; inset: 0; }
.host-link:focus-visible::after { outline: 2px solid var(--ring); outline-offset: -3px; border-radius: 8px; }
.state { grid-area: state; }
.snapshot { grid-area: snapshot; }
.usage { grid-area: usage; display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px 22px; }
.unmonitored .usage { display: block; }
.figure { display: block; font-size: 21px; font-weight: 600; font-variant-numeric: tabular-nums; letter-spacing: -.03em; }
.disk { grid-column: 1 / -1; }
.disk .figure { font-size: 13px; margin-left: auto; }
.network { grid-area: net; }
.issue { grid-area: issue; align-self: end; }
.healthy { min-height: 42px; border-top: 1px solid var(--ll-border-subtle); }
.frozen .usage { color: var(--ll-ink-2); }
.frozen :deep(svg path[stroke='currentColor']) { stroke-dasharray: 4 3; }
.compact { padding: 12px 14px; gap: 9px; }
.compact .identity h2 { font-size: 14px; }
.compact .usage { grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; }
.compact .disk { grid-column: auto; display: block; }
.compact .figure { font-size: 14px; }
.compact .network, .compact .healthy { display: none; }
.compact:not(.frozen) { grid-template-areas: 'id state' 'usage usage' 'issue issue'; grid-template-rows: auto auto auto; }
.compact.frozen { grid-template-areas: 'id state' 'snapshot snapshot' 'usage usage' 'issue issue'; grid-template-rows: auto auto auto auto; }
.compact:has(.healthy) { row-gap: 5px; }
@container fleet (min-width: 790px) {
  .compact, .compact:not(.frozen), .compact.frozen {
    grid-template-columns: minmax(160px, 1.1fr) 105px minmax(200px, 1.25fr) minmax(180px, 1.25fr);
    grid-template-areas: 'id state usage issue';
    grid-template-rows: auto;
    gap: 8px 16px;
    padding: 10px 16px;
  }
  .compact.frozen { grid-template-areas: 'id state usage issue' 'snapshot snapshot snapshot snapshot'; }
  .compact .state { align-items: flex-start; }
  .compact .healthy { display: flex; border: none; }
  .compact .issue { align-self: center; }
}
@container fleet (min-width: 1060px) {
  .compact, .compact:not(.frozen), .compact.frozen {
    grid-template-columns: minmax(180px, 1fr) 106px minmax(220px, 1.15fr) 150px minmax(220px, 1.25fr);
    grid-template-areas: 'id state usage net issue';
  }
  .compact.frozen { grid-template-areas: 'id state usage net issue' 'snapshot snapshot snapshot snapshot snapshot'; }
  .compact .network { display: flex; }
}
</style>
