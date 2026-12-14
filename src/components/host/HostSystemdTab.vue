<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import {
  ChevronDown,
  ChevronRight,
  ExternalLink,
  FileCode2,
  Play,
  RefreshCw,
  Sparkles,
  Terminal,
} from 'lucide-vue-next'
import type { CollectorState, ServerNode, SystemdUnit } from '@/types/domain'
import { useHostDraft } from './hostDraft'
import HostActionMenu from './HostActionMenu.vue'
import HostLogViewer from './HostLogViewer.vue'
import { useOpsStore } from '@/stores/ops'
import { InkBadge, InkCard } from '@/components/looseleaf'
import { Badge, Button, Input } from '@/components/ui'
import CollectorStatusNotice from './CollectorStatusNotice.vue'
import SystemdUnitEditorSheet from './SystemdUnitEditorSheet.vue'
import {
  focusFrameClass,
  formatFullLocalTime,
  formatMemoryMb,
  formatSystemdSince,
} from './hostFormat'

const props = defineProps<{
  host: ServerNode
  units: SystemdUnit[]
  collectorState?: CollectorState
  focusId: string | null
}>()

const router = useRouter()
const opsStore = useOpsStore()
const { openDraft } = useHostDraft(() => props.host, 'systemd')

function diagnoseUnit(unit: SystemdUnit) {
  void openDraft(unit.name, unit.id,
    `请排查主机「${props.host.name}」(${props.host.id}) 上的 systemd 单元 ${unit.name}（状态：${unit.activeState}/${unit.subState}，开机自启：${unit.enabled ? '是' : '否'}）。请查看其 unit 配置和最近 journalctl 日志，分析状态或潜在故障。请勿读取密钥文件。`,
  )
}

type StatusFilter = 'all' | 'running' | 'abnormal'
const statusFilter = ref<StatusFilter>('all')
const showExited = ref(false)
const keyword = ref('')
const expandedIds = ref<Set<string>>(new Set())

const editorOpen = ref(false)
const editingUnitName = ref<string | null>(null)

const isCollectorDegraded = computed(
  () => Boolean(props.collectorState && props.collectorState.status !== 'ok'),
)

function isExitedOneshot(u: SystemdUnit): boolean {
  return u.activeState === 'active' && u.subState === 'exited'
}

const exitedCount = computed(() => props.units.filter(isExitedOneshot).length)
const runningCount = computed(
  () => props.units.filter((u) => u.activeState === 'active' && u.subState !== 'exited').length,
)
const abnormalCount = computed(
  () => props.units.filter((u) => u.activeState !== 'active').length,
)

const focusedUnit = computed(() => props.focusId
  ? props.units.find(u => u.id === props.focusId) ?? props.units.find(u => u.name === props.focusId)
  : undefined)

watch(() => props.host.id, () => {
  editorOpen.value = false
  editingUnitName.value = null
  expandedIds.value.clear()
})

// Watch the resolved ID, not the polled object: support late data without resetting user filters on every refresh.
watch(
  [() => props.host.id, () => props.focusId, () => focusedUnit.value?.id],
  () => {
    const unit = focusedUnit.value
    if (!unit) return
    expandedIds.value.add(unit.id)
    statusFilter.value = 'all'
    keyword.value = ''
    if (isExitedOneshot(unit)) showExited.value = true
  },
  { immediate: true },
)

const filteredUnits = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return props.units.filter((u) => {
    if (!showExited.value && !kw && statusFilter.value !== 'abnormal' && isExitedOneshot(u)) {
      return false
    }
    if (statusFilter.value === 'abnormal' && u.activeState === 'active') return false
    if (
      statusFilter.value === 'running' &&
      !(u.activeState === 'active' && u.subState !== 'exited')
    ) {
      return false
    }
    if (kw) {
      return (
        u.name.toLowerCase().includes(kw) ||
        u.description.toLowerCase().includes(kw) ||
        (u.linkedServiceId ?? '').toLowerCase().includes(kw)
      )
    }
    return true
  })
})

function toggleExpand(unitId: string) {
  const next = new Set(expandedIds.value)
  if (next.has(unitId)) next.delete(unitId)
  else next.add(unitId)
  expandedIds.value = next
}

function openUnitEditor(unit: SystemdUnit) {
  editingUnitName.value = unit.name
  editorOpen.value = true
}

