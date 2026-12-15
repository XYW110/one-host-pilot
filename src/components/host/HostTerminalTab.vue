<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Terminal as XTerm } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { WebLinksAddon } from '@xterm/addon-web-links'
import '@xterm/xterm/css/xterm.css'
import {
  AlertTriangle,
  Eraser,
  Maximize2,
  Minimize2,
  Play,
  Plug,
  Power,
  RefreshCw,
  RotateCcw,
  Settings2,
  Sparkles,
  Terminal as TerminalIcon,
  X,
} from 'lucide-vue-next'
import type { ServerNode, TerminalPreflightResponse } from '@/types/domain'
import { ApiError, buildHostTerminalWsUrl, getHostTerminalPreflight } from '@/lib/api'
import { useClaudeStore } from '@/stores/claude'
import { InkCard } from '@/components/looseleaf'
import { Badge, Button } from '@/components/ui'

const props = defineProps<{
  host: ServerNode
}>()

const route = useRoute()
const router = useRouter()
const claudeStore = useClaudeStore()

function sanitizeQueryCmd(raw: unknown): string {
  const first = Array.isArray(raw) ? raw[0] : raw
  if (typeof first !== 'string') return ''
  return first.replace(/[\r\n\u0000-\u001f\u007f]+/g, ' ').trim().slice(0, 120)
}

const suggestedCmd = ref<string>(sanitizeQueryCmd(route.query.cmd))
// Only populated when user explicitly clicks the safe quick-run pill (NEVER auto-executes on page load!)
const pendingRunCmd = ref<string | null>(null)

type SessionState = 'idle' | 'connecting' | 'connected' | 'disconnected'

interface ServerWsMessage {
  type: 'ready' | 'exit' | 'error' | 'pong' | string
  sessionId?: string
  sshTarget?: string
  code?: number
  reason?: string
  message?: string
}

const FONT_MIN = 12
const FONT_MAX = 20
const DEFAULT_FONT_SIZE = 13

// 明确组合键，不锁存 Ctrl，也不把软键排队到下一次连接。
const softKeys = [
  { label: 'Esc', code: '\x1b', title: 'Esc' },
  { label: 'Tab', code: '\t', title: 'Tab' },
  { label: 'Ctrl+C', code: '\x03', title: 'Ctrl+C · 中断' },
  { label: 'Ctrl+L', code: '\x0c', title: 'Ctrl+L · 清屏' },
  { label: '←', cursor: 'D', title: '向左' },
  { label: '↑', cursor: 'A', title: '向上' },
  { label: '↓', cursor: 'B', title: '向下' },
  { label: '→', cursor: 'C', title: '向右' },
] as const

function pressSoftKey(key: typeof softKeys[number]) {
  if (!term || sessionState.value !== 'connected' || !ptyReadyForCmd) return
  // 与物理键盘共用 xterm 的 onData 及演示分支；编辑器可启用应用光标模式。
  const data = 'cursor' in key
    ? `\x1b${term.modes.applicationCursorKeysMode ? 'O' : '['}${key.cursor}`
    : key.code
  term.input(data)
  term.focus()
}

const preflight = ref<TerminalPreflightResponse | null>(null)
const loadingPreflight = ref(false)
const preflightError = ref<string | null>(null)

const sessionState = ref<SessionState>('idle')
const hasEverConnected = ref(false)
const sessionError = ref<string | null>(null)
const liveSshTarget = ref<string>('')
const fontSize = ref<number>(DEFAULT_FONT_SIZE)
const isFullscreen = ref(false)
// 手机键盘通常只压缩 visualViewport，不改变 100dvh。全屏时同时跟随视口平移。
const viewportHeight = ref('100dvh')
const viewportTop = ref('0px')
function syncViewport() {
  const viewport = window.visualViewport
  if (!viewport) return
  viewportHeight.value = `${Math.round(viewport.height)}px`
  viewportTop.value = `${Math.round(viewport.offsetTop)}px`
}
const termSize = ref<{ cols: number; rows: number }>({ cols: 100, rows: 32 })
const elapsedSec = ref(0)

const terminalViewportRef = ref<HTMLElement | null>(null)

let term: XTerm | null = null
let fitAddon: FitAddon | null = null
let ws: WebSocket | null = null
let resizeObserver: ResizeObserver | null = null
let resizeDebounceTimer: ReturnType<typeof setTimeout> | null = null
let pendingRunTimer: ReturnType<typeof setTimeout> | null = null
let elapsedTimer: ReturnType<typeof setInterval> | null = null
let pingTimer: ReturnType<typeof setInterval> | null = null
let ptyReadyForCmd = false
let activeConnectSeq = 0
let preflightSeq = 0
let lastSentCols = 0
let lastSentRows = 0
let demoShellExec:
  | ((host: ServerNode, cmd: string) => { output: string; clear?: boolean })
  | null = null
let demoLineBuf = ''
let demoHistory: string[] = []
let demoHistoryIdx = 0

function demoPrompt(): string {
  return `\x1b[32mroot@${props.host.name}\x1b[0m:\x1b[34m~\x1b[0m# `
}

function writeDemoPrompt() {
  term?.write(demoPrompt())
}

