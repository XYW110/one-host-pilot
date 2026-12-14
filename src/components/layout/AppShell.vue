<script setup lang="ts">
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import {
  AlertTriangle,
  CheckCircle2,
  ChevronRight,
  Globe,
  Layers,
  Loader2,
  Menu,
  PanelLeftClose,
  PanelLeftOpen,
  Puzzle,
  ScrollText,
  Search,
  Server,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  X,
} from 'lucide-vue-next'
import { InkBadge, InkDivider } from '@/components/looseleaf'
import { Button, Sheet } from '@/components/ui'
import OhpLogo from '@/components/brand/OhpLogo.vue'
import KernelConfirmDialog from '@/components/kernel/KernelConfirmDialog.vue'
import SystemUpdateDialog from '@/components/system/SystemUpdateDialog.vue'
import ClaudeDrawer from '@/components/claude/ClaudeDrawer.vue'
import ClaudeLiveTerminalPip from '@/components/claude/ClaudeLiveTerminalPip.vue'
import ClaudeSettingsSheet from '@/components/claude/ClaudeSettingsSheet.vue'
import { useAuthStore } from '@/stores/auth'
import { useCertificatesStore } from '@/stores/certificates'
import { formatRemainingCountdown, useClaudeStore } from '@/stores/claude'
import { useOpsStore } from '@/stores/ops'
import { usePluginStore } from '@/stores/plugins'
import { useThemeStore } from '@/stores/theme'
import { useUpdateStore } from '@/stores/update'
import { useHostPreferences } from '@/stores/hostPreferences'
import { formatClockOnly, formatFullLocalTime, normalizeHostTab } from '@/components/host/hostFormat'
import HostShortcuts from './HostShortcuts.vue'
import MobileBottomNav from './MobileBottomNav.vue'
import SidebarFooter from './SidebarFooter.vue'
import SidebarNavigation, { type NavItem } from './SidebarNavigation.vue'
import SidebarSkinSwitcher from './SidebarSkinSwitcher.vue'

const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()
const certStore = useCertificatesStore()
const themeStore = useThemeStore()
const pluginStore = usePluginStore()
const opsStore = useOpsStore()
const claudeStore = useClaudeStore()
const updateStore = useUpdateStore()

const isLooseleaf = themeStore.isLooseleaf
const { sidebarCollapsed } = useHostPreferences()
const mobileNavOpen = ref(false)
const isDemoMode = import.meta.env.VITE_DEMO_MODE === 'true'
const DemoToolbar = isDemoMode ? defineAsyncComponent(() => import('./DemoToolbar.vue')) : null
const resettingDemo = ref(false)

