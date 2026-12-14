<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  ArrowUpDown,
  Box,
  ChevronDown,
  ChevronRight,
  ChevronUp,
  ChevronsDownUp,
  ChevronsUpDown,
  FileCode2,
  FolderKanban,
  Globe,
  Layers,
  LayoutGrid,
  List,
  HardDrive,
  Sparkles,
  Terminal,
} from 'lucide-vue-next'
import type { CollectorState, DockerContainer, ServerNode } from '@/types/domain'
import { useHostDraft } from './hostDraft'
import HostActionMenu from './HostActionMenu.vue'
import { InkCard } from '@/components/looseleaf'
import { Badge, Button, Input } from '@/components/ui'
import CollectorStatusNotice from './CollectorStatusNotice.vue'
import DockerComposeEditorSheet from './DockerComposeEditorSheet.vue'
import DockerContainerDrawer from './DockerContainerDrawer.vue'
import {
  focusFrameClass,
  formatFullLocalTime,
  formatMemoryMb,
  formatUptimeSince,
} from './hostFormat'

const props = defineProps<{
  host: ServerNode
  containers: DockerContainer[]
  collectorState?: CollectorState
  focusId: string | null
}>()

const { openDraft } = useHostDraft(() => props.host, 'docker')

function diagnoseContainer(ctr: DockerContainer) {
  void openDraft(ctr.name, ctr.id,
    `请排查主机「${props.host.name}」(${props.host.id}) 上的 Docker 容器 ${ctr.name}（镜像：${ctr.image}，状态：${formatContainerState(ctr.state)}，健康：${ctr.health}，重启次数：${ctr.restarts}）。请先读取容器日志与配置详情，分析是否存在异常或隐患。请勿读取密钥文件。`,
  )
}

function diagnoseDockerCard(card: ContainerGroup) {
  if (card.total === 1 && card.items[0]) return diagnoseContainer(card.items[0])
  const names = card.items.map((c) => `${c.name}(${c.state})`).join('、')
  void openDraft(card.title, '',
    `请排查主机「${props.host.name}」(${props.host.id}) 上的 Docker 应用组「${card.title}」（当前显示容器：${names}，显示范围内异常数：${card.abnormalCount}）。请检查相关容器日志与 Compose 配置并给出排查结论。请勿读取密钥文件。`,
  )
}

type ContainerFilter = 'all' | 'running' | 'abnormal'
type SortMode = 'default' | 'mem_desc' | 'cpu_desc'
type ViewMode = 'cards' | 'list'
type GroupKind = 'compose' | 'standalone' | 'pool'

const REPLICA_NAME_RE = /^(.+?)([-_])(\d+)$/

const filter = ref<ContainerFilter>('all')
const onlyPublishedPorts = ref(false)
const sortMode = ref<SortMode>('default')
const keyword = ref('')
const viewMode = ref<ViewMode>('cards')

// Both views use the same collapse state across polling updates.
const groupCollapseOverrides = ref(new Map<string, boolean>())
const drawerOpen = ref(false)
const initialTab = ref<'logs' | 'inspect'>('logs')
const activeContainerName = ref<string | null>(null)
const composeEditorOpen = ref(false)
const editingComposeProject = ref<string | null>(null)

const activeContainer = computed<DockerContainer | null>(() => {
  if (!activeContainerName.value) return null
  return (
    props.containers.find(
      (c) => c.name === activeContainerName.value || c.id === activeContainerName.value,
    ) ?? null
  )
})

const isCollectorDegraded = computed(
  () => Boolean(props.collectorState && props.collectorState.status !== 'ok'),
)

const hasAnyMetrics = computed(() =>
  props.containers.some((c) => c.cpuPct !== null || c.memMb !== null),
)

const totalStats = computed(() => {
  let cpu = 0
  let memMb = 0
  let hasCpu = false
  let hasMem = false
  for (const c of props.containers) {
    if (c.cpuPct !== null && Number.isFinite(c.cpuPct)) {
      cpu += c.cpuPct
      hasCpu = true
    }
    if (c.memMb !== null && Number.isFinite(c.memMb)) {
      memMb += c.memMb
      hasMem = true
    }
  }
  return { cpu, memMb, hasCpu, hasMem }
})

function compareNamesNaturally(a: string, b: string): number {
  return a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' })
}

/**
 * 仅提取宿主机对外发布的端口并去重 IPv4/IPv6 成对条目（如 0.0.0.0:8990->8990/tcp + :::8990->8990/tcp -> :8990）。
 * 容器内部未发布端口（如 5432/tcp）留给详情抽屉，不在主视图制造噪音。
 */
function getPublishedPorts(rawPorts: string[]): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of rawPorts) {
    const trimmed = raw.trim()
    const arrowIdx = trimmed.indexOf('->')
    if (arrowIdx === -1) continue

    const left = trimmed.slice(0, arrowIdx).trim()
    const lastColon = left.lastIndexOf(':')
    let hostAddr = ''
    let pubPort = left
    if (lastColon !== -1) {
      hostAddr = left.slice(0, lastColon).replace(/^\[|\]$/g, '')
      pubPort = left.slice(lastColon + 1)
    }

    const isWildcard = hostAddr === '' || hostAddr === '0.0.0.0' || hostAddr === '::'
    const label = isWildcard ? `:${pubPort}` : `${hostAddr}:${pubPort}`
    if (!seen.has(label)) {
      seen.add(label)
      out.push(label)
    }
  }
  return out
}

function splitImageTag(image: string): { repo: string; tag: string } {
  const withoutRegistry = image.replace(/^docker\.io\/(library\/)?/, '')
  const digestIdx = withoutRegistry.indexOf('@sha256:')
  if (digestIdx !== -1) {
    return {
      repo: withoutRegistry.slice(0, digestIdx),
      tag: 'sha256',
    }
  }
  const lastSlash = withoutRegistry.lastIndexOf('/')
  const lastColon = withoutRegistry.lastIndexOf(':')
  if (lastColon > lastSlash) {
    return {
      repo: withoutRegistry.slice(0, lastColon),
      tag: withoutRegistry.slice(lastColon + 1),
    }
  }
  return { repo: withoutRegistry, tag: '' }
}

const isAbnormal = (c: DockerContainer) =>
  c.state !== 'running' || c.health === 'unhealthy' || c.restarts >= 5