function runDemoCommandLine(cmd: string) {
  const trimmed = cmd.trim()
  if (trimmed && demoHistory[demoHistory.length - 1] !== trimmed) {
    demoHistory.push(trimmed)
    if (demoHistory.length > 50) demoHistory.shift()
  }
  demoHistoryIdx = demoHistory.length
  demoLineBuf = ''
  if (trimmed && demoShellExec) {
    const res = demoShellExec(props.host, trimmed)
    if (res.clear) {
      term?.clear()
    } else if (res.output) {
      term?.write(`${res.output}\r\n`)
    }
  }
  writeDemoPrompt()
}

function handleDemoInputData(data: string) {
  if (!term || sessionState.value !== 'connected') return
  if (data === '\x1b[A') {
    if (demoHistory.length === 0) return
    demoHistoryIdx = Math.max(0, demoHistoryIdx - 1)
    demoLineBuf = demoHistory[demoHistoryIdx] ?? ''
    term.write(`\r\x1b[K${demoPrompt()}${demoLineBuf}`)
    return
  }
  if (data === '\x1b[B') {
    if (demoHistoryIdx < demoHistory.length) {
      demoHistoryIdx += 1
    }
    demoLineBuf = demoHistoryIdx < demoHistory.length ? (demoHistory[demoHistoryIdx] ?? '') : ''
    term.write(`\r\x1b[K${demoPrompt()}${demoLineBuf}`)
    return
  }
  if (data.startsWith('\x1b')) {
    return
  }
  for (const ch of data) {
    if (ch === '\r' || ch === '\n') {
      term.write('\r\n')
      runDemoCommandLine(demoLineBuf)
      continue
    }
    if (ch === '\x7f' || ch === '\b') {
      if (demoLineBuf.length > 0) {
        demoLineBuf = demoLineBuf.slice(0, -1)
        term.write('\b \b')
      }
      continue
    }
    if (ch === '\x03') {
      demoLineBuf = ''
      demoHistoryIdx = demoHistory.length
      term.write('^C\r\n')
      writeDemoPrompt()
      continue
    }
    if (ch === '\x0c') {
      term.clear()
      term.write(`${demoPrompt()}${demoLineBuf}`)
      continue
    }
    if (ch >= ' ') {
      demoLineBuf += ch
      term.write(ch)
    }
  }
}

const targetDisplay = computed<string>(() => {
  if (liveSshTarget.value) return liveSshTarget.value
  const pf = preflight.value
  if (pf && pf.sshConfigured && pf.sshHost) {
    return `${pf.sshUser || 'root'}@${pf.sshHost}:${pf.sshPort || 22}`
  }
  return ''
})

const isHostDisconnected = computed<boolean>(
  () =>
    props.host.probeStatus === 'disconnected' ||
    preflight.value?.reason === 'host_disconnected' ||
    preflight.value?.hostStatus === 'disconnected',
)

const isSshNotConfigured = computed<boolean>(
  () => preflight.value?.reason === 'ssh_not_configured' || preflight.value?.sshConfigured === false,
)

const isMasterKeyMissing = computed<boolean>(
  () => preflight.value?.reason === 'master_key_missing' || preflight.value?.keyReady === false,
)

const canConnect = computed<boolean>(() => {
  if (loadingPreflight.value || Boolean(preflightError.value)) return false
  if (!preflight.value || !preflight.value.ok) return false
  if (isHostDisconnected.value) return false
  return sessionState.value === 'idle' || sessionState.value === 'disconnected'
})