function unitBadgeStatus(unit: SystemdUnit) {
  if (unit.activeState === 'active') {
    return unit.subState === 'exited' ? 'muted' : 'ok'
  }
  if (unit.activeState === 'failed') return 'danger'
  if (unit.activeState === 'activating' || unit.activeState === 'deactivating') return 'warn'
  return 'muted'
}

const SYSTEMD_ACTIVE_LABELS: Record<string, string> = {
  active: '已激活',
  reloading: '重载中',
  inactive: '未运行',
  failed: '已失败',
  activating: '启动中',
  deactivating: '停止中',
  maintenance: '维护中',
}

const SYSTEMD_SUB_LABELS: Record<string, string> = {
  running: '运行中',
  exited: '一次性已完成',
  dead: '已停止',
  failed: '已失败',
  waiting: '等待中',
  listening: '监听中',
  'auto-restart': '自动重启中',
  start: '正在启动',
  'start-pre': '启动准备中',
  'start-post': '启动收尾中',
  reload: '重载中',
  stop: '停止中',
  'stop-sigterm': '停止中',
  'stop-sigkill': '强制停止中',
  mounted: '已挂载',
  plugged: '已就绪',
}

function unitStateLabel(unit: SystemdUnit): string {
  const active: string = unit.activeState
  const sub: string = unit.subState
  if (active === 'active' && sub === 'running') return '运行中'
  if (active === 'active' && sub === 'exited') return '一次性已完成'
  if (active === 'active' && sub === 'waiting') return '等待中'
  if (active === 'active' && sub === 'listening') return '监听中'
  if (active === 'failed') return '已失败'
  if (active === 'inactive') return '未运行'
  return SYSTEMD_ACTIVE_LABELS[active] ?? SYSTEMD_SUB_LABELS[sub] ?? active
}

function unitStateDetail(unit: SystemdUnit): string {
  const activeText = SYSTEMD_ACTIVE_LABELS[unit.activeState] ?? unit.activeState
  const subText = SYSTEMD_SUB_LABELS[unit.subState] ?? unit.subState
  if (!subText || subText === activeText) return activeText
  if (unit.activeState === 'active' && (unit.subState === 'running' || unit.subState === 'exited')) {
    return subText
  }
  return `${activeText} · ${subText}`
}

function formatUnitMemory(unit: SystemdUnit): string {
  if (unit.subState === 'exited' || unit.memoryMb === null || unit.memoryMb <= 0) {
    return '—'
  }
  return formatMemoryMb(unit.memoryMb)
}

function requestSystemd(unit: SystemdUnit, verb: 'reload' | 'start') {
  opsStore.requestSystemdAction(props.host.id, unit.name, verb)
}

function goProcess(pid: number) {
  router.push({
    path: `/hosts/${props.host.id}`,
    query: { tab: 'processes', focus: `pid-${pid}` },
  })
}

function goService(serviceId: string) {
  router.push({ path: '/services', query: { service: serviceId } })
}

function linkedServiceName(serviceId: string | undefined): string {
  if (!serviceId) return ''
  return opsStore.serviceById(serviceId)?.name ?? serviceId
}
</script>