const navItems = computed<NavItem[]>(() => {
  const stats = opsStore.summaryStats.value
  const hasServerAlerts =
    stats.criticalAnomalies > 0 || stats.staleServers > 0 || stats.disconnectedServers > 0
  const items: NavItem[] = [
    {
      key: 'servers',
      label: '服务器总览',
      to: '/',
      icon: Server,
      badge: `${stats.onlineServers}/${stats.totalServers}`,
      badgeVariant:
        stats.criticalAnomalies > 0
          ? 'danger'
          : stats.staleServers > 0 || stats.disconnectedServers > 0
            ? 'warn'
            : 'secondary',
      badgeTo: hasServerAlerts ? '/?filter=abnormal' : undefined,
      badgeTitle: hasServerAlerts ? '只看异常主机' : undefined,
    },
    {
      key: 'services',
      label: '服务总览',
      to: '/services',
      icon: Layers,
      badge: stats.degradedServices > 0 ? `${stats.degradedServices} 异常` : `${opsStore.services.value.length}`,
      badgeVariant: stats.degradedServices > 0 ? 'warn' : 'secondary',
      badgeTo: stats.degradedServices > 0 ? '/services?status=attention' : undefined,
      badgeTitle: stats.degradedServices > 0 ? '只看异常服务' : undefined,
    },
  ]

  if (pluginStore.isEnabled('domains')) {
    const domainAlerts = stats.failingEndpoints + stats.expiringDomains
    items.push({
      key: 'domains',
      label: '域名资产',
      to: '/domains',
      icon: Globe,
      badge: domainAlerts > 0 ? `${domainAlerts} 提醒` : undefined,
      badgeVariant: stats.failingEndpoints > 0 ? 'danger' : domainAlerts > 0 ? 'warn' : 'secondary',
      badgeTo:
        domainAlerts > 0
          ? stats.failingEndpoints > 0
            ? '/domains?tab=endpoints&filter=attention'
            : '/domains?tab=domains&filter=expiring'
          : undefined,
      badgeTitle:
        domainAlerts > 0
          ? stats.failingEndpoints > 0
            ? '只看异常 / 告警站点'
            : '只看临近到期域名'
          : undefined,
    })
  }

  if (pluginStore.isEnabled('certificates')) {
    const certSummary = certStore.certificatesSummary.value
    const certAlerts = certStore.totalAlertCount.value
    const hasHardCertFailure =
      certSummary.issueFailed > 0 || certSummary.failed > 0 || certSummary.deployFailed > 0
    const alertParts: string[] = []
    if (certSummary.expiringSoon > 0) alertParts.push(`即将到期 ${certSummary.expiringSoon}`)
    if (certSummary.issueFailed > 0) alertParts.push(`签发失败 ${certSummary.issueFailed}`)
    if (certSummary.pendingCatchup > 0) alertParts.push(`待补发 ${certSummary.pendingCatchup}`)
    if (certSummary.deployFailed > 0) alertParts.push(`下发失败 ${certSummary.deployFailed}`)
    items.push({
      key: 'certificates',
      label: '自动证书',
      to: '/certificates',
      icon: ShieldCheck,
      badge:
        certAlerts > 0
          ? `${certAlerts} 提醒`
          : certSummary.total > 0
            ? `${certSummary.total}`
            : undefined,
      badgeVariant: hasHardCertFailure ? 'danger' : certAlerts > 0 ? 'warn' : 'secondary',
      badgeTo: certAlerts > 0 ? '/certificates?tab=managed&filter=attention' : undefined,
      badgeTitle:
        alertParts.length > 0
          ? `证书告警：${alertParts.join(' · ')}`
          : certAlerts > 0
            ? '只看需关注证书'
            : undefined,
    })
  }

  items.push({
    key: 'plugins',
    label: '插件与设置',
    to: '/plugins',
    icon: Puzzle,
    badge: `${pluginStore.enabledCount.value}/${pluginStore.totalCount.value}`,
    badgeVariant: 'outline',
  })

  items.push({ key: 'audit', label: '审计记录', to: '/plugins?tab=audit', icon: ScrollText })
  return items
})

const activeNavKey = computed(() => {
  if (route.name === 'plugins' && route.query.tab === 'audit') return 'audit'
  return String(route.meta.navKey ?? 'servers')
})
const isTerminal = computed(() => route.name === 'host-detail' && normalizeHostTab(route.query.tab) === 'terminal')
const hasMobileNav = computed(() => !isTerminal.value && !claudeStore.pipOpen.value)
const keyboardHeight = ref(0)

function syncViewport() {
  const inset = window.innerHeight - (window.visualViewport?.height ?? window.innerHeight)
  keyboardHeight.value = inset > 100 ? inset : 0
  if (window.matchMedia('(min-width: 64rem)').matches) mobileNavOpen.value = false
}

function openGlobalSearch() {
  window.dispatchEvent(new CustomEvent('ohp:open-search'))
}

watch(
  () => pluginStore.hasHydrated.value && pluginStore.isEnabled('certificates'),
  (readyAndEnabled) => {
    if (readyAndEnabled && !certStore.isLoadingCertificates.value) {
      void certStore.refreshCertificates()
    }
  },
  { immediate: true },
)

watch(
  () =>
    pluginStore.hasHydrated.value &&
    (pluginStore.isEnabled('domains') || pluginStore.isEnabled('certificates')),
  (dnsPoolEnabled) => {
    if (dnsPoolEnabled) {
      void opsStore.refreshDnsAccounts({ force: true })
    }
  },
)