const formattedElapsed = computed<string>(() => {
  const s = Math.max(0, Math.floor(elapsedSec.value))
  const mins = Math.floor(s / 60)
  const secs = s % 60
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`
})

const statusLabel = computed<string>(() => {
  switch (sessionState.value) {
    case 'connecting':
      return '连接中...'
    case 'connected':
      return `已连接 · ${formattedElapsed.value}`
    case 'disconnected':
      return '已断开'
    default:
      return '未连接'
  }
})

const statusDotClass = computed<string>(() => {
  switch (sessionState.value) {
    case 'connecting':
      return 'bg-[var(--ll-warn-bar)] animate-pulse'
    case 'connected':
      return 'bg-[var(--ll-ok-bar)]'
    case 'disconnected':
      return sessionError.value ? 'bg-[var(--ll-danger-bar)]' : 'bg-ink-faint'
    default:
      return 'bg-ink-faint'
  }
})

function sendWsJson(payload: Record<string, unknown>) {
  if (!ws || ws.readyState !== WebSocket.OPEN) return
  try {
    ws.send(JSON.stringify(payload))
  } catch {
    // ignore send error on closing socket
  }
}

function stopTimers() {
  if (elapsedTimer) {
    clearInterval(elapsedTimer)
    elapsedTimer = null
  }
  if (pingTimer) {
    clearInterval(pingTimer)
    pingTimer = null
  }
}

function startTimers() {
  stopTimers()
  elapsedSec.value = 0
  elapsedTimer = setInterval(() => {
    elapsedSec.value += 1
  }, 1000)
  pingTimer = setInterval(() => {
    sendWsJson({ type: 'ping' })
  }, 30_000)
}

function syncResizeToServer(force = false) {
  if (!term) return
  const cols = term.cols
  const rows = term.rows
  termSize.value = { cols, rows }
  if (!ws || ws.readyState !== WebSocket.OPEN) return
  if (!force && cols === lastSentCols && rows === lastSentRows) return
  lastSentCols = cols
  lastSentRows = rows
  sendWsJson({ type: 'resize', cols, rows })
}

function fitTerminal(forceSend = false) {
  if (!term || !fitAddon || !terminalViewportRef.value) return
  const rect = terminalViewportRef.value.getBoundingClientRect()
  if (rect.width < 40 || rect.height < 40) return
  try {
    fitAddon.fit()
    syncResizeToServer(forceSend)
  } catch {
    // ignore transient layout measurement errors
  }
}

function scheduleFit() {
  if (resizeDebounceTimer) {
    clearTimeout(resizeDebounceTimer)
  }
  resizeDebounceTimer = setTimeout(() => {
    resizeDebounceTimer = null
    fitTerminal(false)
  }, 80)
}

function initTerminalInstance() {
  if (term || !terminalViewportRef.value) return

  const instance = new XTerm({
    cursorBlink: true,
    cursorStyle: 'block',
    scrollback: 5000,
    fontSize: fontSize.value,
    lineHeight: 1.28,
    fontFamily:
      "'Geist Mono Variable', ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace",
    allowProposedApi: false,
    theme: {
      background: '#131316',
      foreground: '#ededed',
      cursor: '#52a8ff',
      cursorAccent: '#131316',
      selectionBackground: 'rgba(82, 168, 255, 0.28)',
      black: '#484f58',
      red: '#ff7b72',
      green: '#3fb950',
      yellow: '#d29922',
      blue: '#58a6ff',
      magenta: '#bc8cff',
      cyan: '#39c5cf',
      white: '#b1bac4',
      brightBlack: '#6e7681',
      brightRed: '#ffa198',
      brightGreen: '#56d364',
      brightYellow: '#e3b341',
      brightBlue: '#79c0ff',
      brightMagenta: '#d2a8ff',
      brightCyan: '#56d4dd',
      brightWhite: '#f0f6fc',
    },
  })

  const fit = new FitAddon()
  instance.loadAddon(fit)
  instance.loadAddon(new WebLinksAddon((_event, uri) => {
    try {
      const parsed = new URL(uri)
      if (parsed.protocol === 'http:' || parsed.protocol === 'https:') {
        window.open(parsed.href, '_blank', 'noopener,noreferrer')
      }
    } catch {
      // ignore malformed/untrusted terminal links
    }
  }))
  instance.open(terminalViewportRef.value)

  instance.onData((data) => {
    if (import.meta.env.VITE_DEMO_MODE === 'true') {
      handleDemoInputData(data)
      return
    }
    if (sessionState.value === 'connected' || sessionState.value === 'connecting') {
      sendWsJson({ type: 'input', data })
    }
  })

  instance.onBinary((data) => {
    if (import.meta.env.VITE_DEMO_MODE === 'true') return
    if (sessionState.value === 'connected' || sessionState.value === 'connecting') {
      sendWsJson({ type: 'input', data })
    }
  })

  term = instance
  fitAddon = fit

  fitTerminal(false)

  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver?.disconnect()
    resizeObserver = new ResizeObserver(() => {
      scheduleFit()
    })
    resizeObserver.observe(terminalViewportRef.value)
  }
}

function clearPendingRunTimer() {
  if (pendingRunTimer) {
    clearTimeout(pendingRunTimer)
    pendingRunTimer = null
  }
}

function flushPendingRunCmd() {
  clearPendingRunTimer()
  if (!ptyReadyForCmd || !pendingRunCmd.value || sessionState.value !== 'connected') return
  const cmdToRun = pendingRunCmd.value
  pendingRunCmd.value = null
  suggestedCmd.value = ''
  clearCmdQueryParam()
  if (import.meta.env.VITE_DEMO_MODE === 'true') {
    term?.write(`${cmdToRun}\r\n`)
    runDemoCommandLine(cmdToRun)
    return
  }
  sendWsJson({ type: 'input', data: `${cmdToRun}\n` })
}

function closeSocketOnly(reason = 'client_disconnect', nextState?: SessionState) {
  stopTimers()
  clearPendingRunTimer()
  ptyReadyForCmd = false
  const current = ws
  ws = null
  if (current) {
    current.onopen = null
    current.onmessage = null
    current.onerror = null
    current.onclose = null
    if (
      current.readyState === WebSocket.OPEN ||
      current.readyState === WebSocket.CONNECTING
    ) {
      try {
        current.close(1000, reason)
      } catch {
        // ignore
      }
    }
  }
  if (nextState) {
    sessionState.value = nextState
    if (nextState === 'disconnected' || nextState === 'idle') {
      pendingRunCmd.value = null
    }
  }
}

function disposeTerminal() {
  activeConnectSeq += 1
  closeSocketOnly('component_teardown', 'idle')
  if (resizeDebounceTimer) {
    clearTimeout(resizeDebounceTimer)
    resizeDebounceTimer = null
  }
  resizeObserver?.disconnect()
  resizeObserver = null
  fitAddon = null
  if (term) {
    try {
      term.dispose()
    } catch {
      // ignore
    }
    term = null
  }
  lastSentCols = 0
  lastSentRows = 0
  liveSshTarget.value = ''
  hasEverConnected.value = false
  sessionError.value = null
  elapsedSec.value = 0
}

async function loadPreflight() {
  const seq = ++preflightSeq
  loadingPreflight.value = true
  preflightError.value = null
  try {
    const res = await getHostTerminalPreflight(props.host.id)
    if (seq !== preflightSeq) return
    preflight.value = res
  } catch (err) {
    if (seq !== preflightSeq) return
    preflight.value = null
    if (err instanceof ApiError && err.status === 403) {
      preflightError.value = err.message || '插件「SSH 网页终端」已停用。'
    } else {
      preflightError.value = err instanceof Error ? err.message : '无法检查 SSH 终端就绪状态'
    }
  } finally {
    if (seq === preflightSeq) {
      loadingPreflight.value = false
    }
  }
}

async function connectTerminal() {
  if (!canConnect.value) return

  sessionError.value = null
  initTerminalInstance()
  await nextTick()
  fitTerminal(false)

  const cols = term?.cols ?? 100
  const rows = term?.rows ?? 32
  lastSentCols = cols
  lastSentRows = rows

  closeSocketOnly('reconnect')
  const seq = ++activeConnectSeq
  sessionState.value = 'connecting'
  hasEverConnected.value = true

  if (import.meta.env.VITE_DEMO_MODE === 'true') {
    const demo = await import('@/lib/demoMock')
    if (seq !== activeConnectSeq) return
    demoShellExec = demo.executeDemoShellCommand
    demoLineBuf = ''
    demoHistoryIdx = demoHistory.length
    liveSshTarget.value = targetDisplay.value || `root@${props.host.ip || props.host.name}:22`
    sessionState.value = 'connected'
    sessionError.value = null
    ptyReadyForCmd = true
    startTimers()
    if (term) {
      term.reset()
      term.writeln(
        '\x1b[36m[演示模拟 PTY]\x1b[0m \x1b[90m纯前端交互终端（无真实 SSH 连接）· 输入 help 查看内置命令\x1b[0m',
      )
      writeDemoPrompt()
      term.focus()
    }
    if (pendingRunCmd.value) {
      flushPendingRunCmd()
    }
    return
  }

  if (term) {
    term.reset()
    term.writeln(
      `\x1b[90m正在连接 ${targetDisplay.value || props.host.id} (${cols}×${rows})...\x1b[0m`,
    )
  }

  const wsUrl = buildHostTerminalWsUrl(props.host.id, cols, rows)
  let socket: WebSocket
  try {
    socket = new WebSocket(wsUrl)
  } catch (err) {
    pendingRunCmd.value = null
    sessionState.value = 'disconnected'
    sessionError.value = err instanceof Error ? err.message : '无法创建 WebSocket 连接'
    return
  }

  socket.binaryType = 'arraybuffer'
  ws = socket

  socket.onopen = () => {
    if (seq !== activeConnectSeq) return
    // Wait for server JSON {"type":"ready"} to confirm SSH PTY established
  }

  socket.onmessage = (event: MessageEvent) => {
    if (seq !== activeConnectSeq) return

    if (event.data instanceof ArrayBuffer) {
      term?.write(new Uint8Array(event.data))
      if (ptyReadyForCmd && pendingRunCmd.value) {
        flushPendingRunCmd()
      }
      return
    }

    if (typeof Blob !== 'undefined' && event.data instanceof Blob) {
      void event.data.arrayBuffer().then((buf) => {
        if (seq !== activeConnectSeq) return
        term?.write(new Uint8Array(buf))
        if (ptyReadyForCmd && pendingRunCmd.value) {
          flushPendingRunCmd()
        }
      })
      return
    }

    if (typeof event.data === 'string') {
      let msg: ServerWsMessage | null = null
      try {
        msg = JSON.parse(event.data) as ServerWsMessage
      } catch {
        term?.write(event.data)
        return
      }
      if (!msg || typeof msg.type !== 'string') return

      if (msg.type === 'ready') {
        if (msg.sshTarget) {
          liveSshTarget.value = msg.sshTarget
        }
        sessionState.value = 'connected'
        sessionError.value = null
        ptyReadyForCmd = true
        startTimers()
        term?.clear()
        term?.focus()
        syncResizeToServer(true)
        if (pendingRunCmd.value) {
          clearPendingRunTimer()
          pendingRunTimer = setTimeout(() => {
            pendingRunTimer = null
            flushPendingRunCmd()
          }, 250)
        }
        return
      }

      if (msg.type === 'exit') {
        const detailParts: string[] = []
        if (typeof msg.code === 'number') detailParts.push(`exit ${msg.code}`)
        if (msg.reason) detailParts.push(msg.reason)
        const suffix = detailParts.length > 0 ? ` (${detailParts.join(' · ')})` : ''
        term?.writeln(`\r\n\x1b[90m[SSH 会话已结束${suffix}]\x1b[0m`)
        closeSocketOnly('remote_exit', 'disconnected')
        return
      }

      if (msg.type === 'error') {
        const text = msg.message || 'SSH 会话发生错误'
        sessionError.value = text
        term?.writeln(`\r\n\x1b[31m[错误] ${text}\x1b[0m`)
        closeSocketOnly('server_error', 'disconnected')
        return
      }

      if (msg.type === 'pong') {
        return
      }
    }
  }

  socket.onerror = () => {
    if (seq !== activeConnectSeq) return
    if (!sessionError.value) {
      sessionError.value = 'WebSocket 连接中断，请确认登录态与主机 SSH 连通状态。'
    }
  }

  socket.onclose = () => {
    if (seq !== activeConnectSeq) return
    stopTimers()
    clearPendingRunTimer()
    ptyReadyForCmd = false
    ws = null
    if (sessionState.value === 'connected' || sessionState.value === 'connecting') {
      if (sessionState.value === 'connecting' && !sessionError.value) {
        sessionError.value = '终端连接已断开，请检查 SSH 配置或主控密钥。'
      }
      term?.writeln('\r\n\x1b[90m[终端连接已断开]\x1b[0m')
      pendingRunCmd.value = null
      sessionState.value = 'disconnected'
    }
  }
}

function clearCmdQueryParam() {
  if (route.query.cmd === undefined) return
  const nextQuery = { ...route.query }
  delete nextQuery.cmd
  void router.replace({ query: nextQuery })
}

function dismissSuggestedCmd() {
  clearPendingRunTimer()
  suggestedCmd.value = ''
  pendingRunCmd.value = null
  clearCmdQueryParam()
}

function runSuggestedCmd() {
  const cmd = suggestedCmd.value.trim()
  if (!cmd) return
  if (sessionState.value === 'connected') {
    if (import.meta.env.VITE_DEMO_MODE === 'true') {
      term?.write(`${cmd}\r\n`)
      runDemoCommandLine(cmd)
    } else {
      sendWsJson({ type: 'input', data: `${cmd}\n` })
    }
    term?.focus()
    suggestedCmd.value = ''
    pendingRunCmd.value = null
    clearCmdQueryParam()
    return
  }
  if (sessionState.value === 'connecting') {
    pendingRunCmd.value = cmd
    return
  }
  if (!canConnect.value) return
  pendingRunCmd.value = cmd
  void connectTerminal()
}

function disconnectTerminal() {
  if (sessionState.value !== 'connected' && sessionState.value !== 'connecting') return
  pendingRunCmd.value = null
  activeConnectSeq += 1
  closeSocketOnly('user_disconnect', 'disconnected')
  term?.writeln('\r\n\x1b[90m[已主动断开 SSH 会话]\x1b[0m')
}

function clearTerminal() {
  term?.clear()
  if (import.meta.env.VITE_DEMO_MODE === 'true' && sessionState.value === 'connected') {
    term?.write(`${demoPrompt()}${demoLineBuf}`)
  }
  term?.focus()
}

function adjustFontSize(delta: number) {
  const next = Math.min(FONT_MAX, Math.max(FONT_MIN, fontSize.value + delta))
  if (next === fontSize.value) return
  fontSize.value = next
  if (term) {
    term.options.fontSize = next
    fitTerminal(false)
    term.focus()
  }
}

async function toggleFullscreen() {
  isFullscreen.value = !isFullscreen.value
  await nextTick()
  fitTerminal(false)
  if (sessionState.value === 'connected') {
    term?.focus()
  }
}

function goHostSettings() {
  isFullscreen.value = false
  router.push({
    path: `/hosts/${props.host.id}`,
    query: { tab: 'settings' },
  })
}

function openClaudeForTerminal() {
  if (isFullscreen.value) {
    isFullscreen.value = false
  }
  claudeStore.openWithScope({
    type: 'host',
    targetId: props.host.id,
    label: props.host.name,
    sublabel: 'SSH 终端',
    routePath: `/hosts/${props.host.id}?tab=terminal`,
  })
}

function handleWindowResize() {
  scheduleFit()
}

onMounted(() => {
  syncViewport()
  initTerminalInstance()
  window.addEventListener('resize', handleWindowResize)
  window.visualViewport?.addEventListener('resize', syncViewport)
  window.visualViewport?.addEventListener('scroll', syncViewport)
})

watch(
  () => [props.host.id, route.query.cmd] as const,
  ([, nextCmd]) => {
    suggestedCmd.value = sanitizeQueryCmd(nextCmd)
    pendingRunCmd.value = null
  },
)

watch(
  () => props.host.id,
  async () => {
    isFullscreen.value = false
    pendingRunCmd.value = null
    disposeTerminal()
    preflight.value = null
    preflightError.value = null
    await nextTick()
    initTerminalInstance()
    void loadPreflight()
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  window.removeEventListener('resize', handleWindowResize)
  window.visualViewport?.removeEventListener('resize', syncViewport)
  window.visualViewport?.removeEventListener('scroll', syncViewport)
  disposeTerminal()
})
</script>

<template>
  <Teleport to="body" :disabled="!isFullscreen">
    <div
      class="terminal-panel min-w-0"
      :class="{ 'terminal-full fixed inset-x-0 z-50 flex flex-col bg-background sm:p-2': isFullscreen }"
      :style="{ '--terminal-height': viewportHeight, '--terminal-top': viewportTop }"
    >
      <InkCard
        :seed="`host-terminal-${host.id}`"
        density="crisp"
        padding="none"
        :class="isFullscreen ? 'flex min-h-0 flex-1 flex-col overflow-hidden' : 'overflow-hidden'"
      >
        <!-- Top Toolbar -->
        <div class="terminal-toolbar flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-border bg-muted/35 px-3 py-2 text-xs">
          <div class="terminal-status flex min-w-0 items-center gap-2">
            <div class="flex shrink-0 items-center gap-1.5">
              <TerminalIcon class="h-3.5 w-3.5 shrink-0 text-marker" />
              <span class="font-hand text-[13.5px] font-semibold text-ink">SSH 终端</span>
            </div>

            <span
              class="inline-flex shrink-0 items-center gap-1.5 rounded-full border border-border/80 bg-card px-2 py-0.5 font-mono-num text-[11px] text-ink-2"
            >
              <span class="h-2 w-2 shrink-0 rounded-full" :class="statusDotClass" />
              <span>{{ statusLabel }}</span>
            </span>

            <Badge
              v-if="targetDisplay"
              variant="secondary"
              size="xs"
              mono
              class="min-w-0 max-w-[260px] shrink overflow-hidden [&>span]:min-w-0"
              :title="targetDisplay"
            >
              <span class="truncate">{{ targetDisplay }}</span>
            </Badge>

            <span
              v-if="hasEverConnected"
              class="hidden font-mono-num text-[10.5px] text-ink-faint sm:inline"
            >
              {{ termSize.cols }}×{{ termSize.rows }}
            </span>
          </div>

          <div class="terminal-actions flex min-w-0 flex-wrap items-center gap-1.5">
            <!-- Safe 1-click quick-run pill from route ?cmd=... (never auto-executes without explicit click) -->
            <div
              v-if="suggestedCmd"
              class="inline-flex max-w-[260px] items-center overflow-hidden rounded-md border border-[var(--ll-marker-border)] bg-[var(--ll-marker-soft)] text-[11px] font-medium text-[var(--ll-marker)]"
            >
              <button
                type="button"
                class="inline-flex h-6 min-w-0 cursor-pointer items-center gap-1 px-2 transition-colors hover:bg-[var(--ll-marker)] hover:text-[var(--ll-marker-fg)] disabled:cursor-not-allowed disabled:opacity-45"
                :disabled="
                  !canConnect && sessionState !== 'connected' && sessionState !== 'connecting'
                "
                :title="
                  sessionState === 'connected'
                    ? `在当前 SSH 终端中运行：${suggestedCmd}`
                    : `连接终端并在就绪后运行：${suggestedCmd}`
                "
                @click="runSuggestedCmd"
              >
                <Play class="h-3 w-3 shrink-0 fill-current" />
                <span class="truncate font-mono-num">
                  {{ pendingRunCmd ? `等待运行 ${suggestedCmd}` : `运行 ${suggestedCmd}` }}
                </span>
              </button>
              <button
                type="button"
                class="inline-flex h-6 w-5 shrink-0 cursor-pointer items-center justify-center border-l border-[var(--ll-marker-border)]/70 transition-colors hover:bg-[var(--ll-marker)]/15"
                title="忽略建议命令"
                aria-label="忽略建议命令"
                @click="dismissSuggestedCmd"
              >
                <X class="h-3 w-3" />
              </button>
            </div>

            <Button
              v-if="sessionState === 'connected' || sessionState === 'connecting'"
              size="xs"
              variant="destructive-outline"
              @click="disconnectTerminal"
            >
              <Power class="h-3 w-3" />
              <span>断开</span>
            </Button>

            <Button
              v-else
              size="xs"
              variant="default"
              :disabled="!canConnect"
              @click="connectTerminal"
            >
              <RotateCcw v-if="sessionState === 'disconnected'" class="h-3 w-3" />
              <Plug v-else class="h-3 w-3" />
              <span>{{ sessionState === 'disconnected' ? '重新连接' : '连接终端' }}</span>
            </Button>

            <Button
              size="xs"
              variant="outline"
              :disabled="!hasEverConnected"
              title="清空当前终端屏幕"
              aria-label="清屏"
              @click="clearTerminal"
            >
              <Eraser class="h-3.5 w-3.5" />
              <span class="action-label">清屏</span>
            </Button>

            <div class="inline-flex items-center overflow-hidden rounded-md border border-border bg-card">
              <button
                type="button"
                class="h-6 cursor-pointer px-1.5 font-mono-num text-[11px] text-ink-2 transition-colors hover:bg-muted hover:text-ink disabled:cursor-not-allowed disabled:opacity-40"
                :disabled="fontSize <= FONT_MIN"
                title="缩小字号"
                @click="adjustFontSize(-1)"
              >
                A-
              </button>
              <span
                class="border-x border-border/70 px-1.5 font-mono-num text-[10.5px] text-ink-muted select-none"
                :title="`当前字号 ${fontSize}px`"
              >
                {{ fontSize }}
              </span>
              <button
                type="button"
                class="h-6 cursor-pointer px-1.5 font-mono-num text-[11px] text-ink-2 transition-colors hover:bg-muted hover:text-ink disabled:cursor-not-allowed disabled:opacity-40"
                :disabled="fontSize >= FONT_MAX"
                title="放大字号"
                @click="adjustFontSize(1)"
              >
                A+
              </button>
            </div>

            <Button
              size="xs"
              variant="outline"
              title="打开 Claude AI 助手协助排查当前主机"
              aria-label="问 AI"
              @click="openClaudeForTerminal"
            >
              <Sparkles class="h-3.5 w-3.5 text-marker" />
              <span class="action-label">问 AI</span>
            </Button>

            <Button
              size="xs"
              variant="outline"
              :title="isFullscreen ? '退出全屏' : '全屏终端'"
              :aria-label="isFullscreen ? '退出全屏' : '全屏终端'"
              @click="toggleFullscreen"
            >
              <Minimize2 v-if="isFullscreen" class="h-3.5 w-3.5" />
              <Maximize2 v-else class="h-3.5 w-3.5" />
              <span class="action-label">{{ isFullscreen ? '退出全屏' : '全屏' }}</span>
            </Button>
          </div>
        </div>

        <!-- Inline Preflight / Session Alert Strip -->
        <div
          v-if="preflightError"
          class="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--ll-danger-border)] bg-status-danger-bg px-3 py-2 text-xs text-status-danger"
        >
          <div class="flex items-center gap-1.5">
            <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
            <span>{{ preflightError }}</span>
          </div>
          <Button size="xs" variant="outline" @click="loadPreflight">
            <RefreshCw class="h-3 w-3" />
            <span>重试</span>
          </Button>
        </div>

        <div
          v-else-if="isHostDisconnected"
          class="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--ll-warn-border)] bg-status-warn-bg px-3 py-2 text-xs text-status-warn"
        >
          <div class="flex items-center gap-1.5">
            <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
            <span>
              {{ preflight?.message || '主机探针已断联，禁止建立新的交互式 SSH 终端会话。' }}
            </span>
          </div>
          <Button size="xs" variant="outline" @click="loadPreflight">
            <RefreshCw class="h-3 w-3" />
            <span>重新检查</span>
          </Button>
        </div>

        <div
          v-else-if="preflight && isSshNotConfigured"
          class="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--ll-warn-border)] bg-status-warn-bg px-3 py-2 text-xs text-status-warn"
        >
          <div class="flex items-center gap-1.5">
            <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
            <span>
              {{ preflight.message || '尚未配置该主机的主控 SSH 连接信息，请先完成配置并测试连通。' }}
            </span>
          </div>
          <Button size="xs" variant="default" @click="goHostSettings">
            <Settings2 class="h-3 w-3" />
            <span>前往主机设置配置 SSH</span>
          </Button>
        </div>

        <div
          v-else-if="preflight && isMasterKeyMissing"
          class="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--ll-danger-border)] bg-status-danger-bg px-3 py-2 text-xs text-status-danger"
        >
          <div class="flex items-center gap-1.5">
            <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
            <span>
              {{ preflight.message || '主控 SSH 私钥尚未就绪，请检查控制面密钥目录。' }}
            </span>
          </div>
          <Button size="xs" variant="outline" @click="loadPreflight">
            <RefreshCw class="h-3 w-3" />
            <span>重新检查</span>
          </Button>
        </div>

        <div
          v-else-if="sessionError"
          class="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--ll-danger-border)] bg-status-danger-bg px-3 py-2 text-xs text-status-danger"
        >
          <div class="flex items-center gap-1.5">
            <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
            <span>{{ sessionError }}</span>
          </div>
          <Button v-if="canConnect" size="xs" variant="outline" @click="connectTerminal">
            <RotateCcw class="h-3 w-3" />
            <span>重新连接</span>
          </Button>
        </div>

        <!-- Dark Terminal Canvas Wrapper -->
        <div class="terminal-canvas relative w-full min-w-0 bg-[#131316]" :class="{ 'has-session': hasEverConnected }">
          <div
            ref="terminalViewportRef"
            class="h-full w-full overflow-hidden p-2.5"
            @click="term?.focus()"
          />

          <!-- Pre-connect Ready / Blocked Overlay (hidden once user initiates a session) -->
          <div
            v-if="!hasEverConnected"
            class="absolute inset-0 z-10 flex justify-center overflow-y-auto bg-[#131316]/88 p-2 backdrop-blur-[1px] sm:p-4"
          >
            <div class="my-auto min-w-0 max-w-md space-y-3 rounded-xl border border-white/10 bg-[#1b1b1f] p-3 text-center wrap-anywhere text-[#ededed] shadow-[var(--ds-shadow-modal)] sm:p-5 max-sm:[&_button]:min-h-10">
              <div class="mx-auto flex h-10 w-10 items-center justify-center rounded-lg border border-white/10 bg-[#131316] text-[#52a8ff]">
                <RefreshCw v-if="loadingPreflight" class="h-5 w-5 animate-spin" />
                <TerminalIcon v-else class="h-5 w-5" />
              </div>

              <div class="space-y-1">
                <h3 class="text-sm font-semibold tracking-tight text-[#ededed]">
                  {{
                    loadingPreflight
                      ? '正在检查 SSH 终端就绪状态…'
                      : canConnect
                        ? `已就绪 · ${host.name}`
                        : isHostDisconnected
                          ? '主机已断联，无法连接终端'
                          : isSshNotConfigured
                            ? '尚未配置主机 SSH 连接'
                            : 'SSH 终端暂不可用'
                  }}
                </h3>

                <p v-if="targetDisplay" class="font-mono-num text-xs text-[#a1a1a1]">
                  目标：{{ targetDisplay }}
                </p>

                <p class="text-xs leading-relaxed text-[#a1a1a1]">
                  <template v-if="loadingPreflight">
                    正在校验主控 SSH 密钥、主机状态与连接配置。
                  </template>
                  <template v-else-if="canConnect">
                    点击下方按钮将使用主控 SSH 密钥发起交互式终端会话，并记录会话启停审计。
                  </template>
                  <template v-else-if="isHostDisconnected">
                    {{ preflight?.message || '请等待主机探针恢复在线后再尝试建立终端连接。' }}
                  </template>
                  <template v-else-if="isSshNotConfigured">
                    {{ preflight?.message || '请先在主机设置中填写 SSH 地址并验证公钥连通。' }}
                  </template>
                  <template v-else>
                    {{ preflightError || preflight?.message || '请检查主控 SSH 密钥或插件启用状态。' }}
                  </template>
                </p>
              </div>

              <div class="flex flex-wrap items-center justify-center gap-2 pt-1">
                <Button
                  v-if="canConnect"
                  size="sm"
                  variant="default"
                  @click="connectTerminal"
                >
                  <Plug class="h-3.5 w-3.5" />
                  <span>连接终端</span>
                </Button>

                <Button
                  v-if="canConnect && suggestedCmd"
                  size="sm"
                  variant="outline"
                  class="border-[#52a8ff]/40 bg-[#52a8ff]/12 text-[#52a8ff] hover:bg-[#52a8ff]/22 hover:text-[#ededed]"
                  @click="runSuggestedCmd"
                >
                  <Play class="h-3.5 w-3.5 fill-current" />
                  <span class="max-w-[200px] truncate font-mono-num">连接并运行 {{ suggestedCmd }}</span>
                </Button>

                <Button
                  v-else-if="isSshNotConfigured"
                  size="sm"
                  variant="default"
                  @click="goHostSettings"
                >
                  <Settings2 class="h-3.5 w-3.5" />
                  <span>前往主机设置配置 SSH</span>
                </Button>

                <Button
                  v-else-if="!loadingPreflight"
                  size="sm"
                  variant="outline"
                  class="border-white/15 bg-white/8 text-[#ededed] hover:bg-white/15"
                  @click="loadPreflight"
                >
                  <RefreshCw class="h-3.5 w-3.5" />
                  <span>重新检查</span>
                </Button>
              </div>
            </div>
          </div>
        </div>
        <div
          v-if="hasEverConnected" role="group" aria-label="SSH 终端软键"
          class="soft-keys hidden shrink-0 gap-1 overflow-x-auto border-t border-border bg-muted p-1.5"
        >
          <button
            v-for="key in softKeys" :key="key.label" type="button"
            class="inline-flex min-h-[42px] min-w-[42px] flex-1 touch-manipulation cursor-pointer items-center justify-center rounded-[var(--ll-radius)] border border-border bg-card px-1.5 font-mono-num font-medium whitespace-nowrap text-ink select-none active:bg-accent focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50"
            :class="'cursor' in key ? 'text-lg' : 'text-xs'"
            :disabled="sessionState !== 'connected'" :title="key.title" :aria-label="key.title"
            @pointerdown.prevent @click="pressSoftKey(key)"
          >
            {{ key.label }}
          </button>
        </div>
      </InkCard>
    </div>
  </Teleport>
</template>

<style scoped>
.terminal-panel { container: terminal / inline-size; }
.terminal-full {
  top: var(--terminal-top);
  height: var(--terminal-height);
  padding-block: env(safe-area-inset-top) env(safe-area-inset-bottom);
  overscroll-behavior: contain;
}
.terminal-canvas { height: clamp(320px, 64dvh, 560px); }
.terminal-full .terminal-canvas { min-height: 0; height: auto; flex: 1; }
@media (max-width: 1023px), (pointer: coarse) {
  .soft-keys { display: flex; }
  .soft-keys button { flex-basis: auto; }
  .terminal-panel:not(.terminal-full) .terminal-canvas.has-session {
    height: clamp(120px, calc(var(--terminal-height) - 180px), 520px);
  }
  @container terminal (max-width: 404px) {
    .soft-keys { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); }
    .terminal-panel:not(.terminal-full) .terminal-canvas.has-session {
      height: clamp(120px, calc(var(--terminal-height) - 220px), 520px);
    }
  }
  :deep(.xterm-helper-textarea) { font-size: 16px; }
}
@container terminal (max-width: 550px) {
  .terminal-toolbar { gap: 6px; padding: 8px; }
  .terminal-actions { width: 100%; justify-content: space-between; gap: 4px; }
  .terminal-actions :deep(button) { min-height: 40px; min-width: 36px; }
  .action-label { display: none; }
  .terminal-status { width: 100%; }
}
@media (max-height: 480px) and (min-width: 551px) {
  .terminal-full .terminal-toolbar { flex-wrap: nowrap; padding: 3px 8px; }
  .terminal-full .terminal-actions { flex-wrap: nowrap; overflow-x: auto; }
  .terminal-full .terminal-actions :deep(button) { min-height: 36px; min-width: 36px; }
  .terminal-full .action-label { display: none; }
  .terminal-full .soft-keys { padding-block: 3px; }
}
:deep(.xterm) {
  height: 100%;
}

:deep(.xterm-viewport) {
  overflow-y: auto !important;
}
</style>
