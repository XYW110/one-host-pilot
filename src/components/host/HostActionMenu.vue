<script setup lang="ts">
import { computed } from 'vue'
import { ChevronDown, Download, Ellipsis, Play, RotateCcw, Square } from 'lucide-vue-next'
import {
  DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuPortal,
  DropdownMenuRoot, DropdownMenuTrigger,
} from 'reka-ui'
import type { DockerContainer, SystemdUnit } from '@/types/domain'
import { useOpsStore } from '@/stores/ops'
import { Button } from '@/components/ui'

type Project = { project: string; workdir: string; total: number }
const props = defineProps<{
  hostId: string
  target: DockerContainer | SystemdUnit | Project
}>()
const ops = useOpsStore()
const project = computed(() => 'project' in props.target ? props.target : null)
const container = computed(() => 'image' in props.target ? props.target : null)
const unit = computed(() => 'activeState' in props.target ? props.target : null)
const name = computed(() => 'project' in props.target ? props.target.project : props.target.name)
const protectedUnit = computed(() => unit.value?.name === 'ohpd.service')

function restart() {
  if (project.value) ops.requestComposeAction(props.hostId, name.value, 'restart', project.value.workdir || undefined)
  else if (container.value) ops.requestDockerAction(props.hostId, container.value.id, 'restart')
  else if (unit.value) ops.requestSystemdAction(props.hostId, name.value, 'restart')
}

function update() {
  if (project.value) ops.requestComposeAction(props.hostId, name.value, 'update', project.value.workdir || undefined)
  else if (container.value) ops.requestDockerAction(props.hostId, container.value.id, 'update')
}

function stop() {
  if (unit.value?.activeState === 'active' && !protectedUnit.value) {
    ops.requestSystemdAction(props.hostId, name.value, 'stop')
  } else if (container.value?.state === 'running') {
    ops.requestDockerAction(props.hostId, container.value.id, 'stop')
  }
}
</script>

<template>
  <DropdownMenuRoot :modal="false">
    <DropdownMenuTrigger as-child :disabled="!!ops.pendingAction.value">
      <Button :size="project ? 'xs' : 'icon-sm'" variant="outline"
        class="max-sm:min-h-11 max-sm:min-w-11" :title="`${name} · 更多操作`" :aria-label="`${name} · 更多操作`" @click.stop>
        <template v-if="project">整组操作 <ChevronDown class="h-3 w-3" /></template>
        <Ellipsis v-else class="h-4 w-4" />
      </Button>
    </DropdownMenuTrigger>
    <DropdownMenuPortal>
      <DropdownMenuContent align="end" :side-offset="5" :collision-padding="8" data-overlay-layer="true"
        class="z-[var(--z-elevated-sheet)] min-w-44 max-w-[min(85vw,20rem)] rounded-md border border-border bg-card p-1 text-xs text-ink shadow-lg [&_[role=menuitem]]:flex [&_[role=menuitem]]:cursor-pointer [&_[role=menuitem]]:items-center [&_[role=menuitem]]:gap-2 [&_[role=menuitem]]:rounded [&_[role=menuitem]]:px-2 [&_[role=menuitem]]:py-2 [&_[role=menuitem]]:outline-none [&_[data-highlighted]]:bg-accent max-sm:[&_[role=menuitem]]:min-h-11"
        @escape-key-down.stop @click.stop>
        <DropdownMenuLabel class="mb-1 border-b border-border px-2 py-1.5 text-[11px] text-ink-muted">
          <div class="break-all font-mono-num font-medium text-ink-2">{{ name }}</div>
          <div v-if="project" class="mt-1 text-status-warn">影响整组 {{ project.total }} 个容器，不受筛选限制</div>
        </DropdownMenuLabel>
        <DropdownMenuItem v-if="container && container.state !== 'running'"
          @select="ops.requestDockerAction(hostId, container.id, 'start')">
          <Play class="h-3.5 w-3.5" />启动
        </DropdownMenuItem>
        <DropdownMenuItem @select="restart">
          <RotateCcw class="h-3.5 w-3.5" />{{ project ? '整组重启' : '重启' }}
        </DropdownMenuItem>
        <DropdownMenuItem v-if="!unit" @select="update">
          <Download class="h-3.5 w-3.5" />
          {{ project ? '整组拉取更新并重建' : container?.composeService && container.composeWorkdir ? '拉取更新并重建服务' : '拉取最新镜像' }}
        </DropdownMenuItem>
        <DropdownMenuItem v-if="container?.state === 'running' || unit?.activeState === 'active'"
          :disabled="protectedUnit" class="text-status-danger data-disabled:opacity-55" @select="stop">
          <Square class="h-3.5 w-3.5" />{{ protectedUnit ? '禁止停止控制端主服务' : '停止' }}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenuPortal>
  </DropdownMenuRoot>
</template>