watch(
  () => opsStore.lastSyncedAt.value,
  (syncedAt, prevSyncedAt) => {
    if (
      syncedAt &&
      syncedAt !== prevSyncedAt &&
      pluginStore.hasHydrated.value &&
      pluginStore.isEnabled('certificates') &&
      !certStore.isLoadingCertificates.value
    ) {
      void certStore.refreshCertificates()
    }
  },
)

const currentHost = computed(() => {
  if (route.name !== 'host-detail') return undefined
  const hostId = String(route.params.hostId ?? '')
  return opsStore.serverById(hostId)
})

const pageTitle = computed(() => {
  if (route.name === 'host-detail') {
    return currentHost.value?.name ?? String(route.params.hostId ?? '单机详情')
  }
  return typeof route.meta.title === 'string' ? route.meta.title : '服务器总览'
})

const isClaudeDocked = computed(
  () => claudeStore.isOpen.value && claudeStore.dockMode.value === 'docked',
)

// Close mobile drawer when route changes
watch(
  () => route.fullPath,
  () => {
    mobileNavOpen.value = false
  },
)

// Auto-dismiss feedback toast after 6s
let feedbackTimer: ReturnType<typeof setTimeout> | null = null
watch(
  () => opsStore.lastActionFeedback.value?.id,
  (id) => {
    if (feedbackTimer) {
      clearTimeout(feedbackTimer)
      feedbackTimer = null
    }
    if (id) {
      feedbackTimer = setTimeout(() => {
        opsStore.clearFeedback()
      }, 6000)
    }
  },
  { immediate: true },
)

function handleGlobalKeydown(event: KeyboardEvent) {
  if ((event.ctrlKey || event.metaKey) && !event.altKey && event.key.toLowerCase() === 'j') {
    event.preventDefault()
    claudeStore.toggleDrawer()
  }
}

function hydrateClaudePoliciesIfNeeded() {
  if (claudeStore.policies.value.length === 0 && !claudeStore.loadingPolicies.value) {
    void claudeStore.loadPolicies().catch(() => {})
  }
}

const activeBreakGlassHosts = computed(() => claudeStore.activeBreakGlassHosts.value)
const primaryBreakGlassReason = computed(
  () => activeBreakGlassHosts.value.find((h) => h.reason?.trim())?.reason?.trim() ?? '',
)

onMounted(() => {
  if (typeof window !== 'undefined') {
    window.addEventListener('keydown', handleGlobalKeydown)
    window.addEventListener('resize', syncViewport)
    window.visualViewport?.addEventListener('resize', syncViewport)
    syncViewport()
  }
  if (!authStore.authEnabled.value || authStore.authenticated.value || isDemoMode) {
    void updateStore.checkUpdates(false)
    hydrateClaudePoliciesIfNeeded()
  }
})

watch(
  () => authStore.authenticated.value,
  (authed) => {
    if (authed) {
      if (!updateStore.hasCheckedOnce.value) {
        void updateStore.checkUpdates(false)
      }
      hydrateClaudePoliciesIfNeeded()
    }
  },
)

function handleSidebarUpdateClick() {
  mobileNavOpen.value = false
  if (updateStore.hasMasterUpdate.value) {
    updateStore.openMasterUpdateDialog()
  } else {
    void router.push({ path: '/plugins', query: { tab: 'settings', section: 'updates' } })
  }
}

onBeforeUnmount(() => {
  if (feedbackTimer) clearTimeout(feedbackTimer)
  if (typeof window !== 'undefined') {
    window.removeEventListener('keydown', handleGlobalKeydown)
    window.removeEventListener('resize', syncViewport)
    window.visualViewport?.removeEventListener('resize', syncViewport)
  }
})

function openClaudeQuick() {
  claudeStore.toggleDrawer()
}

function handleManualSync() {
  void pluginStore.hydratePlugins()
  void opsStore.refreshAll()
  if (pluginStore.isEnabled('certificates')) {
    void certStore.refreshCertificates()
  }
}