const abnormalCount = computed(() => props.containers.filter(isAbnormal).length)
const runningCount = computed(
  () => props.containers.filter((c) => c.state === 'running').length,
)
const publishedCount = computed(
  () => props.containers.filter((c) => getPublishedPorts(c.ports).length > 0).length,
)

interface ReplicaPoolMeta {
  key: string
  label: string
  image: string
}

/**
 * 在独立容器（无 composeProject）中自动识别编号工作池：
 * 名称匹配 /^(.+?)[-_](\d+)$/ 且同前缀 + 同镜像数量 >= 3（如 wk-browser-1..20）。
 */
const replicaPoolLookup = computed(() => {
  const buckets = new Map<
    string,
    { prefix: string; sep: string; image: string; ids: string[] }
  >()

  for (const c of props.containers) {
    if (c.composeProject?.trim()) continue
    const match = c.name.match(REPLICA_NAME_RE)
    if (!match) continue
    const prefix = match[1]
    const sep = match[2]
    const image = c.image.trim()
    const bucketKey = `${prefix}\0${image}`
    const existing = buckets.get(bucketKey)
    if (existing) {
      existing.ids.push(c.id)
    } else {
      buckets.set(bucketKey, { prefix, sep, image, ids: [c.id] })
    }
  }

  const byContainerId = new Map<string, ReplicaPoolMeta>()
  for (const bucket of buckets.values()) {
    if (bucket.ids.length < 3) continue
    const meta: ReplicaPoolMeta = {
      key: `pool:${bucket.prefix}::${bucket.image}`,
      label: `${bucket.prefix}${bucket.sep}*`,
      image: bucket.image,
    }
    for (const id of bucket.ids) {
      byContainerId.set(id, meta)
    }
  }
  return byContainerId
})

const hasAnyGroups = computed(
  () =>
    props.containers.some((c) => Boolean(c.composeProject?.trim())) ||
    replicaPoolLookup.value.size > 0,
)

const hasActiveSearch = computed(() => keyword.value.trim().length > 0)

function sortContainers(list: DockerContainer[]): DockerContainer[] {
  return [...list].sort((a, b) => {
    if (sortMode.value === 'mem_desc') {
      const diff = (b.memMb ?? -1) - (a.memMb ?? -1)
      if (diff !== 0) return diff
    } else if (sortMode.value === 'cpu_desc') {
      const diff = (b.cpuPct ?? -1) - (a.cpuPct ?? -1)
      if (diff !== 0) return diff
    }
    return compareNamesNaturally(a.name, b.name)
  })
}

const filteredContainers = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  const matched = props.containers.filter((c) => {
    if (filter.value === 'abnormal' && !isAbnormal(c)) return false
    if (filter.value === 'running' && c.state !== 'running') return false
    if (onlyPublishedPorts.value && getPublishedPorts(c.ports).length === 0) return false
    if (kw) {
      return (
        c.id.toLowerCase().includes(kw) ||
        c.name.toLowerCase().includes(kw) ||
        c.composeProject?.toLowerCase().includes(kw) ||
        (c.composeService ?? '').toLowerCase().includes(kw) ||
        c.image.toLowerCase().includes(kw) ||
        c.ports.some((p) => p.toLowerCase().includes(kw))
      )
    }
    return true
  })
  return sortContainers(matched)
})

function buildAggregateStats(items: DockerContainer[]) {
  const seenPorts = new Set<string>()
  const ports: string[] = []
  let totalMemMb = 0
  let memCount = 0
  let totalCpuPct = 0
  let hasCpu = false
  let running = 0
  let abnormal = 0
  let oldestRunningTs = Number.POSITIVE_INFINITY
  let oldestRunningRaw = ''
  let fallbackStartedAt = ''

  for (const c of items) {
    for (const p of getPublishedPorts(c.ports)) {
      if (!seenPorts.has(p)) {
        seenPorts.add(p)
        ports.push(p)
      }
    }
    if (c.memMb !== null && Number.isFinite(c.memMb)) {
      totalMemMb += c.memMb
      memCount += 1
    }
    if (c.cpuPct !== null && Number.isFinite(c.cpuPct)) {
      totalCpuPct += c.cpuPct
      hasCpu = true
    }
    if (c.state === 'running') {
      running += 1
      if (c.startedAt) {
        const ts = Date.parse(c.startedAt)
        if (Number.isFinite(ts) && ts < oldestRunningTs) {
          oldestRunningTs = ts
          oldestRunningRaw = c.startedAt
        } else if (!oldestRunningRaw) {
          oldestRunningRaw = c.startedAt
        }
      }
    }
    if (!fallbackStartedAt && c.startedAt) {
      fallbackStartedAt = c.startedAt
    }
    if (isAbnormal(c)) {
      abnormal += 1
    }
  }

  return {
    ports,
    totalMemMb,
    hasMem: memCount > 0,
    avgMemMb: memCount > 0 ? totalMemMb / memCount : null,
    totalCpuPct,
    hasCpu,
    runningCount: running,
    abnormalCount: abnormal,
    oldestStartedAt: oldestRunningRaw || fallbackStartedAt,
  }
}

interface ContainerGroup extends ReturnType<typeof buildAggregateStats> {
  key: string
  kind: GroupKind
  title: string
  workdir: string
  imageLabel: string
  items: DockerContainer[]
  total: number
}

function getGroupKeyForContainer(c: DockerContainer): string {
  const project = c.composeProject?.trim()
  if (project) return `compose:${project}`
  return replicaPoolLookup.value.get(c.id)?.key ?? '__standalone__'
}

// Project identity and action scope must not change when a filter matches only one service.
const groupedContainers = computed<ContainerGroup[]>(() => {
  const groups = new Map<string, { total: number; workdir: string; items: DockerContainer[] }>()
  for (const ctr of props.containers) {
    const key = getGroupKeyForContainer(ctr)
    const group = groups.get(key) ?? { total: 0, workdir: '', items: [] }
    group.total++
    group.workdir ||= ctr.composeWorkdir ?? ''
    groups.set(key, group)
  }
  for (const ctr of filteredContainers.value) {
    groups.get(getGroupKeyForContainer(ctr))?.items.push(ctr)
  }
  const result: ContainerGroup[] = []
  for (const [key, { items, workdir, total }] of groups) {
    const first = items[0]
    if (!first) continue
    const project = first.composeProject?.trim()
    const pool = replicaPoolLookup.value.get(first.id)
    const image = splitImageTag(pool?.image ?? '')
    result.push({
      key, items, total,
      kind: project ? 'compose' : pool ? 'pool' : 'standalone',
      title: project || pool?.label || '独立容器',
      workdir: project ? workdir : '',
      imageLabel: image.tag ? `${image.repo}:${image.tag}` : image.repo,
      ...buildAggregateStats(items),
    })
  }
  return result.sort(compareGroups)
})

