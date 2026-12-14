<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  AlertTriangle,
  Archive,
  FileCode2,
  GitCompareArrows,
  Maximize2,
  Minimize2,
  RefreshCw,
  RotateCcw,
  Save,
  WrapText,
} from 'lucide-vue-next'
import { computeLineDiff } from '@/lib/lineDiff'
import type { ComposeFileResponse, ServerNode } from '@/types/domain'
import { useOpsStore } from '@/stores/ops'
import { Badge, Button, Dialog, Sheet } from '@/components/ui'

const props = defineProps<{
  open: boolean
  host: ServerNode
  project: string | null
}>()

const emit = defineEmits<{
  'update:open': [open: boolean]
}>()

const opsStore = useOpsStore()

const loading = ref(false)
const loadError = ref<string | null>(null)
const composeFile = ref<ComposeFileResponse | null>(null)
const draftContent = ref('')
const viewMode = ref<'edit' | 'diff'>('edit')
const applyUp = ref(false)
const fullscreen = ref(false)
const wrap = ref(true)
const discard = ref<'reset' | 'close' | null>(null)
const caret = ref(0)
const tooLarge = computed(() => new TextEncoder().encode(draftContent.value).length > 256 * 1024)
const cursorPosition = computed(() => {
  const prefix = draftContent.value.replace(/\r\n/g, '\n').slice(0, caret.value)
  return `行 ${prefix.split('\n').length} · 列 ${prefix.length - prefix.lastIndexOf('\n')}`
})
let loadRequest = 0

function updateCaret(event: Event) {
  caret.value = (event.target as HTMLTextAreaElement).selectionStart
}

const hasPendingConfirm = computed(() => opsStore.pendingAction.value !== null)

const diff = computed(() =>
  computeLineDiff(composeFile.value?.content ?? '', draftContent.value),
)

const draftLineCount = computed(() =>
  draftContent.value === '' ? 0 : draftContent.value.replace(/\r\n/g, '\n').split('\n').length,
)

const canSave = computed(
  () =>
    Boolean(composeFile.value?.editable) &&
    !loading.value &&
    !hasPendingConfirm.value &&
    !tooLarge.value &&
    draftContent.value.trim().length > 0 &&
    diff.value.hasChanges,
)

async function loadComposeFile() {
  if (!props.project) return
  const request = ++loadRequest
  loading.value = true
  loadError.value = null
  try {
    const resp = await opsStore.getComposeFile(props.host.id, props.project)
    if (request !== loadRequest) return
    if (resp.hostId !== props.host.id || resp.project !== props.project || !/\.ya?ml$/i.test(resp.path)) {
      throw new Error('返回的文件与当前 Compose 项目不匹配。')
    }
    composeFile.value = resp
    draftContent.value = resp.content
  } catch (err) {
    if (request === loadRequest) loadError.value = err instanceof Error ? err.message : '读取 docker-compose.yml 失败'
  } finally {
    if (request === loadRequest) loading.value = false
  }
}

watch(
  [() => props.open, () => props.host.id, () => props.project],
  () => {
    loadRequest++
    composeFile.value = null
    draftContent.value = ''
    viewMode.value = 'edit'
    caret.value = 0
    fullscreen.value = applyUp.value = false
    discard.value = null
    if (props.open) void loadComposeFile()
  },
  { immediate: true },
)

function handleOpenChange(next: boolean) {
  if (!next && (hasPendingConfirm.value || discard.value)) return
  if (!next && diff.value.hasChanges) {
    discard.value = 'close'
    return
  }
  emit('update:open', next)
}

function confirmDiscard() {
  if (discard.value === 'close') emit('update:open', false)
  if (discard.value === 'reset' && composeFile.value) {
    draftContent.value = composeFile.value.content
    applyUp.value = false
    viewMode.value = 'edit'
    caret.value = 0
  }
  discard.value = null
}

function submitSave() {
  if (!composeFile.value || !canSave.value || discard.value) return
  const request = loadRequest
  opsStore.requestUpdateComposeFile(props.host.id, {
    project: composeFile.value.project,
    path: composeFile.value.path,
    backupDir: composeFile.value.backupDir,
    content: draftContent.value,
    applyUp: applyUp.value,
    addedLines: diff.value.added,
    removedLines: diff.value.removed,
    onSuccess: () => {
      if (request === loadRequest) emit('update:open', false)
    },
  })
}
</script>