async function handleResetDemo() {
  if (import.meta.env.VITE_DEMO_MODE !== 'true' || resettingDemo.value) return
  resettingDemo.value = true
  try {
    const demo = await import('@/lib/demoMock')
    demo.resetDemoState()
    useHostPreferences().resetDemoPreferences()
    claudeStore.clearComposerDrafts()
    claudeStore.closeDrawer()
    claudeStore.clearPipLogs()
    claudeStore.closePip()
    await Promise.allSettled([
      pluginStore.hydratePlugins(),
      opsStore.refreshAll(),
      certStore.refreshAcmeAccounts(),
      certStore.refreshCertificates(),
      claudeStore.loadConfig(true),
      claudeStore.loadPolicies(),
      claudeStore.refreshSessions(),
      updateStore.checkUpdates(true),
    ])
    const firstSession = claudeStore.sortedSessions.value[0]
    if (firstSession) {
      await claudeStore.selectSession(firstSession.id)
    }
    opsStore.setFeedback('success', '演示状态已重置为初始快照。')
  } finally {
    resettingDemo.value = false
  }
}

function handleLogout() {
  mobileNavOpen.value = false
  void authStore.logout()
}
</script>

<template>
  <div
    class="shell-frame flex min-h-dvh bg-transparent text-ink"
    :class="{ 'has-mobile-nav': hasMobileNav }"
    :style="{ '--sc-topbar-h': isLooseleaf ? '2.75rem' : '3rem' }"
  >
    <aside
      class="ohp-sidebar hidden lg:sticky lg:top-0 lg:z-20 lg:flex lg:h-dvh lg:shrink-0 lg:flex-col lg:self-start lg:overflow-y-auto lg:border-r"
      :class="sidebarCollapsed ? 'w-[60px]' : isLooseleaf ? 'll-notebook-edge w-[262px] pl-[22px]' : 'w-[240px]'"
    >
      <div class="flex h-[46px] shrink-0 items-center px-2.5" :class="sidebarCollapsed ? 'justify-center' : 'justify-between'">
        <RouterLink v-if="!sidebarCollapsed" to="/" class="group flex items-center gap-2.5 px-2" title="返回服务器总览">
          <OhpLogo size="sm" interactive />
          <span class="font-hand text-[14px] font-semibold tracking-tight">OH Pilot</span>
        </RouterLink>
        <button
          type="button"
          class="ohp-sidebar-nav-item inline-flex size-[32px] cursor-pointer items-center justify-center rounded-md"
          :title="sidebarCollapsed ? '展开侧栏' : '折叠侧栏'"
          :aria-label="sidebarCollapsed ? '展开侧栏' : '折叠侧栏'"
          :aria-expanded="!sidebarCollapsed"
          @click="sidebarCollapsed = !sidebarCollapsed"
        >
          <PanelLeftOpen v-if="sidebarCollapsed" class="size-[17px]" />
          <PanelLeftClose v-else class="size-[17px]" />
        </button>
      </div>
      <div v-if="isLooseleaf" class="px-2.5">
        <InkDivider seed="sidebar-brand-div" tone="default" />
      </div>
      <div v-else class="mx-3 h-px shrink-0 bg-[var(--sb-border)]" />

      <SidebarNavigation :items="navItems" :active-key="activeNavKey" :collapsed="sidebarCollapsed" />
      <HostShortcuts v-if="!sidebarCollapsed" />
      <div class="mt-auto shrink-0">
        <div v-if="isLooseleaf" class="px-2.5">
          <InkDivider seed="sidebar-footer-div" tone="subtle" />
        </div>
        <div v-else class="mx-3 h-px bg-[var(--sb-border)]" />
        <SidebarFooter
          :collapsed="sidebarCollapsed"
          @sync="handleManualSync"
          @update="handleSidebarUpdateClick"
          @logout="handleLogout"
        />
      </div>
    </aside>

    <Sheet
      v-model:open="mobileNavOpen"
      side="left"
      size="md"
      title="OH Pilot"
      description="One-Host Pilot"
      class="ohp-sidebar h-dvh pt-[env(safe-area-inset-top,0px)] pl-[env(safe-area-inset-left,0px)] [&_button[aria-label=关闭抽屉]]:size-[40px]"
      body-class="overscroll-contain p-0"
    >
      <div
        class="flex min-h-full flex-col px-1"
        :style="{ paddingBottom: `calc(env(safe-area-inset-bottom, 0px) + ${keyboardHeight}px)` }"
      >
        <SidebarNavigation :items="navItems" :active-key="activeNavKey" @navigate="mobileNavOpen = false" />
        <HostShortcuts @navigate="mobileNavOpen = false" />
        <SidebarFooter
          class="border-t border-[var(--sb-border)]"
          @sync="handleManualSync"
          @update="handleSidebarUpdateClick"
          @logout="handleLogout"
          @navigate="mobileNavOpen = false"
        />
      </div>
    </Sheet>

    <!-- Main Content Column (reserves 440px right split room when Claude is docked on xl+) -->
    <div
      class="shell-column flex min-h-dvh min-w-0 flex-1 flex-col bg-transparent transition-[padding-right] duration-200"
      :class="isClaudeDocked ? 'xl:pr-[440px]' : ''"
    >
      <DemoToolbar v-if="isDemoMode" :resetting="resettingDemo" @reset="handleResetDemo" />

      <!-- Compact Sticky Top Bar -->
      <header
        class="shell-header"
        :class="
          isLooseleaf
            ? 'sticky top-0 z-30 flex h-11 shrink-0 items-center justify-between gap-2 border-b-[1.5px] border-[var(--ll-border)] bg-paper/82 px-3 backdrop-blur-[3px] sm:px-4'
            : 'sticky top-0 z-30 flex h-12 shrink-0 items-center justify-between gap-2 border-b border-border bg-card/85 px-3 backdrop-blur-md sm:px-4'
        "
      >
        <!-- Left: mobile menu + breadcrumb/title -->
        <div class="flex min-w-0 items-center gap-2">
          <Button
            variant="ghost"
            size="icon-sm"
            class="size-[40px] lg:hidden"
            aria-label="打开导航菜单"
            @click="mobileNavOpen = true"
          >
            <Menu class="h-4 w-4" />
          </Button>

          <nav aria-label="当前位置" class="flex min-w-0 items-center gap-1.5 text-[14px]">
            <template v-if="route.name === 'host-detail'">
              <RouterLink
                to="/"
                class="breadcrumb-home font-hand inline-flex shrink-0 items-center text-ink-muted transition-colors hover:text-ink max-lg:min-h-[40px]"
              >
                <span class="hidden sm:inline">服务器</span>总览
              </RouterLink>
              <ChevronRight class="breadcrumb-home h-3.5 w-3.5 shrink-0 text-ink-faint" aria-hidden="true" />
              <span class="font-hand truncate text-[14px] font-semibold text-ink" :title="pageTitle">{{ pageTitle }}</span>
              <span
                v-if="currentHost"
                class="header-detail font-mono-num hidden max-w-[140px] truncate text-[13px] text-ink-muted sm:inline"
              >
                ({{ currentHost.id }})
              </span>
              <InkBadge
                v-if="currentHost"
                :status="
                  currentHost.probeStatus === 'online'
                    ? 'online'
                    : currentHost.probeStatus === 'stale'
                      ? 'stale'
                      : 'offline'
                "
                :label="
                  currentHost.probeStatus === 'online'
                    ? '在线'
                    : currentHost.probeStatus === 'stale'
                      ? '旧样本'
                      : '断联'
                "
                class="header-detail hidden sm:inline-flex"
              />
            </template>

            <template v-else>
              <h1 class="font-hand truncate text-[14px] font-semibold text-ink">{{ pageTitle }}</h1>
            </template>
          </nav>
        </div>

        <div class="flex shrink-0 items-center gap-1 lg:gap-2">
          <button
            type="button"
            class="inline-flex size-[40px] cursor-pointer items-center justify-center gap-2 rounded-md text-[13px] text-ink-muted transition-colors hover:bg-surface-hover hover:text-ink lg:h-[32px] lg:w-auto lg:border lg:border-border lg:bg-card lg:px-2.5"
            title="全局搜索 (⌘K / Ctrl K)"
            aria-label="全局搜索"
            aria-haspopup="dialog"
            @click="openGlobalSearch"
          >
            <Search class="size-[17px] lg:size-[15px]" aria-hidden="true" />
            <span class="header-detail hidden lg:inline">全局搜索</span>
            <kbd class="hidden whitespace-nowrap font-sans lg:inline">⌘K / Ctrl K</kbd>
          </button>
          <RouterLink
            v-if="opsStore.summaryStats.value.totalAnomalies > 0 && route.path !== '/'"
            to="/?filter=abnormal"
            class="hidden min-h-[40px] items-center gap-1 border border-[var(--ll-danger-border)] bg-status-danger-bg px-2 text-[13px] font-medium text-status-danger hover:opacity-90 sm:inline-flex lg:min-h-[30px]"
            :class="isLooseleaf ? 'll-ink-shadow-sm ll-ink-press rounded-md' : 'rounded-full'"
            :aria-label="`查看 ${opsStore.summaryStats.value.totalAnomalies} 项异常`"
          >
            <AlertTriangle class="size-4" aria-hidden="true" />
            <span class="font-mono-num">{{ opsStore.summaryStats.value.totalAnomalies }}</span>
            <span class="header-detail">项异常</span>
          </RouterLink>

          <SidebarSkinSwitcher class="max-lg:hidden" />

          <Button
            variant="outline"
            size="sm"
            title="打开 / 收起 Claude AI 运维助手 (Ctrl+J / Cmd+J)"
            aria-label="打开或收起 Claude AI 运维助手"
            :class="[
              'max-lg:size-[40px] max-lg:px-0 lg:h-[32px] lg:text-[13px]',
              hasMobileNav && !claudeStore.isOpen.value && !keyboardHeight ? 'max-lg:hidden' : '',
              isLooseleaf
                ? 'border-[var(--ll-marker-border)] bg-surface text-ink hover:border-[var(--ll-marker)]'
                : '',
              claudeStore.isOpen.value
                ? isLooseleaf
                  ? 'border-[var(--ll-marker)] bg-[var(--ll-marker-soft)]/45'
                  : 'border-[var(--ds-gray-alpha-600)] bg-[var(--ds-gray-100)]'
                : '',
            ]"
            @click="openClaudeQuick"
          >
            <span class="relative inline-flex items-center">
              <Sparkles class="h-3.5 w-3.5 text-[var(--ll-marker)]" />
              <span
                v-if="claudeStore.isResponding.value"
                class="absolute -right-0.5 -top-0.5 h-1.5 w-1.5 animate-pulse rounded-full bg-[var(--ll-ok-bar)]"
                aria-hidden="true"
              />
            </span>
            <span class="font-hand hidden lg:inline">Claude AI</span>
            <span
              v-if="claudeStore.pendingApprovalsCount.value > 0"
              class="font-mono-num hidden rounded-full border border-[var(--ll-warn-border)] bg-status-warn-bg px-1.5 py-[1px] text-[13px] font-semibold leading-none text-status-warn lg:inline"
            >
              {{ claudeStore.pendingApprovalsCount.value }} 待批
            </span>
            <span
              v-else-if="claudeStore.activeSession.value"
              class="header-detail font-mono-num hidden max-w-[110px] truncate rounded border border-border bg-secondary px-1 py-[1px] text-[13px] text-ink-muted lg:inline"
            >
              {{ claudeStore.activeScope.value.label }}
            </span>
          </Button>
        </div>
      </header>

      <!-- Global Red Break-Glass Emergency-Stop Banner (Desktop & Mobile) -->
      <div
        v-if="activeBreakGlassHosts.length > 0"
        role="alert"
        aria-live="assertive"
        class="sticky z-20 flex flex-wrap items-center justify-between gap-2 border-b border-red-700/50 bg-red-600 px-3 py-2 text-xs text-white shadow-sm dark:border-red-500/50 dark:bg-red-700 sm:px-4"
        :style="{ top: 'var(--sc-topbar-h)' }"
      >
        <div class="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1">
          <span class="h-2 w-2 shrink-0 animate-pulse rounded-full bg-white" aria-hidden="true" />
          <ShieldAlert class="h-4 w-4 shrink-0" aria-hidden="true" />
          <span class="shrink-0 font-semibold">高危应急破窗生效中：</span>

          <span
            v-for="host in activeBreakGlassHosts.slice(0, 2)"
            :key="host.hostId"
            class="inline-flex max-w-full items-center gap-1 rounded bg-white/15 px-1.5 py-0.5 text-[11px] font-medium"
          >
            <span class="max-w-[140px] truncate">{{ host.hostName || host.hostId }}</span>
            <span class="font-mono-num shrink-0 font-semibold">
              {{ formatRemainingCountdown(host.remainingSec) }}
            </span>
          </span>
          <span
            v-if="activeBreakGlassHosts.length > 2"
            class="font-mono-num shrink-0 rounded bg-white/15 px-1.5 py-0.5 text-[11px]"
          >
            +{{ activeBreakGlassHosts.length - 2 }} 台
          </span>

          <span
            v-if="primaryBreakGlassReason"
            class="min-w-0 max-w-[280px] truncate text-[11px] text-white/90 sm:max-w-sm"
            :title="primaryBreakGlassReason"
          >
            · {{ primaryBreakGlassReason }}
          </span>
        </div>

        <div class="flex shrink-0 items-center gap-2">
          <RouterLink
            :to="{ path: '/plugins', query: { tab: 'settings', section: 'ai' } }"
            class="inline-flex h-7 shrink-0 items-center whitespace-nowrap rounded-md border border-white/35 bg-white/10 px-2.5 text-[11.5px] font-medium text-white transition-colors hover:bg-white/20"
          >
            权限中心
          </RouterLink>
          <button
            type="button"
            class="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1.5 whitespace-nowrap rounded-md bg-white px-3 text-[11.5px] font-semibold text-red-700 shadow-xs transition-colors hover:bg-red-50 disabled:cursor-not-allowed disabled:opacity-70"
            :disabled="claudeStore.emergencyStopping.value"
            @click="claudeStore.emergencyStopBreakGlass()"
          >
            <Loader2
              v-if="claudeStore.emergencyStopping.value"
              class="h-3.5 w-3.5 shrink-0 animate-spin"
              aria-hidden="true"
            />
            <AlertTriangle v-else class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            <span>{{ claudeStore.emergencyStopping.value ? '急停中…' : '一键急停' }}</span>
          </button>
        </div>
      </div>

      <!-- Page Workspace -->
      <main class="min-w-0 flex-1 bg-transparent px-3 py-3 sm:px-5 sm:py-4">
        <div class="mx-auto w-full min-w-0 max-w-[1440px]">
          <slot />
        </div>
      </main>
    </div>

    <MobileBottomNav
      v-if="hasMobileNav && !keyboardHeight && !mobileNavOpen && !claudeStore.isOpen.value"
      :active-key="activeNavKey"
      @ai="openClaudeQuick"
      @more="mobileNavOpen = true"
    />

    <!-- Lightweight Feedback Toast -->
    <Transition
      enter-active-class="transition duration-200 ease-out"
      enter-from-class="translate-y-2 opacity-0"
      enter-to-class="translate-y-0 opacity-100"
      leave-active-class="transition duration-150 ease-in"
      leave-from-class="translate-y-0 opacity-100"
      leave-to-class="translate-y-1 opacity-0"
    >
      <div
        v-if="opsStore.lastActionFeedback.value"
        class="shell-feedback"
        role="status"
        aria-live="polite"
        :class="[
          isLooseleaf
            ? [
                'll-ink-shadow-sheet fixed bottom-4 right-4 z-40 flex max-w-[420px] items-start gap-2.5 rounded-[var(--ll-radius)] border-[1.5px] bg-surface px-3 py-2.5 text-[13px] text-ink transition-[right] duration-200',
                isClaudeDocked ? 'xl:right-[456px]' : '',
                {
                  'border-[var(--ll-ok-border)] border-l-[3.5px] border-l-[var(--ll-ok-bar)]':
                    opsStore.lastActionFeedback.value.tone === 'success',
                  'border-[var(--ll-warn-border)] border-l-[3.5px] border-l-[var(--ll-warn-bar)]':
                    opsStore.lastActionFeedback.value.tone === 'warn',
                  'border-[var(--ll-danger-border)] border-l-[3.5px] border-l-[var(--ll-danger-bar)]':
                    opsStore.lastActionFeedback.value.tone === 'error',
                },
              ]
            : [
                'fixed bottom-4 right-4 z-40 flex max-w-[420px] items-start gap-2.5 rounded-xl border bg-card px-3.5 py-3 text-[13px] text-card-foreground shadow-[var(--ds-shadow-menu)] transition-[right] duration-200',
                isClaudeDocked ? 'xl:right-[456px]' : '',
                {
                  'border-border': opsStore.lastActionFeedback.value.tone === 'success',
                  'border-[var(--ll-warn-border)]': opsStore.lastActionFeedback.value.tone === 'warn',
                  'border-[var(--ll-danger-border)]': opsStore.lastActionFeedback.value.tone === 'error',
                },
              ],
        ]"
      >
        <CheckCircle2
          v-if="opsStore.lastActionFeedback.value.tone === 'success'"
          class="mt-0.5 h-4 w-4 shrink-0 text-status-ok"
          aria-hidden="true"
        />
        <AlertTriangle
          v-else-if="opsStore.lastActionFeedback.value.tone === 'warn'"
          class="mt-0.5 h-4 w-4 shrink-0 text-status-warn"
          aria-hidden="true"
        />
        <ShieldAlert
          v-else
          class="mt-0.5 h-4 w-4 shrink-0 text-status-danger"
          aria-hidden="true"
        />

        <div class="min-w-0 flex-1 space-y-1">
          <p class="leading-relaxed text-ink">
            {{ opsStore.lastActionFeedback.value.message }}
          </p>
          <pre
            v-if="opsStore.lastActionFeedback.value.detail"
            class="max-h-24 overflow-auto whitespace-pre-wrap break-all rounded border border-border bg-muted/50 px-2 py-1 font-mono-num text-[13px] leading-snug text-ink-2"
          >{{ opsStore.lastActionFeedback.value.detail }}</pre>
          <p
            class="font-mono-num text-[13px] text-ink-muted"
            :title="formatFullLocalTime(opsStore.lastActionFeedback.value.timestamp)"
          >
            操作反馈 · {{ formatClockOnly(opsStore.lastActionFeedback.value.timestamp) }}
          </p>
        </div>

        <button
          type="button"
          class="inline-flex size-[40px] shrink-0 cursor-pointer items-center justify-center rounded text-ink-muted transition-colors hover:bg-surface-hover hover:text-ink lg:size-[26px]"
          aria-label="关闭提示"
          @click="opsStore.clearFeedback()"
        >
          <X class="h-3.5 w-3.5" />
        </button>
      </div>
    </Transition>

    <!-- Global Kernel Confirmation Dialog, System Update Dialog, Native Claude AI Drawer, Settings Sheet & Live Terminal PiP -->
    <KernelConfirmDialog />
    <SystemUpdateDialog />
    <ClaudeDrawer />
    <ClaudeSettingsSheet />
    <ClaudeLiveTerminalPip />
  </div>
</template>

<style scoped>
.shell-header { container-type: inline-size; }
/* A docked assistant can narrow the workspace even on a wide screen. */
@container (max-width: 760px) {
  .header-detail { display: none; }
}
@media (min-width: 64rem) {
  @container (max-width: 620px) {
    .breadcrumb-home { display: none; }
  }
}
@media (width < 64rem) {
  .shell-frame { --mobile-nav-space: env(safe-area-inset-bottom, 0px); }
  .shell-frame.has-mobile-nav { --mobile-nav-space: calc(56px + env(safe-area-inset-bottom, 0px)); }
  /* Keep the reservation while a sheet or keyboard is open so the page doesn't jump. */
  .shell-column { padding-bottom: var(--mobile-nav-space); }
  .shell-column :deep(:focus-visible) { scroll-margin-bottom: var(--mobile-nav-space); }
  .shell-feedback {
    bottom: calc(var(--mobile-nav-space) + 12px);
    max-width: min(420px, calc(100vw - 2rem));
  }
}
</style>