const kindRank: Record<GroupKind, number> = { compose: 0, standalone: 1, pool: 2 }
function compareGroups(a: ContainerGroup, b: ContainerGroup): number {
  return kindRank[a.kind] - kindRank[b.kind] || compareNamesNaturally(a.title, b.title)
}

const appCards = computed(() => {
  const cards = groupedContainers.value.flatMap((group) => {
    if (group.kind !== 'standalone') return [group]
    return group.items.map((ctr) => ({
      ...group,
      key: `standalone:${ctr.id}`,
      title: ctr.name,
      total: 1,
      items: [ctr],
      ...buildAggregateStats([ctr]),
    }))
  })
  return cards.sort((a, b) => {
    if (sortMode.value === 'mem_desc') {
      return (b.hasMem ? b.totalMemMb : -1) - (a.hasMem ? a.totalMemMb : -1) || compareNamesNaturally(a.title, b.title)
    }
    if (sortMode.value === 'cpu_desc') {
      return (b.hasCpu ? b.totalCpuPct : -1) - (a.hasCpu ? a.totalCpuPct : -1) || compareNamesNaturally(a.title, b.title)
    }
    return Number(b.abnormalCount > 0) - Number(a.abnormalCount > 0) || compareGroups(a, b)
  })
})

function cardStatusDotClass(card: ContainerGroup): string {
  if (card.items.some((c) => c.state !== 'running' && c.state !== 'restarting' && c.state !== 'paused')) {
    return 'bg-status-danger'
  }
  if (card.items.some((c) => c.health === 'unhealthy' || c.restarts >= 5)) {
    return 'bg-status-danger'
  }
  if (
    card.items.some(
      (c) => c.state === 'restarting' || c.state === 'paused' || c.health === 'starting',
    )
  ) {
    return 'bg-status-warn'
  }
  return 'bg-status-ok'
}

const focusedContainer = computed(() => props.focusId
  ? props.containers.find(c => c.id === props.focusId) ?? props.containers.find(c => c.name === props.focusId)
  : undefined)

function isFocused(ctr: DockerContainer) {
  return ctr.id === focusedContainer.value?.id
}

function isGroupCollapsed(group: ContainerGroup): boolean {
  if (hasActiveSearch.value) return false
  const override = groupCollapseOverrides.value.get(group.key)
  if (override !== undefined) return override
  return group.kind === 'pool'
}

const collapsibleGroups = computed(() => groupedContainers.value.filter(
  group => viewMode.value === 'list' || group.kind !== 'standalone',
))
const allGroupsCollapsed = computed(() => collapsibleGroups.value.every(isGroupCollapsed))

function toggleGroupCollapse(group: ContainerGroup) {
  if (!hasActiveSearch.value) groupCollapseOverrides.value.set(group.key, !isGroupCollapsed(group))
}

function toggleAllGroups() {
  const collapsed = !allGroupsCollapsed.value
  for (const group of collapsibleGroups.value) groupCollapseOverrides.value.set(group.key, collapsed)
}

watch(() => props.host.id, () => {
  drawerOpen.value = composeEditorOpen.value = false
  activeContainerName.value = editingComposeProject.value = null
  groupCollapseOverrides.value.clear()
})

// Resolve against unfiltered data. Watch stable keys to handle delayed plugin data and
// membership changes, without undoing a user's subsequent filters on every poll.
watch(
  [() => props.host.id, () => props.focusId, () => focusedContainer.value?.id,
    () => focusedContainer.value && getGroupKeyForContainer(focusedContainer.value)],
  () => {
    const target = focusedContainer.value
    if (!target) return
    filter.value = 'all'
    onlyPublishedPorts.value = false
    keyword.value = ''
    groupCollapseOverrides.value.set(getGroupKeyForContainer(target), false)
  },
  { immediate: true },
)

function formatContainerState(state: string): string {
  switch (state.toLowerCase()) {
    case 'running':
      return '运行中'
    case 'exited':
      return '已退出'
    case 'restarting':
      return '重启中'
    case 'dead':
      return '已终止'
    case 'created':
      return '已创建'
    case 'paused':
      return '已暂停'
    default:
      return state
  }
}

function statusDotClass(c: DockerContainer): string {
  if (c.state === 'running') {
    if (c.health === 'unhealthy') return 'bg-status-danger'
    if (c.health === 'starting') return 'bg-status-warn'
    return 'bg-status-ok'
  }
  if (c.state === 'restarting' || c.state === 'paused') return 'bg-status-warn'
  return 'bg-status-danger'
}

function openContainerDrawer(c: DockerContainer, tab: 'logs' | 'inspect' = 'logs') {
  activeContainerName.value = c.name
  initialTab.value = tab
  drawerOpen.value = true
}

function openComposeEditor(project: string) {
  drawerOpen.value = false
  editingComposeProject.value = project
  composeEditorOpen.value = true
}
</script>

