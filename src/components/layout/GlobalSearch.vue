<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { DialogContent, DialogDescription, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import { ArrowUpRight, Box, Compass, Globe, Layers, Loader2, Search, Server, Settings2, ShieldCheck, Terminal, X } from 'lucide-vue-next'
import { ohpApi } from '@/lib/api'
import { matchEntries, searchEntries, type SearchEntry } from '@/lib/fleetSearch'
import { registerOverlayEscape } from '@/lib/overlayStack'
import { useCertificatesStore } from '@/stores/certificates'
import { useOpsStore } from '@/stores/ops'
import { useHostPreferences } from '@/stores/hostPreferences'
import { usePluginStore } from '@/stores/plugins'
import type { RuntimeIndexItem } from '@/types/domain'

const icons = { '功能': Compass, '主机': Server, SSH: Terminal, '服务': Layers, '域名': Globe, '证书': ShieldCheck, Docker: Box, systemd: Settings2 }
const router = useRouter()
const route = useRoute()
const ops = useOpsStore()
const plugins = usePluginStore()
const certs = useCertificatesStore()
const { groups } = useHostPreferences()
const open = ref(false)
const input = ref<HTMLInputElement>()
const query = ref('')
const selected = ref(0)
const runtimeIndex = shallowRef<RuntimeIndexItem[]>([])
const loading = ref(false)
const failed = ref(false)
const entries = computed(() => searchEntries({
  hosts: ops.servers.value,
  services: ops.services.value,
  domains: ops.registeredDomains.value,
  certificates: certs.managedCertificates.value,
  runtimes: runtimeIndex.value,
  groups: groups.value,
  enabled: plugins.isEnabled,
}))
const results = computed(() => matchEntries(entries.value, query.value))
const activeId = computed(() => results.value.length ? `fleet-option-${selected.value}` : undefined)
const viewportHeight = ref<number>()
function fitKeyboard() {
  viewportHeight.value = window.visualViewport?.height
}

function show() {
  if (open.value || document.querySelector('[role="dialog"][data-state="open"], [role="alertdialog"], [aria-modal="true"]')) return
  selected.value = 0
  query.value = ''
  open.value = true
}
function shortcut(event: KeyboardEvent) {
  if (event.isComposing || event.defaultPrevented || event.altKey || event.shiftKey || event.repeat) return
  if (!(event.metaKey || event.ctrlKey) || event.key.toLowerCase() !== 'k') return
  // Leave readline, text editors and terminal key bindings intact.
  if (event.target instanceof Element && event.target.closest('.xterm,textarea,[contenteditable=true],input:not([role=combobox])')) return
  if (open.value) open.value = false
  else {
    show()
    if (!open.value) return
  }
  event.preventDefault()
}
async function previewSearch() {
  if (import.meta.env.VITE_DEMO_MODE !== 'true' || route.name !== 'servers-overview' || route.query.demoSearch !== 'nginx') return
  // Consume the demo shortcut once, so closing it or going back doesn't reopen it.
  const clean = { ...route.query }
  delete clean.demoSearch
  await router.replace({ query: clean })
  if (route.name !== 'servers-overview') return
  show()
  query.value = 'nginx'
}
onMounted(() => {
  void previewSearch()
  window.addEventListener('ohp:open-search', show)
  window.addEventListener('keydown', shortcut)
})
onBeforeUnmount(() => {
  window.removeEventListener('ohp:open-search', show)
  window.removeEventListener('keydown', shortcut)
})
watch(() => route.fullPath, () => {
  open.value = false
  void previewSearch()
})
watch(open, (visible, _, onCleanup) => {
  if (!visible) return
  const unregister = registerOverlayEscape('global-search', () => { open.value = false })
  fitKeyboard()
  window.visualViewport?.addEventListener('resize', fitKeyboard)
  onCleanup(() => {
    window.visualViewport?.removeEventListener('resize', fitKeyboard)
    unregister()
  })
})
// One request per opening, never one per host, keystroke, or background poll.
watch(() => open.value && (plugins.isEnabled('docker') || plugins.isEnabled('systemd')),
  async (visible, _, onCleanup) => {
    runtimeIndex.value = []
    failed.value = false
    loading.value = visible
    if (!visible) return
    const controller = new AbortController()
    onCleanup(() => controller.abort())
    try {
      const items = await ohpApi.listRuntimeIndex(controller.signal)
      if (!controller.signal.aborted) runtimeIndex.value = items
    } catch {
      if (!controller.signal.aborted) failed.value = true
    } finally {
      if (!controller.signal.aborted) loading.value = false
    }
  })
watch(query, () => { selected.value = 0; reveal() })
watch(results, (next, prev) => {
  // Preserve an explicit keyboard selection if more matches arrive while typing.
  if (!selected.value) return
  const previous = prev[selected.value]
  const match = previous && next.findIndex(e => router.resolve(e.to).fullPath === router.resolve(previous.to).fullPath)
  selected.value = match !== undefined && match >= 0 ? match : 0
})
function reveal() {
  void nextTick(() => {
    if (activeId.value) document.getElementById(activeId.value)?.scrollIntoView({ block: 'nearest' })
  })
}
function choose(entry?: SearchEntry) {
  if (!entry) return
  open.value = false
  void router.push(entry.to)
}
function navigate(event: KeyboardEvent) {
  if (event.isComposing || event.keyCode === 229 || !results.value.length) return
  if (event.key === 'Enter') {
    event.preventDefault()
    choose(results.value[selected.value])
  } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    event.preventDefault()
    const n = results.value.length
    selected.value = (selected.value + (event.key === 'ArrowDown' ? 1 : -1) + n) % n
    reveal()
  }
}
</script>