<template>
  <Sheet
    :open="open"
    :prevent-close="hasPendingConfirm || !!discard"
    side="right"
    :size="fullscreen ? 'full' : 'xl'"
    class="h-dvh max-sm:w-screen max-sm:max-w-full max-sm:[&_button]:min-h-10 max-sm:[&_button]:min-w-10"
    :title="project ? `编辑 Compose 配置 · ${project}` : '编辑 Compose 配置'"
    :description="host.name"
    body-class="flex flex-col gap-2 p-3 sm:p-4"
    @update:open="handleOpenChange"
  >
    <template #headerExtra>
      <Button size="icon-sm" variant="ghost" :aria-pressed="fullscreen"
        :title="fullscreen ? '退出全屏' : '全屏编辑'" :aria-label="fullscreen ? '退出全屏' : '全屏编辑'"
        @click="fullscreen = !fullscreen">
        <Minimize2 v-if="fullscreen" class="h-4 w-4" />
        <Maximize2 v-else class="h-4 w-4" />
      </Button>
    </template>
    <div
      v-if="loading"
      class="flex items-center gap-2 rounded-md border border-border bg-muted/30 px-3 py-4 text-xs text-ink-muted"
    >
      <RefreshCw class="h-4 w-4 animate-spin text-marker" />
      <span>正在读取 {{ project }} 的 Compose 配置文件…</span>
    </div>

    <div
      v-else-if="loadError"
      class="space-y-2.5 rounded-md border border-[var(--ll-danger-border)] bg-status-danger-bg px-3 py-3 text-xs text-status-danger"
    >
      <div class="flex items-center gap-1.5 font-medium">
        <AlertTriangle class="h-4 w-4 shrink-0" />
        <span>无法读取 Compose 配置文件</span>
      </div>
      <p class="font-mono-num text-[11px] opacity-90">{{ loadError }}</p>
      <Button size="xs" variant="outline" @click="loadComposeFile">
        <RefreshCw class="h-3 w-3" />
        重试读取
      </Button>
    </div>

    <template v-else-if="composeFile">
      <!-- 文件路径与备份信息 -->
      <div class="shrink-0 space-y-1.5 rounded-md border border-border bg-muted/35 px-3 py-2 text-[11px]">
        <div class="flex shrink-0 flex-wrap items-center justify-between gap-2">
          <div class="flex min-w-0 flex-1 items-center gap-1.5">
            <FileCode2 class="h-3.5 w-3.5 shrink-0 text-marker" />
            <span class="font-mono-num truncate font-medium text-ink" :title="composeFile.path">
              {{ composeFile.path }}
            </span>
          </div>
          <div class="flex shrink-0 items-center gap-1.5">
            <Badge :variant="composeFile.editable ? 'ok' : 'muted'" size="xs">
              {{ composeFile.editable ? '可编辑' : '只读' }}
            </Badge>
            <Badge v-if="diff.hasChanges" variant="warn" size="xs" mono>
              +{{ diff.added }} / -{{ diff.removed }}
            </Badge>
          </div>
        </div>

        <details class="break-all text-ink-muted">
          <summary class="cursor-pointer leading-5">自动备份 · 校验失败回滚 · 查看路径</summary>
          <div class="space-y-1 pt-1 font-mono-num">
            <p>{{ host.name }} ({{ host.id }}) · {{ composeFile.path }}</p>
            <p class="flex items-center gap-1"><Archive class="h-3 w-3 shrink-0" />
              自动备份目录：{{ composeFile.backupDir || '/var/lib/ohp/backups/compose' }}
            </p>
            <p>写入后执行 docker compose config 语法校验，失败时恢复原文件。</p>
          </div>
        </details>
      </div>

      <!-- 编辑 / 改动预览切换 -->
      <div class="flex shrink-0 flex-wrap items-center justify-between gap-2">
        <div
          role="tablist"
          aria-label="编辑与改动预览切换"
          class="inline-flex items-center gap-0.5 rounded-md border border-border bg-muted/50 p-0.5 text-xs"
        >
          <button
            type="button"
            role="tab"
            :aria-selected="viewMode === 'edit'"
            class="inline-flex h-6 cursor-pointer items-center gap-1 rounded px-2.5 text-[11px] font-medium transition-colors"
            :class="
              viewMode === 'edit'
                ? 'bg-card text-foreground shadow-xs'
                : 'text-muted-foreground hover:text-foreground'
            "
            @click="viewMode = 'edit'"
          >
            <FileCode2 class="h-3 w-3" />
            {{ composeFile.editable ? '编辑内容' : '查看内容' }}
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="viewMode === 'diff'"
            class="inline-flex h-6 cursor-pointer items-center gap-1 rounded px-2.5 text-[11px] font-medium transition-colors"
            :class="
              viewMode === 'diff'
                ? 'bg-card text-foreground shadow-xs'
                : 'text-muted-foreground hover:text-foreground'
            "
            @click="viewMode = 'diff'"
          >
            <GitCompareArrows class="h-3 w-3" />
            改动预览
          </button>
        </div>

        <div class="flex items-center gap-2 text-[11px] text-ink-muted">
          <Button v-if="viewMode === 'edit'" size="icon-sm" :variant="wrap ? 'secondary' : 'ghost'"
            :aria-pressed="wrap" title="自动换行" aria-label="自动换行" @click="wrap = !wrap">
            <WrapText class="h-3.5 w-3.5" />
          </Button>
          <Button
            v-if="diff.hasChanges"
            size="xs"
            variant="ghost"
            @click="discard = 'reset'"
          >
            <RotateCcw class="h-3 w-3" />
            还原修改
          </Button>
        </div>
      </div>

      <!-- 编辑区 -->
      <div v-show="viewMode === 'edit'" class="flex min-h-44 flex-1 flex-col gap-1">
        <textarea
          v-model="draftContent"
          :readonly="!composeFile.editable || hasPendingConfirm"
          :wrap="wrap ? 'soft' : 'off'"
          spellcheck="false" autocorrect="off" autocapitalize="off" autocomplete="off"
          @keyup="updateCaret" @click="updateCaret" @input="updateCaret" @select="updateCaret"
          aria-label="docker-compose.yml 配置内容"
          class="min-h-40 w-full flex-1 resize-none rounded-[6px] border border-border bg-card px-3 py-2.5 font-mono-num text-base leading-relaxed sm:text-[13px] text-ink focus:border-[var(--ds-gray-alpha-600)] focus:shadow-[0_0_0_3px_var(--ds-gray-alpha-200)] focus:outline-none"
        />
        <div class="flex shrink-0 flex-wrap items-center justify-between gap-x-3 font-mono-num text-[11px] text-ink-muted">
          <span>YAML · {{ draftLineCount }} 行</span>
          <span>{{ cursorPosition }}</span>
        </div>
      </div>

      <!-- Diff 对比区 -->
      <div
        v-if="viewMode === 'diff'"
        class="min-h-44 flex-1 overflow-auto rounded-md border border-border bg-paper font-mono-num text-[11.5px] leading-[1.55]"
      >
        <div
          v-if="!diff.hasChanges"
          class="flex h-full min-h-[220px] items-center justify-center p-4 text-xs text-ink-muted"
        >
          当前内容与磁盘文件一致，尚未产生改动。
        </div>
        <div v-else class="divide-y divide-border/40">
          <div
            v-for="(line, idx) in diff.lines"
            :key="idx"
            class="grid grid-cols-[36px_36px_18px_minmax(0,1fr)] px-2 py-0.5"
            :class="
              line.type === 'add'
                ? 'bg-status-ok-bg/70 text-status-ok'
                : line.type === 'del'
                  ? 'bg-status-danger-bg/70 text-status-danger'
                  : 'text-ink-2'
            "
          >
            <span class="select-none pr-1.5 text-right text-[10px] opacity-60">
              {{ line.oldLine ?? '' }}
            </span>
            <span class="select-none pr-1.5 text-right text-[10px] opacity-60">
              {{ line.newLine ?? '' }}
            </span>
            <span class="select-none font-semibold">
              {{ line.type === 'add' ? '+' : line.type === 'del' ? '-' : ' ' }}
            </span>
            <span class="whitespace-pre-wrap break-all">{{ line.text }}</span>
          </div>
        </div>
      </div>
    </template>

    <template v-if="composeFile" #footer>
      <p v-if="tooLarge" class="mb-2 text-xs text-status-danger" role="alert">内容超过 256 KiB，无法保存。</p>
      <div class="flex flex-col gap-1 sm:flex-row sm:items-center sm:justify-between">
        <label v-if="composeFile.editable" class="inline-flex min-h-9 cursor-pointer items-center gap-1.5 text-xs text-ink-2 select-none">
          <input
            v-model="applyUp"
            type="checkbox"
            class="h-4 w-4 shrink-0 rounded border-border accent-[var(--ll-marker)]"
          />
          <span>
            保存后执行 <code class="font-mono-num text-[11px]">docker compose up -d</code> 应用变更
          </span>
        </label>
        <span v-else class="text-xs text-ink-muted">只读文件，不可保存或应用。</span>
        <div class="flex shrink-0 items-center justify-end gap-2">
          <Button size="sm" variant="outline" @click="handleOpenChange(false)">
            {{ composeFile.editable ? '取消' : '关闭' }}
          </Button>
          <Button v-if="composeFile.editable" size="sm" variant="default" :disabled="!canSave" @click="submitSave">
            <Save class="h-3 w-3" />
            {{ applyUp ? '保存并应用' : '保存变更' }}
          </Button>
        </div>
      </div>
    </template>
  </Sheet>
  <Dialog :open="!!discard" size="sm" tone="warn" title="放弃未保存的修改？"
    :description="discard === 'reset' ? '将还原本次打开时的内容。' : '关闭后无法恢复当前修改。'"
    cancel-text="继续编辑" :confirm-text="discard === 'reset' ? '还原修改' : '放弃并关闭'"
    @cancel="discard = null" @confirm="confirmDiscard" />
</template>