<template>
  <div class="min-w-0 space-y-3 max-md:[&_button]:min-h-10 max-md:[&_input]:min-h-10">
    <CollectorStatusNotice
      v-if="isCollectorDegraded"
      :state="collectorState"
      label="systemd 服务单元"
    />

    <!-- 顶部筛选条 + 一次性脚本开关 -->
    <div
      v-if="units.length > 0 || !isCollectorDegraded"
      class="flex flex-wrap items-center justify-between gap-2"
    >
      <div class="flex flex-wrap items-center gap-1.5">
        <Button
          size="xs"
          :variant="statusFilter === 'all' ? 'default' : 'outline'"
          @click="statusFilter = 'all'"
        >
          常驻服务 ({{ runningCount + abnormalCount }})
        </Button>
        <Button
          size="xs"
          :variant="statusFilter === 'running' ? 'default' : 'outline'"
          @click="statusFilter = 'running'"
        >
          运行中 ({{ runningCount }})
        </Button>
        <Button
          v-if="abnormalCount > 0 || statusFilter === 'abnormal'"
          size="xs"
          :variant="statusFilter === 'abnormal' ? 'default' : 'outline'"
          @click="statusFilter = 'abnormal'"
        >
          异常 / 未运行 ({{ abnormalCount }})
        </Button>

        <button
          v-if="exitedCount > 0"
          type="button"
          class="inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border px-2 text-[11px] font-medium transition-colors"
          :class="
            showExited
              ? 'border-primary bg-secondary text-foreground'
              : 'border-border bg-card text-muted-foreground hover:bg-accent hover:text-foreground'
          "
          @click="showExited = !showExited"
        >
          <span>{{ showExited ? '隐藏' : '显示' }}一次性脚本</span>
          <span class="font-mono-num">({{ exitedCount }})</span>
        </button>
      </div>

      <div class="w-full sm:w-60">
        <Input
          v-model="keyword"
          size="sm"
          aria-label="筛选单元名或描述" placeholder="筛选单元名或描述…"
        />
      </div>
    </div>

    <InkCard
      v-if="filteredUnits.length === 0 && !isCollectorDegraded"
      :seed="`systemd-empty-${host.id}`"
      padding="md"
    >
      <p class="font-hand text-sm font-semibold text-ink-2">
        {{
          units.length === 0
            ? '当前主机未检测到托管的 systemd 服务单元'
            : '当前筛选条件下没有匹配的 systemd 单元'
        }}
      </p>
    </InkCard>

    <!-- 高密度紧凑表格 -->
    <InkCard
      v-else-if="filteredUnits.length > 0"
      :seed="`systemd-table-${host.id}`"
      density="crisp"
      padding="none"
    >
      <div class="overflow-x-auto">
        <table class="w-full border-collapse text-left text-xs max-md:block md:min-w-[700px]">
          <thead class="max-md:hidden">
            <tr class="border-b border-border bg-muted/40 text-[11px] text-ink-muted">
              <th class="py-2 pl-3 pr-2 font-medium">服务单元</th>
              <th class="py-2 px-2 font-medium">状态</th>
              <th class="py-2 px-2 font-medium">内存 / PID</th>
              <th class="py-2 px-2 font-medium">运行起始</th>
              <th class="py-2 pl-2 pr-3 text-right font-medium">操作</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-border/60 max-md:block">
            <template v-for="unit in filteredUnits" :key="unit.id">
              <tr
                :data-focus-id="unit.id === focusedUnit?.id ? focusId : unit.id"
                class="cursor-pointer transition-colors hover:bg-surface-hover max-md:grid max-md:grid-cols-[minmax(0,1fr)_auto] max-md:items-center max-md:p-2 max-md:[&>td]:px-1"
                :class="[
                  isExitedOneshot(unit) && focusedUnit?.id !== unit.id ? 'opacity-75' : '',
                  focusFrameClass(focusedUnit?.id === unit.id),
                ]"
                @click="toggleExpand(unit.id)"
              >
                <!-- 单元名 + 简要描述 -->
                <td class="py-1.5 pl-3 pr-2">
                  <div class="flex items-start gap-1.5">
                    <button type="button" class="shrink-0 cursor-pointer text-ink-muted max-md:px-1"
                      :aria-expanded="expandedIds.has(unit.id)" :aria-label="`切换 ${unit.name} 的详情`"
                      @click.stop="toggleExpand(unit.id)">
                      <ChevronDown v-if="expandedIds.has(unit.id)" class="h-4 w-4" />
                      <ChevronRight v-else class="h-4 w-4" />
                    </button>
                    <div class="min-w-0">
                      <div class="flex flex-wrap items-center gap-1.5">
                        <span class="break-all font-mono-num font-medium text-ink max-md:text-[13px]">
                          {{ unit.name }}
                        </span>
                        <Badge
                          v-if="!unit.enabled"
                          variant="muted"
                          size="xs"
                          class="text-[10px]"
                        >
                          未自启
                        </Badge>
                      </div>
                      <p
                        v-if="unit.description"
                        class="truncate md:max-w-[300px] text-[11px] text-ink-muted"
                        :title="unit.description"
                      >
                        {{ unit.description }}
                      </p>
                    </div>
                  </div>
                </td>

                <!-- 状态 -->
                <td class="whitespace-nowrap py-1.5 px-2">
                  <InkBadge
                    :status="unitBadgeStatus(unit)"
                    :label="unitStateLabel(unit)"
                    size="xs"
                  />
                </td>

                <!-- 内存 / PID -->
                <td class="whitespace-nowrap py-1.5 px-2 font-mono-num text-[11px] text-ink-2">
                  <span>{{ formatUnitMemory(unit) }}</span>
                  <button
                    v-if="unit.pid"
                    type="button"
                    class="ml-1.5 cursor-pointer text-ink-faint underline decoration-dotted hover:text-marker"
                    :title="`在「进程」页签查看 PID ${unit.pid}`"
                    @click.stop="goProcess(unit.pid)"
                  >
                    #{{ unit.pid }}
                  </button>
                </td>

                <!-- 本地化起始时间 -->
                <td
                  class="whitespace-nowrap py-1.5 px-2 font-mono-num text-[11px] text-ink-muted"
                  :title="formatFullLocalTime(unit.since)"
                >
                  {{ formatSystemdSince(unit.since) }}
                </td>

                <!-- 操作按钮 -->
                <td class="whitespace-nowrap py-1.5 pl-2 pr-3 text-right max-md:col-span-2" @click.stop>
                  <div class="inline-flex flex-wrap items-center justify-end gap-1 max-md:w-full max-md:[&_button]:min-w-10">
                    <Button v-if="unit.recentLogs.length" size="xs" variant="ghost" :aria-expanded="expandedIds.has(unit.id)"
                      class="text-ink-2 max-md:mr-auto" @click="toggleExpand(unit.id)">
                      <Terminal class="h-3.5 w-3.5" />{{ expandedIds.has(unit.id) ? '收起' : '日志' }}
                    </Button>
                    <Button
                      size="xs"
                      variant="ghost"
                      class="h-6 px-1.5 text-[11px] text-marker hover:bg-marker/10 hover:text-marker"
                      :title="`准备 ${unit.name} 的 AI 诊断草稿`"
                      aria-label="AI 诊断草稿"
                      @click="diagnoseUnit(unit)"
                    >
                      <Sparkles class="h-3 w-3" />
                    </Button>
                    <Button
                      size="xs"
                      variant="outline"
                      class="h-6 px-2 text-[11px]"
                      title="查看并编辑 systemd 启动文件"
                      @click="openUnitEditor(unit)"
                    >
                      <FileCode2 class="h-3 w-3" />
                      启动文件
                    </Button>
                    <Button
                      size="xs"
                      variant="outline"
                      class="h-6 px-2 text-[11px]"
                      @click="requestSystemd(unit, 'reload')"
                    >
                      <RefreshCw class="h-3 w-3" />
                      重载
                    </Button>
                    <Button v-if="unit.activeState !== 'active'" size="xs" variant="default" @click="requestSystemd(unit, 'start')">
                      <Play class="h-3 w-3" />启动
                    </Button>
                    <HostActionMenu :host-id="host.id" :target="unit" />
                  </div>
                </td>
              </tr>

              <!-- 展开详情（描述、关联服务、仅在有日志时显示日志块） -->
              <tr v-if="expandedIds.has(unit.id)" class="bg-muted/20 max-md:block">
                <td colspan="5" class="break-words px-4 py-2.5 max-md:block max-md:px-2">
                  <div class="space-y-2 text-[11px]">
                    <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-ink-2">
                      <span class="break-all">描述：{{ unit.description || '—' }}</span>
                      <span>
                        开机自启：<strong class="font-medium text-ink">{{ unit.enabled ? '是' : '否' }}</strong>
                      </span>
                      <span>
                        状态：<strong
                          class="font-medium text-ink"
                          :title="`${unit.activeState} / ${unit.subState}`"
                        >{{ unitStateDetail(unit) }}</strong>
                      </span>
                      <span v-if="unit.since">
                        起始时刻：<span class="font-mono-num text-ink">{{ formatFullLocalTime(unit.since) }}</span>
                      </span>
                      <Button
                        v-if="unit.linkedServiceId"
                        size="xs"
                        variant="ghost"
                        class="h-5 px-1.5 text-[11px] text-marker"
                        @click="goService(unit.linkedServiceId)"
                      >
                        关联服务 · {{ linkedServiceName(unit.linkedServiceId) }}
                        <ExternalLink class="h-3 w-3" />
                      </Button>
                    </div>

                    <HostLogViewer v-if="unit.recentLogs.length" :key="`${host.id}:${unit.id}`"
                      source="systemd" :host="host" :target="unit" :lines="unit.recentLogs" />
                    <p v-else class="text-ink-muted">该单元暂无 journald 日志。</p>
                  </div>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
    </InkCard>

    <!-- systemd 启动文件编辑器与 Diff 预览 -->
    <SystemdUnitEditorSheet
      v-model:open="editorOpen"
      :host="host"
      :unit-name="editingUnitName"
    />
  </div>
</template>