<template>
  <DialogRoot v-model:open="open">
    <DialogPortal>
      <DialogOverlay class="ll-animate-fade-in fixed inset-0 z-[var(--z-modal)] bg-[var(--ll-scrim)] backdrop-blur-[2px]" />
      <DialogContent data-overlay-layer="true"
        :style="{ '--search-height': viewportHeight ? `${viewportHeight}px` : undefined }"
        class="palette ll-animate-fade-in fixed z-[var(--z-modal)] flex flex-col overflow-hidden rounded-xl border border-border bg-card text-ink shadow-[var(--ll-shadow-sheet)] outline-none"
        @open-auto-focus.prevent="input?.focus()" @escape-key-down.prevent="open = false">
        <DialogTitle class="sr-only">全局搜索</DialogTitle>
        <DialogDescription class="sr-only">搜索主机、容器、系统服务、域名或证书，按上下键选择，回车打开。</DialogDescription>
        <div class="flex shrink-0 items-center gap-3 border-b border-border py-2 pr-2 pl-4">
          <Search :size="19" class="shrink-0 text-ink-muted" />
          <input ref="input" v-model="query" type="text" role="combobox" aria-label="全局搜索" aria-expanded="true" aria-autocomplete="list"
            :aria-activedescendant="activeId" aria-controls="fleet-options" autocomplete="off" :spellcheck="false" maxlength="160"
            placeholder="搜索主机、容器、服务、域名、证书…" class="min-w-0 flex-1 bg-transparent text-[16px] placeholder:text-ink-muted focus:shadow-none focus:outline-none"
            @keydown="navigate" />
          <button type="button" aria-label="关闭搜索" class="grid size-[40px] cursor-pointer place-items-center rounded-lg text-ink-muted hover:bg-muted" @click="open = false"><X :size="18" /></button>
        </div>
        <div class="flex shrink-0 items-center gap-2 px-4 pt-3 pb-1.5 text-[12px] text-ink-muted" role="status">
          {{ query.trim() ? `找到 ${results.length} 个结果` : '常用入口' }}
          <Loader2 v-if="loading" class="animate-spin" :size="14" aria-label="正在加载运行清单" />
          <span v-if="failed">容器和系统服务暂时不可用</span>
        </div>
        <ul id="fleet-options" role="listbox" aria-label="搜索结果" class="min-h-0 flex-1 overflow-y-auto overscroll-contain px-2 pb-2">
          <li v-for="(entry, i) in results" :id="`fleet-option-${i}`" :key="i" role="option" :aria-selected="selected === i"
            class="flex min-h-[52px] cursor-pointer items-center gap-3 rounded-lg px-2 py-2 transition-colors aria-selected:bg-muted"
            @pointermove="selected = i" @mousedown.prevent @click="choose(entry)">
            <component :is="icons[entry.kind]" class="shrink-0 text-ink-2" :size="17" aria-hidden="true" />
            <div class="min-w-0 flex-1">
              <div class="truncate text-[14px] font-medium">{{ entry.label }}</div>
              <div class="truncate text-[12px] text-ink-muted">{{ entry.detail }}</div>
            </div>
            <span class="text-[12px] text-ink-muted">{{ entry.kind }}</span>
            <ArrowUpRight :size="15" aria-hidden="true" class="text-ink-muted" :class="{ invisible: i !== selected }" />
          </li>
        </ul>
        <p v-if="!results.length && !loading" class="px-4 py-8 text-center text-[14px] text-ink-muted">没有匹配结果，请尝试主机名、IP 或资源名称</p>
        <div class="hidden justify-end gap-4 border-t border-border bg-muted/30 px-4 py-2.5 text-[12px] text-ink-muted sm:flex">
          <span>↑ ↓ 选择</span><span>↵ 打开</span><span>Esc 关闭</span>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<style scoped>
.palette {
  top: min(12dvh, 110px);
  width: min(620px, calc(100vw - 32px));
  max-height: min(620px, 78dvh);
  left: 50%;
  translate: -50% 0;
}
@media (max-width: 639px) {
  .palette {
    top: max(10px, env(safe-area-inset-top));
    width: calc(100vw - 16px);
    max-height: min(75dvh, 480px, calc(var(--search-height, 100dvh) - 24px - env(safe-area-inset-top)));
  }
  .palette input::placeholder { font-size: 13px; }
}
</style>