<template>
  <div class="space-y-3">
    <CollectorStatusNotice
      v-if="isCollectorDegraded"
      :state="collectorState"
      label="Docker 容器"
    />

    <InkCard
      v-if="containers.length === 0 && !isCollectorDegraded"
      :seed="`docker-none-${host.id}`"
      padding="md"
    >
      <div class="flex items-center gap-2 text-xs text-ink-muted">
        <Box class="h-4 w-4 text-ink-faint" />
        <span class="font-hand text-[13.5px] font-semibold text-ink-2">
          当前主机未检测到运行或历史 Docker 容器
        </span>
      </div>
    </InkCard>

    <template v-else-if="containers.length > 0">
      <!-- 简洁单行控制与汇总条 -->
      <div class="flex flex-wrap items-center justify-between gap-2 max-sm:[&_button]:min-h-[38px] max-sm:[&_button]:text-[12px] max-sm:[&_input]:min-h-[38px] max-sm:[&_select]:min-h-[38px]">
        <div class="flex flex-wrap items-center gap-1.5 max-sm:[&>span]:w-full">
          <!-- 实时汇总胶囊 -->
          <span
            class="font-mono-num inline-flex h-7 items-center gap-1.5 rounded-md border border-border bg-muted/40 px-2.5 text-[11.5px] text-ink-2"
          >
            <span
              class="h-1.5 w-1.5 shrink-0 rounded-full"
              :class="abnormalCount > 0 ? 'bg-status-danger' : 'bg-status-ok'"
            />
            <span class="font-medium text-ink">
              {{
                runningCount === containers.length
                  ? `${runningCount} 运行中`
                  : `${runningCount}/${containers.length} 运行中`
              }}
            </span>
            <template v-if="totalStats.hasMem">
              <span class="text-ink-faint">·</span>
              <span class="font-medium text-ink">{{ formatMemoryMb(totalStats.memMb) }}</span>
            </template>
            <template v-if="totalStats.hasCpu && totalStats.cpu >= 0.5">
              <span class="text-ink-faint">·</span>
              <span>CPU {{ totalStats.cpu.toFixed(1) }}%</span>
            </template>
          </span>

          <!-- 仅存在异常容器或手动切换时展示状态过滤胶囊 -->
          <template v-if="abnormalCount > 0 || filter !== 'all'">
            <Button
              size="xs"
              class="h-7"
              :variant="filter === 'all' ? 'default' : 'outline'"
              @click="filter = 'all'"
            >
              全部 ({{ containers.length }})
            </Button>
            <Button
              size="xs"
              class="h-7"
              :variant="filter === 'running' ? 'default' : 'outline'"
              @click="filter = 'running'"
            >
              运行中 ({{ runningCount }})
            </Button>
            <Button
              v-if="abnormalCount > 0 || filter === 'abnormal'"
              size="xs"
              class="h-7"
              :variant="filter === 'abnormal' ? 'destructive' : 'destructive-outline'"
              @click="filter = 'abnormal'"
            >
              异常 ({{ abnormalCount }})
            </Button>
          </template>
        </div>

        <div class="flex flex-wrap items-center gap-1.5">
          <!-- 搜索框 -->
          <div class="w-40 max-sm:min-w-[145px] max-sm:flex-1 sm:w-44 lg:w-48">
            <Input
              v-model="keyword"
              size="sm"
              aria-label="搜索项目、服务、容器、镜像或端口"
              placeholder="项目、容器、镜像或端口…"
            />
          </div>

          <!-- 仅对外端口筛选胶囊 -->
          <button
            type="button"
            class="inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border px-2 text-[11px] font-medium whitespace-nowrap transition-colors"
            :class="
              onlyPublishedPorts
                ? 'border-primary bg-secondary text-foreground'
                : 'border-border bg-card text-muted-foreground hover:bg-accent hover:text-foreground'
            "
            @click="onlyPublishedPorts = !onlyPublishedPorts"
          >
            <Globe class="h-3 w-3 shrink-0" />
            <span>仅对外端口</span>
            <span class="font-mono-num">({{ publishedCount }})</span>
          </button>

          <!-- 排序选择 -->
          <label
            v-if="hasAnyMetrics"
            class="inline-flex items-center gap-1 text-xs text-ink-muted"
          >
            <ArrowUpDown class="h-3 w-3 shrink-0" />
            <select
              v-model="sortMode"
              aria-label="容器排序方式"
              class="h-7 rounded-md border border-border bg-card px-2 text-[11.5px] text-foreground focus:border-ring focus:outline-none"
            >
              <option value="default">默认</option>
              <option value="mem_desc">内存↓</option>
              <option value="cpu_desc">CPU↓</option>
            </select>
          </label>

          <!-- 卡片 / 列表视图切换 -->
          <div
            role="group"
            aria-label="容器视图切换"
            class="inline-flex h-7 items-center rounded-md border border-border bg-muted/40 p-0.5 max-sm:min-h-[44px]"
          >
            <button
              type="button"
              class="inline-flex h-5.5 cursor-pointer items-center gap-1 rounded px-2 text-[11px] font-medium whitespace-nowrap transition-colors"
              :class="
                viewMode === 'cards'
                  ? 'bg-card text-foreground shadow-xs'
                  : 'text-muted-foreground hover:text-foreground'
              "
              @click="viewMode = 'cards'"
            >
              <LayoutGrid class="h-3 w-3" />
              卡片
            </button>
            <button
              type="button"
              class="inline-flex h-5.5 cursor-pointer items-center gap-1 rounded px-2 text-[11px] font-medium whitespace-nowrap transition-colors"
              :class="
                viewMode === 'list'
                  ? 'bg-card text-foreground shadow-xs'
                  : 'text-muted-foreground hover:text-foreground'
              "
              @click="viewMode = 'list'"
            >
              <List class="h-3 w-3" />
              列表
            </button>
          </div>

          <!-- 全部折叠 / 全部展开 -->
          <Button
            v-if="hasAnyGroups && collapsibleGroups.length && !hasActiveSearch"
            size="icon-sm"
            variant="outline"
            :title="allGroupsCollapsed ? '全部展开分组' : '全部折叠分组'"
            :aria-label="allGroupsCollapsed ? '全部展开分组' : '全部折叠分组'"
            @click="toggleAllGroups"
          >
            <ChevronsUpDown v-if="allGroupsCollapsed" class="h-3.5 w-3.5" />
            <ChevronsDownUp v-else class="h-3.5 w-3.5" />
          </Button>
        </div>
      </div>

      <InkCard
        v-if="filteredContainers.length === 0"
        :seed="`docker-filter-empty-${host.id}`"
        padding="md"
      >
        <p class="font-hand text-sm font-semibold text-ink-2">当前筛选条件下无匹配容器</p>
      </InkCard>

      <!-- ================================================================
           默认视图：多列逻辑应用/栈卡片栅格
           ================================================================ -->
      <div
        v-else-if="viewMode === 'cards'"
        class="grid grid-cols-[repeat(auto-fill,minmax(min(100%,320px),1fr))] gap-3"
      >
        <InkCard
          v-for="card in appCards"
          :key="card.key"
          :seed="`docker-card-${host.id}-${card.key}`"
          density="crisp"
          padding="none"
          :selected="card.items.some(isFocused)"
          :status="card.abnormalCount > 0 ? 'danger' : 'none'"
          class="flex h-full flex-col [&>div:last-child]:flex [&>div:last-child]:h-full [&>div:last-child]:flex-1 [&>div:last-child]:flex-col"
        >
          <div class="flex flex-1 flex-col gap-2.5 p-3">
            <!-- Layer 1: Header（状态点 + 标题 + 类型计数 + 右侧对外端口） -->
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0 flex-1 space-y-1">
                <div class="flex min-w-0 items-center gap-1.5">
                  <span
                    class="h-2 w-2 shrink-0 rounded-full"
                    :class="cardStatusDotClass(card)"
                  />
                  <h3
                    class="font-mono-num truncate text-[13.5px] font-semibold text-ink"
                    :title="card.title"
                  >
                    {{ card.title }}
                  </h3>
                </div>

                <div class="flex flex-wrap items-center gap-1">
                  <span
                    class="font-mono-num inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[10px] font-medium leading-none"
                    :class="
                      card.kind === 'compose'
                        ? 'border-[var(--ds-blue-400)] bg-[var(--ds-blue-100)] text-[var(--ds-blue-900)]'
                        : card.kind === 'pool'
                          ? 'border-[var(--ds-teal-400)] bg-[var(--ds-teal-100)] text-[var(--ds-teal-900)]'
                          : 'border-[var(--ds-purple-400)] bg-[var(--ds-purple-100)] text-[var(--ds-purple-900)]'
                    "
                  >
                    <FolderKanban v-if="card.kind === 'compose'" class="h-2.5 w-2.5 shrink-0" />
                    <Layers v-else-if="card.kind === 'pool'" class="h-2.5 w-2.5 shrink-0" />
                    <Box v-else class="h-2.5 w-2.5 shrink-0" />
                    <template v-if="card.kind === 'compose'">
                      Compose · {{ card.runningCount }}/{{ card.items.length }}
                    </template>
                    <template v-else-if="card.kind === 'pool'">
                      工作池 · {{ card.runningCount }}/{{ card.items.length }}
                    </template>
                    <template v-else>独立</template>
                  </span>
                  <Badge v-if="card.items.length !== card.total" variant="outline" size="xs">
                    匹配 {{ card.items.length }}/{{ card.total }}
                  </Badge>
                  <Badge
                    v-if="card.abnormalCount > 0"
                    variant="danger"
                    size="xs"
                    mono
                  >
                    异常 {{ card.abnormalCount }}
                  </Badge>
                </div>
              </div>

              <!-- 对外发布端口（最多 3 个 + +N） -->
              <div
                v-if="card.ports.length > 0"
                class="flex max-w-[46%] shrink-0 flex-wrap items-center justify-end gap-1"
              >
                <span
                  v-for="p in card.ports.slice(0, 3)"
                  :key="p"
                  class="max-w-full break-all font-mono-num rounded border border-[var(--ds-blue-400)] bg-[var(--ds-blue-100)] px-1.5 py-0.5 text-[10.5px] font-semibold leading-none text-[var(--ds-blue-900)]"
                >
                  {{ p }}
                </span>
                <span
                  v-if="card.ports.length > 3"
                  class="font-mono-num text-[10px] text-ink-muted"
                >
                  +{{ card.ports.length - 3 }}
                </span>
              </div>
            </div>

            <!-- Layer 2: Metrics Strip（总内存 + CPU + 运行时长 + Compose 工作目录） -->
            <div class="space-y-0.5">
              <div class="font-mono-num flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[11px]">
                <span
                  :class="
                    card.hasMem && card.totalMemMb >= 2048
                      ? 'font-semibold text-status-warn'
                      : card.hasMem
                        ? 'font-medium text-ink'
                        : 'text-ink-faint'
                  "
                >
                  {{ card.hasMem ? formatMemoryMb(card.totalMemMb) : '—' }}
                </span>
                <span class="text-ink-faint">·</span>
                <span
                  :class="
                    card.hasCpu && card.totalCpuPct >= 50
                      ? 'font-semibold text-status-warn'
                      : card.hasCpu && card.totalCpuPct >= 1
                        ? 'text-ink-2'
                        : 'text-ink-faint'
                  "
                >
                  CPU {{ card.hasCpu ? `${card.totalCpuPct.toFixed(1)}%` : '—' }}
                </span>
                <span class="text-ink-faint">·</span>
                <span
                  class="text-ink-muted"
                  :title="formatFullLocalTime(card.oldestStartedAt)"
                >
                  {{
                    card.runningCount > 0 && card.oldestStartedAt
                      ? `运行 ${formatUptimeSince(card.oldestStartedAt)}`
                      : formatContainerState(card.items[0]?.state || '未运行')
                  }}
                </span>
              </div>

              <div
                v-if="card.kind === 'compose' && card.workdir"
                class="font-mono-num truncate text-[10.5px] text-ink-faint"
                :title="card.workdir"
              >
                {{ card.workdir }}
              </div>
            </div>

            <!-- Layer 3: Inner Container Micro-List（flex-1 撑开对齐底部） -->
            <div class="min-h-0 flex-1">
              <!-- Clicking an individual member always opens that container, not the project. -->
              <template v-if="card.kind !== 'standalone'">
                <button type="button" :aria-expanded="!isGroupCollapsed(card)" :disabled="hasActiveSearch"
                  class="flex min-h-7 w-full cursor-pointer items-center gap-1.5 rounded-md px-1 text-left text-[11px] font-medium text-ink-2 hover:bg-muted disabled:cursor-default max-sm:min-h-10"
                  @click="toggleGroupCollapse(card)">
                  <ChevronRight v-if="isGroupCollapsed(card)" class="h-3.5 w-3.5 shrink-0" />
                  <ChevronDown v-else class="h-3.5 w-3.5 shrink-0" />
                  {{ card.kind === 'compose' ? '服务容器' : '工作池副本' }} ({{ card.items.length }})
                  <span v-if="card.kind === 'pool' && card.avgMemMb !== null" class="ml-auto text-ink-muted">
                    均值 {{ formatMemoryMb(card.avgMemMb) }}/个
                  </span>
                  <span v-else class="ml-auto text-ink-muted">{{ isGroupCollapsed(card) ? '展开' : '日志 / 详情' }}</span>
                </button>
                <p v-if="card.kind === 'pool'" class="mb-1 truncate px-1 font-mono-num text-[11px] text-ink-muted" :title="card.imageLabel">
                  镜像 {{ card.imageLabel }} · {{ card.abnormalCount ? `${card.abnormalCount} 个异常` : '全部运行正常' }}
                </p>
                <div v-if="!isGroupCollapsed(card)" class="max-h-72 space-y-1 overflow-y-auto rounded-md border border-border/60 bg-muted/20 p-1">
                  <div v-for="ctr in card.items" :key="ctr.id"
                    :data-focus-id="isFocused(ctr) ? focusId : ctr.id"
                    class="flex items-center gap-1 rounded px-1 transition-colors hover:bg-muted/60"
                    :class="focusFrameClass(isFocused(ctr))">
                    <button type="button" class="flex min-h-11 min-w-0 flex-1 cursor-pointer items-center gap-1.5 py-1 text-left"
                      :aria-label="`查看 ${ctr.name} 日志与详情`" :title="`${ctr.name} · ${ctr.image}`" @click="openContainerDrawer(ctr)">
                      <span class="h-1.5 w-1.5 shrink-0 rounded-full" :class="statusDotClass(ctr)" />
                      <span class="min-w-0 flex-1 font-mono-num">
                        <span class="block truncate text-xs font-medium text-ink">{{ ctr.name }}</span>
                        <span class="block truncate text-[10.5px] text-ink-muted">
                          <template v-if="ctr.composeService">{{ ctr.composeService }} · </template>{{ ctr.image }}
                        </span>
                      </span>
                      <span class="flex shrink-0 flex-col items-end gap-0.5 text-[10.5px]">
                        <span v-if="ctr.health === 'unhealthy'" class="font-medium text-status-danger">不健康</span>
                        <span v-else-if="ctr.state !== 'running' || ctr.health === 'starting'"
                          :class="ctr.state === 'paused' || ctr.state === 'restarting' || ctr.health === 'starting' ? 'text-status-warn' : 'text-status-danger'">
                          {{ ctr.health === 'starting' ? '健康检查中' : formatContainerState(ctr.state) }}
                        </span>
                        <span v-else class="font-mono-num" :class="ctr.memMb !== null && ctr.memMb >= 1024 ? 'text-status-warn' : 'text-ink-2'">
                          {{ ctr.memMb !== null ? formatMemoryMb(ctr.memMb) : '运行中' }}
                        </span>
                        <span v-if="ctr.restarts" :class="ctr.restarts >= 5 ? 'text-status-danger' : 'text-status-warn'">重启 {{ ctr.restarts }}</span>
                      </span>
                      <Terminal class="mx-1 h-3.5 w-3.5 shrink-0 text-ink-muted" />
                    </button>
                    <HostActionMenu :host-id="host.id" :target="ctr" />
                  </div>
                </div>
              </template>

              <!-- 3B. 独立容器精简详情块 -->
              <button
                v-else-if="card.kind === 'standalone' && card.items[0]"
                type="button"
                :data-focus-id="isFocused(card.items[0]) ? focusId : card.items[0].id"
                class="flex w-full cursor-pointer flex-col gap-1 rounded-md border border-border/60 bg-muted/20 px-2.5 py-2 text-left transition-colors hover:bg-muted/55"
                :class="focusFrameClass(isFocused(card.items[0]))"
                @click="openContainerDrawer(card.items[0])"
              >
                <div class="flex w-full min-w-0 items-center gap-1.5" :title="card.items[0].image">
                  <span class="font-mono-num truncate text-[11.5px] font-medium text-ink-2">
                    {{ splitImageTag(card.items[0].image).repo }}
                  </span>
                  <span
                    v-if="splitImageTag(card.items[0].image).tag"
                    class="max-w-[45%] truncate font-mono-num rounded border border-border bg-card px-1 py-0.5 text-[10px] leading-none text-ink-muted"
                  >
                    :{{ splitImageTag(card.items[0].image).tag }}
                  </span>
                </div>
                <div class="flex items-center justify-between gap-2 text-[10.5px] text-ink-faint">
                  <span>点击查看实时日志与配置</span>
                  <Badge
                    v-if="card.items[0].restarts > 0"
                    :variant="card.items[0].restarts >= 5 ? 'danger' : 'warn'"
                    size="xs"
                    mono
                  >
                    重启 {{ card.items[0].restarts }}
                  </Badge>
                </div>
              </button>

            </div>

            <!-- Layer 4: Footer（mt-auto 齐平卡片底边） -->
            <div class="mt-auto flex flex-wrap items-center justify-between gap-1 border-t border-border/60 pt-2 max-sm:[&_button]:min-h-[44px] max-sm:[&_button]:min-w-[44px] max-sm:[&_button]:text-[13px]">
              <template v-if="card.kind === 'compose'">
                <Button size="xs" variant="ghost" class="px-1.5 text-ink-2"
                  title="编辑 docker-compose.yml" @click="openComposeEditor(card.title)">
                  <FileCode2 class="h-3.5 w-3.5" />编辑 Compose
                </Button>
              </template>
              <template v-else-if="card.kind === 'standalone' && card.items[0]">
                <Button size="xs" variant="ghost" class="px-1.5 text-ink-2" @click="openContainerDrawer(card.items[0])">
                  <Terminal class="h-3.5 w-3.5" />日志
                </Button>
                <Button size="xs" variant="ghost" class="px-1.5 text-ink-2" @click="openContainerDrawer(card.items[0], 'inspect')">
                  <HardDrive class="h-3.5 w-3.5" />详情
                </Button>
              </template>
              <Button v-else size="xs" variant="ghost" :disabled="hasActiveSearch" @click="toggleGroupCollapse(card)">
                <ChevronDown v-if="isGroupCollapsed(card)" class="h-3 w-3" />
                <ChevronUp v-else class="h-3 w-3" />{{ isGroupCollapsed(card) ? '展开副本' : '收起副本' }}
              </Button>
              <Button variant="ghost" size="xs" class="ml-auto px-1.5 text-marker hover:text-marker"
                :title="`准备 ${card.title} 的 AI 诊断草稿`" @click="diagnoseDockerCard(card)">
                <Sparkles class="h-3.5 w-3.5" />AI 诊断
              </Button>
              <HostActionMenu v-if="card.kind === 'compose'" :host-id="host.id"
                :target="{ project: card.title, workdir: card.workdir, total: card.total }" />
              <HostActionMenu v-else-if="card.kind === 'standalone' && card.items[0]" :host-id="host.id" :target="card.items[0]" />
            </div>
          </div>
        </InkCard>
      </div>

      <!-- ================================================================
           列表视图：保留 Phase 7.1 高密度紧凑 6 列表格
           ================================================================ -->
      <InkCard
        v-else
        :seed="`docker-table-${host.id}`"
        density="crisp"
        padding="none"
      >
        <div class="overflow-x-auto">
          <table class="w-full border-collapse text-left text-xs max-md:block md:min-w-[680px]">
            <thead class="max-md:hidden">
              <tr class="border-b border-border bg-muted/40 text-[11px] text-ink-muted">
                <th class="py-2 pl-3 pr-2 font-medium">容器名称</th>
                <th class="py-2 px-2 font-medium">运行时长</th>
                <th v-if="hasAnyMetrics" class="py-2 px-2 text-right font-medium">CPU / 内存</th>
                <th class="py-2 px-2 font-medium">镜像与版本</th>
                <th class="py-2 px-2 font-medium">对外端口</th>
                <th class="w-[104px] py-2 pl-2 pr-3 text-right font-medium">操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-border/60 max-md:block max-md:[&_button]:min-h-10 max-md:[&_button]:min-w-10">
              <template v-for="group in groupedContainers" :key="group.key">
                <!-- 可折叠分组头（Compose / 独立容器 / 自动识别工作池） -->
                <tr
                  v-if="hasAnyGroups"
                  class="cursor-pointer bg-muted/30 transition-colors hover:bg-muted/55 max-md:block"
                  @click="toggleGroupCollapse(group)"
                >
                  <td
                    :colspan="hasAnyMetrics ? 6 : 5"
                    class="px-3 py-1.5 max-md:block"
                  >
                    <div class="flex flex-wrap items-center justify-between gap-2">
                      <div class="flex min-w-0 flex-wrap items-center gap-1.5 text-[11.5px] font-semibold text-ink-2">
                        <ChevronRight
                          v-if="isGroupCollapsed(group)"
                          class="h-3.5 w-3.5 shrink-0 text-ink-muted"
                        />
                        <ChevronDown
                          v-else
                          class="h-3.5 w-3.5 shrink-0 text-ink-muted"
                        />
                        <FolderKanban
                          v-if="group.kind === 'compose'"
                          class="h-3.5 w-3.5 shrink-0 text-ink-muted"
                        />
                        <Layers
                          v-else-if="group.kind === 'pool'"
                          class="h-3.5 w-3.5 shrink-0 text-ink-muted"
                        />
                        <Box v-else class="h-3.5 w-3.5 shrink-0 text-ink-muted" />

                        <button type="button" class="cursor-pointer break-all font-mono-num text-ink"
                          :aria-expanded="!isGroupCollapsed(group)" :disabled="hasActiveSearch" @click.stop="toggleGroupCollapse(group)">
                          {{ group.title }}
                        </button>
                        <Badge v-if="group.kind === 'compose'" variant="outline" size="xs">Compose</Badge>

                        <Badge
                          v-if="group.kind === 'pool'"
                          variant="outline"
                          size="xs"
                          class="font-normal text-ink-muted"
                        >
                          工作池
                        </Badge>

                        <Badge variant="secondary" size="xs" mono>
                          {{ group.items.length === group.total ? `${group.total} 个` : `匹配 ${group.items.length}/${group.total}` }}
                        </Badge>

                        <Badge
                          v-if="group.abnormalCount > 0"
                          variant="danger"
                          size="xs"
                          mono
                        >
                          异常 {{ group.abnormalCount }}
                        </Badge>

                        <!-- 组内聚合对外端口（最多 3 个 + +N） -->
                        <template v-if="group.ports.length > 0">
                          <span
                            v-for="p in group.ports.slice(0, 3)"
                            :key="p"
                            class="font-mono-num rounded border border-border bg-card/80 px-1 py-0.5 text-[10px] font-medium leading-none text-ink-2"
                          >
                            {{ p }}
                          </span>
                          <span
                            v-if="group.ports.length > 3"
                            class="font-mono-num text-[10px] font-normal text-ink-muted"
                          >
                            +{{ group.ports.length - 3 }}
                          </span>
                        </template>

                        <!-- 组内聚合内存与活跃 CPU -->
                        <span
                          v-if="group.hasMem || (group.hasCpu && group.totalCpuPct >= 0.5)"
                          class="font-mono-num inline-flex items-center gap-1 text-[10.5px] font-normal text-ink-muted"
                        >
                          <span v-if="group.hasMem" class="font-medium text-ink-2">
                            {{ formatMemoryMb(group.totalMemMb) }}
                          </span>
                          <span
                            v-if="group.hasMem && group.hasCpu && group.totalCpuPct >= 0.5"
                            class="text-ink-faint"
                          >
                            ·
                          </span>
                          <span v-if="group.hasCpu && group.totalCpuPct >= 0.5">
                            CPU {{ group.totalCpuPct.toFixed(1) }}%
                          </span>
                        </span>

                        <!-- 宽屏附带工作目录（Compose）或镜像名（工作池） -->
                        <span
                          v-if="(group.workdir || group.imageLabel)"
                          class="hidden max-w-[260px] truncate font-mono-num text-[10.5px] font-normal text-ink-muted xl:inline"
                          :title="(group.workdir || group.imageLabel)"
                        >
                          · {{ (group.workdir || group.imageLabel) }}
                        </span>
                      </div>

                      <!-- Compose 整组操作按钮（阻止冒泡，避免误折叠分组） -->
                      <div
                        v-if="group.kind === 'compose'"
                        class="flex flex-wrap items-center gap-1"
                        @click.stop
                      >
                        <Button
                          size="xs"
                          variant="ghost"
                          class="h-6 px-1.5 text-[11px] text-ink-2 hover:text-ink"
                          title="编辑 docker-compose.yml"
                          @click="openComposeEditor(group.title)"
                        >
                          <FileCode2 class="h-3 w-3" />
                          编辑 Compose
                        </Button>
                        <HostActionMenu :host-id="host.id" :target="{ project: group.title, workdir: group.workdir, total: group.total }" />
                      </div>
                    </div>
                  </td>
                </tr>

                <!-- 容器行（点击行打开实时日志与 Inspect 详情抽屉） -->
                <template v-if="!hasAnyGroups || !isGroupCollapsed(group)">
                  <tr
                    v-for="ctr in group.items"
                    :key="ctr.id"
                    :data-focus-id="isFocused(ctr) ? focusId : ctr.id"
                    class="cursor-pointer transition-colors hover:bg-surface-hover max-md:grid max-md:grid-cols-[minmax(0,1fr)_auto] max-md:items-center max-md:px-2 max-md:py-1.5 max-md:[&>td]:px-1"
                    :class="[
                      ctr.state !== 'running' && !isFocused(ctr) ? 'opacity-75' : '',
                      focusFrameClass(isFocused(ctr)),
                    ]"
                    @click="openContainerDrawer(ctr)"
                  >
                    <!-- 1. 容器名称 + 状态圆点 -->
                    <td class="py-1.5 pl-3 pr-2 max-md:col-span-2">
                      <div class="flex items-center gap-2">
                        <span
                          class="h-2 w-2 shrink-0 rounded-full"
                          :class="statusDotClass(ctr)"
                          :title="formatContainerState(ctr.state)"
                        />
                        <span class="min-w-0 font-mono-num md:max-w-[260px]">
                          <span class="block truncate font-medium text-ink" :title="ctr.name">{{ ctr.name }}</span>
                          <span v-if="ctr.composeService && ctr.composeService !== ctr.name" class="block truncate text-[10.5px] text-ink-muted">
                            服务 · {{ ctr.composeService }}
                          </span>
                        </span>
                        <Badge
                          v-if="ctr.health === 'unhealthy'"
                          variant="danger"
                          size="xs"
                        >
                          不健康
                        </Badge>
                        <Badge
                          v-if="ctr.restarts > 0"
                          :variant="ctr.restarts >= 5 ? 'danger' : 'warn'"
                          size="xs"
                          mono
                        >
                          重启 {{ ctr.restarts }}
                        </Badge>
                      </div>
                    </td>

                    <!-- 2. 运行时长 -->
                    <td
                      class="whitespace-nowrap py-1.5 px-2 font-mono-num text-[11px] text-ink-muted"
                      :title="formatFullLocalTime(ctr.startedAt)"
                    >
                      {{ ctr.state === 'running' ? formatUptimeSince(ctr.startedAt) : formatContainerState(ctr.state) }}
                    </td>

                    <!-- 3. CPU / 内存（内存主强调，空转 CPU 弱化） -->
                    <td
                      v-if="hasAnyMetrics"
                      class="whitespace-nowrap py-1.5 px-2 text-right font-mono-num text-[11px]"
                    >
                      <span
                        :class="
                          ctr.cpuPct !== null && ctr.cpuPct >= 50
                            ? 'font-semibold text-status-warn'
                            : ctr.cpuPct !== null && ctr.cpuPct >= 1
                              ? 'text-ink-2'
                              : 'text-ink-faint'
                        "
                      >
                        {{ ctr.cpuPct !== null ? `${ctr.cpuPct.toFixed(1)}%` : '—' }}
                      </span>
                      <span class="mx-1 text-ink-faint">·</span>
                      <span
                        :class="
                          ctr.memMb !== null && ctr.memMb >= 1024
                            ? 'font-semibold text-status-warn'
                            : ctr.memMb !== null
                              ? 'font-medium text-ink'
                              : 'text-ink-faint'
                        "
                      >
                        {{ ctr.memMb !== null ? formatMemoryMb(ctr.memMb) : '—' }}
                      </span>
                    </td>

                    <!-- 4. 镜像与版本（分离仓库名与 tag） -->
                    <td class="py-1.5 px-2 max-md:col-span-2" :title="ctr.image">
                      <div class="flex max-w-[280px] items-center gap-1">
                        <span class="font-mono-num truncate text-[11px] text-ink-2">
                          {{ splitImageTag(ctr.image).repo }}
                        </span>
                        <span
                          v-if="splitImageTag(ctr.image).tag"
                          class="max-w-[50%] truncate rounded border border-border bg-muted/50 px-1 py-0.5 font-mono-num text-[10px] leading-none text-ink-muted"
                        >
                          :{{ splitImageTag(ctr.image).tag }}
                        </span>
                      </div>
                    </td>

                    <!-- 5. 仅对外发布端口 -->
                    <td class="py-1.5 px-2">
                      <div class="flex max-w-[180px] flex-wrap items-center gap-1 break-all">
                        <template v-if="getPublishedPorts(ctr.ports).length > 0">
                          <span
                            v-for="p in getPublishedPorts(ctr.ports).slice(0, 2)"
                            :key="p"
                            class="font-mono-num rounded border border-border bg-secondary/70 px-1 py-0.5 text-[10.5px] font-medium text-ink"
                          >
                            {{ p }}
                          </span>
                          <span
                            v-if="getPublishedPorts(ctr.ports).length > 2"
                            class="font-mono-num text-[10px] text-ink-muted"
                          >
                            +{{ getPublishedPorts(ctr.ports).length - 2 }}
                          </span>
                        </template>
                        <span v-else class="text-[11px] text-ink-faint">—</span>
                      </div>
                    </td>

                    <td class="whitespace-nowrap py-1.5 pl-2 pr-3 text-right" @click.stop>
                      <div class="inline-flex items-center justify-end gap-1">
                        <Button size="xs" variant="ghost" class="text-ink-2" @click="openContainerDrawer(ctr)">
                          <Terminal class="h-3.5 w-3.5" />日志
                        </Button>
                        <Button size="icon-sm" variant="ghost" title="配置与挂载" aria-label="配置与挂载"
                          @click="openContainerDrawer(ctr, 'inspect')">
                          <HardDrive class="h-3.5 w-3.5" />
                        </Button>
                        <Button size="icon-sm" variant="ghost" class="text-marker hover:text-marker"
                          title="准备 AI 诊断草稿" aria-label="AI 诊断草稿" @click="diagnoseContainer(ctr)">
                          <Sparkles class="h-3.5 w-3.5" />
                        </Button>
                        <HostActionMenu :host-id="host.id" :target="ctr" />
                      </div>
                    </td>
                  </tr>
                </template>
              </template>
            </tbody>
          </table>
        </div>
      </InkCard>
    </template>

    <!-- 容器实时日志 & 配置挂载详情抽屉 -->
    <DockerContainerDrawer
      v-model:open="drawerOpen"
      :host="host"
      :container="activeContainer"
      :initial-tab="initialTab"
      @open-compose="openComposeEditor"
    />

    <!-- docker-compose.yml 编辑器 & Diff 预览抽屉 -->
    <DockerComposeEditorSheet
      v-model:open="composeEditorOpen"
      :host="host"
      :project="editingComposeProject"
    />
  </div>
</template>
