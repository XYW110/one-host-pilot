<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { withBase } from 'vitepress'
import HeroBackdrop from './landing/HeroBackdrop.vue'
import HeroShowcaseWindow from './landing/HeroShowcaseWindow.vue'
import LiveMetricsStrip from './landing/LiveMetricsStrip.vue'
import BentoCapabilities from './landing/BentoCapabilities.vue'
import ThemeCompareSection from './landing/ThemeCompareSection.vue'
import { useScrollReveal } from './landing/useReveal'
import sitePkg from '../../../package.json'
import { demoScenes } from '../../../../src/lib/demoScenes'

const appVersionLabel = `v${sitePkg.version}`

type ScenarioId = 'search' | 'docker' | 'disk' | 'certificates' | 'ssh'
type InstallTab = 'docker' | 'source'

const rootRef = ref<HTMLElement | null>(null)
useScrollReveal(rootRef)

const activeScenario = ref<ScenarioId>('search')
const activeInstall = ref<InstallTab>('docker')

// Live GitHub Stars (1h localStorage cache, graceful SSR/offline fallback)
const GH_REPO = 'ZhuAndiliba/one-host-pilot'
const GH_STARS_CACHE_KEY = 'ohp.ghStars'
const GH_STARS_TTL_MS = 60 * 60 * 1000
const ghStars = ref<number | null>(null)
let ghFetchAbort: AbortController | null = null

const formattedStars = computed(() => {
  if (ghStars.value === null) return ''
  return ghStars.value.toLocaleString('en-US')
})

// Copy buttons with timer cleanup
const heroCopied = ref(false)
const installCopied = ref(false)
let heroCopyTimer: ReturnType<typeof setTimeout> | null = null
let installCopyTimer: ReturnType<typeof setTimeout> | null = null

const heroCommand =
  'curl -fsSL https://raw.githubusercontent.com/ZhuAndiliba/one-host-pilot/main/deploy/bootstrap.sh | bash'

const installCommands: Record<InstallTab, { title: string; subtitle: string; code: string }> = {
  docker: {
    title: 'Docker Compose 部署（推荐）',
    subtitle: '一行脚本自动拉取镜像并启动（支持 x86 / ARM），数据统一保存在 /opt/one-host-pilot/data，3 分钟即可打开面板。',
    code: 'curl -fsSL https://raw.githubusercontent.com/ZhuAndiliba/one-host-pilot/main/deploy/bootstrap.sh | bash',
  },
  source: {
    title: '源码直接运行',
    subtitle: '适合本地开发或无 Docker 环境（需要 Go 1.24+、Bun 1.1+ 与 PostgreSQL 16+），启动后可直接配置多模型直连 API。',
    code: `# 1. 克隆仓库并启动后端（自动执行 SQL 迁移）
git clone https://github.com/ZhuAndiliba/one-host-pilot.git && cd one-host-pilot
export OHP_DATABASE_URL="postgres://ohp:your_password@127.0.0.1:5432/ohp?sslmode=disable"
export OHP_SECRET_KEY="$(openssl rand -hex 32)" OHP_ADMIN_KEY="ohp_$(openssl rand -hex 16)"
export OHP_LISTEN_ADDR="127.0.0.1:18090" OHP_PROBE_LISTEN_ADDR="0.0.0.0:19114"
export OHP_INSTALL_SCRIPT_PATH="$(pwd)/deploy/install-probe.sh"
cd backend && go run ./cmd/ohpd serve

# 2. 新开终端启动前端开发面板（本地 Vite 默认 5173，与 Docker 19113 互不冲突；自动反代 /api 到 18090）
bun install && bun run dev`,
  },
}

async function copyText(text: string, target: 'hero' | 'install') {
  if (typeof navigator === 'undefined' || !navigator.clipboard?.writeText) return
  try {
    await navigator.clipboard.writeText(text)
    if (target === 'hero') {
      heroCopied.value = true
      if (heroCopyTimer !== null) clearTimeout(heroCopyTimer)
      heroCopyTimer = setTimeout(() => {
        heroCopied.value = false
        heroCopyTimer = null
      }, 2000)
    } else {
      installCopied.value = true
      if (installCopyTimer !== null) clearTimeout(installCopyTimer)
      installCopyTimer = setTimeout(() => {
        installCopied.value = false
        installCopyTimer = null
      }, 2000)
    }
  } catch {
    // ignore clipboard failures in restricted contexts
  }
}

interface ScenarioItem {
  id: ScenarioId
  tab: string
  badge: string
  title: string
  desc: string
  steps: string[]
  codeTitle: string
  code: string
}

const scenarios: ScenarioItem[] = [
  {
    id: 'search',
    tab: '跨机搜索',
    badge: '全局搜索 · ⌘ K / Ctrl K',
    title: '搜一次 nginx，分清容器和系统服务',
    desc: '不用先猜它部署在哪台主机。搜索结果会标明资源类型和主机名，选中后直达目标。',
    steps: [
      '在电脑上按 ⌘ K 或 Ctrl K，手机点顶栏放大镜。',
      '输入 nginx，或加上分组名称，试试「边缘节点 nginx」。',
      '选择 edge-nginx 打开容器，或选择 nginx.service 查看系统服务。',
    ],
    codeTitle: '搜索结果 / nginx',
    code: `nginx.service       systemd     hk-edge-01
edge-nginx          Docker      hk-edge-01

↑ ↓  选择结果     Enter  定位对象
Esc  关闭搜索`,
  },
  {
    id: 'docker',
    tab: '容器日志',
    badge: 'Docker · AI 草稿',
    title: '从退出码找到出错的那行日志',
    desc: '只选需要分析的片段，先预览脱敏结果，再决定要不要发给 AI。',
    steps: [
      '打开已定位的 billing-worker，查看实时日志。',
      '点「按行选」，选中包含 OOMKilled 的一行，添加到 AI 草稿。',
      '核对目标和内容后发送。Demo 返回模拟分析，不会重启容器。',
    ],
    codeTitle: 'sg-app-01 / billing-worker',
    code: `WARN   mem_rss_mb=498  limit_mb=512
ERROR  fatal runtime: out of memory
       (OOMKilled, exit code 137)

137 只说明进程被终止。结合 OOMKilled，
再核对批处理峰值和容器内存上限。`,
  },
  {
    id: 'disk',
    tab: '磁盘排查',
    badge: '监控 · 挂载点',
    title: '磁盘快满了，先看是空间还是 Inode',
    desc: '直接打开 /data 的真实挂载点，避免把重复挂载和缺测数据算进判断。',
    steps: [
      '在主机详情查看采样时间，确认不是旧样本。',
      '对照空间、Inode 使用率与剩余容量。',
      '点挂载点的 AI 排查入口，检查草稿中的数字后再发送。',
    ],
    codeTitle: 'sg-app-01 / 监控与磁盘',
    code: `挂载点    /data
容量      200 GB
使用率    88.4%
可用      23.2 GB

排查建议：先确认归档和临时导出是否持续增长。`,
  },
  {
    id: 'certificates',
    tab: '证书续期',
    badge: 'DNS-01 · 自动证书',
    title: '区分签发失败和证书待补发',
    desc: '控制面拿到了新证书，不等于所有站点都已用上。对比签发状态和部署目标，确定下一步。',
    steps: [
      '打开「需关注」，找出签发失败和待补发的证书。',
      '进入「详情 / 下发」，查看证书有效期、目标和运行记录。',
      '签发失败时可准备 AI 排查草稿；主机断联时先恢复连接。',
    ],
    codeTitle: '自动证书 / 需关注',
    code: `*.ops-demo.dev
  已签发        4 / 5 个目标已同步
  待补发        tokyo-db-01 断联

edge-lab.demo-cloud.io
  签发失败      当前证书剩余 19 天`,
  },
  {
    id: 'ssh',
    tab: '手机终端',
    badge: 'Web SSH · 移动端',
    title: '手机也能用方向键和 Tab 补全',
    desc: '进入终端后，底部导航让位给终端操作区。在线演示使用浏览器内的模拟终端，不会连接真实服务器。',
    steps: [
      '进入 hk-edge-01 的 SSH 终端，点击「连接终端」。',
      '输入 help 查看演示支持的命令。',
      '在手机上试试 Esc、Tab、方向键和 Ctrl 组合键。',
    ],
    codeTitle: 'hk-edge-01 / 模拟终端',
    code: `$ help

Esc       Tab       Ctrl+C      Ctrl+L
←         ↑         ↓           →`,
  },
]

const currentScenario = computed(
  () => scenarios.find((item) => item.id === activeScenario.value) ?? scenarios[0],
)

const guideCards = [
  {
    step: '01',
    href: '/guide/quick-start.html',
    title: '快速安装与首次登录',
    desc: '一行脚本 3 分钟部署并完成初始化引导',
  },
  {
    step: '02',
    href: '/guide/onboarding-hosts.html',
    title: '接入第一台服务器',
    desc: '添加主机、复制公钥与一键远程安装探针',
  },
  {
    step: '03',
    href: '/guide/claude-ai.html',
    title: '按需配置 AI 与插件',
    desc: '3 步接入多模型 AI、多云商 DNS 与宝塔 / 1Panel',
  },
  {
    step: '04',
    href: '/guide/faq.html',
    title: '常见问题与运维排错',
    desc: 'HTTPS 反代、备份迁移及高频报错一步速查',
  },
]

onMounted(() => {
  if (typeof window === 'undefined' || ['localhost', '127.0.0.1', '[::1]'].includes(window.location.hostname)) return

  try {
    const raw = window.localStorage.getItem(GH_STARS_CACHE_KEY)
    if (raw) {
      const parsed = JSON.parse(raw) as { count?: unknown; ts?: unknown }
      if (
        typeof parsed.count === 'number' &&
        Number.isFinite(parsed.count) &&
        parsed.count >= 0 &&
        typeof parsed.ts === 'number' &&
        Date.now() - parsed.ts < GH_STARS_TTL_MS
      ) {
        ghStars.value = parsed.count
        return
      }
    }
  } catch {
    // ignore storage access or JSON errors
  }

  if (typeof window.fetch !== 'function') return

  ghFetchAbort = new AbortController()
  window
    .fetch(`https://api.github.com/repos/${GH_REPO}`, {
      headers: { Accept: 'application/vnd.github+json' },
      signal: ghFetchAbort.signal,
    })
    .then((res) => (res.ok ? res.json() : null))
    .then((data: { stargazers_count?: unknown } | null) => {
      if (
        data &&
        typeof data.stargazers_count === 'number' &&
        Number.isFinite(data.stargazers_count) &&
        data.stargazers_count >= 0
      ) {
        ghStars.value = data.stargazers_count
        try {
          window.localStorage.setItem(
            GH_STARS_CACHE_KEY,
            JSON.stringify({ count: data.stargazers_count, ts: Date.now() }),
          )
        } catch {
          // ignore quota or storage errors
        }
      }
    })
    .catch(() => {
      // gracefully keep fallback label when offline or rate-limited
    })
})

onUnmounted(() => {
  if (ghFetchAbort) {
    ghFetchAbort.abort()
    ghFetchAbort = null
  }
  if (heroCopyTimer !== null) {
    clearTimeout(heroCopyTimer)
    heroCopyTimer = null
  }
  if (installCopyTimer !== null) {
    clearTimeout(installCopyTimer)
    installCopyTimer = null
  }
})
</script>

<template>
  <div ref="rootRef" class="ohp-lp">
    <!-- ==================== HERO ==================== -->
    <section class="lp-hero">
      <HeroBackdrop />

      <div class="lp-container lp-hero-inner">
        <a
          class="lp-pill-badge"
          :href="withBase('/guide/claude-ai.html')"
          data-reveal="hero"
          data-reveal-delay="0"
        >
          <span class="lp-status-indicator" />
          <span>开源自托管 · 支持多模型 AI 排查</span>
          <svg class="lp-ico-xs" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M5 12h14m-6-6 6 6-6 6" />
          </svg>
        </a>

        <h1 class="lp-hero-title" data-reveal="hero" data-reveal-delay="60">
          一台主控，管好多台<br />
          <span class="lp-hero-emphasis">Linux 服务器</span>
        </h1>

        <p class="lp-hero-sub" data-reveal="hero" data-reveal-delay="120">
          跨主机查容器、看趋势、管证书。用手机打开 Web SSH，从告警直达日志，选中出错的那一行交给 AI 排查。
        </p>

        <div class="lp-hero-actions" data-reveal="hero" data-reveal-delay="170">
          <a class="lp-btn lp-btn-primary" :href="withBase('/guide/quick-start.html')">
            <span>快速开始部署</span>
            <svg class="lp-ico-sm" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <path d="M5 12h14m-6-6 6 6-6 6" />
            </svg>
          </a>

          <a class="lp-btn lp-btn-demo" :href="withBase('/demo/')" target="_self">
            <span class="lp-demo-dot" />
            <span>体验在线 Demo</span>
          </a>

          <a
            class="lp-btn lp-btn-ghost"
            href="https://github.com/ZhuAndiliba/one-host-pilot"
            target="_blank"
            rel="noopener noreferrer"
          >
            <svg class="lp-ico-sm" viewBox="0 0 24 24" fill="currentColor">
              <path
                d="M12 2C6.477 2 2 6.484 2 12.017c0 4.425 2.865 8.18 6.839 9.504.5.092.682-.217.682-.483 0-.237-.008-.868-.013-1.703-2.782.605-3.369-1.343-3.369-1.343-.454-1.158-1.11-1.466-1.11-1.466-.908-.62.069-.608.069-.608 1.003.07 1.53 1.032 1.53 1.032.892 1.53 2.341 1.088 2.91.832.092-.647.35-1.088.636-1.338-2.22-.253-4.555-1.113-4.555-4.951 0-1.093.39-1.988 1.029-2.688-.103-.253-.446-1.272.098-2.65 0 0 .84-.27 2.75 1.026A9.564 9.564 0 0 1 12 6.844a9.59 9.59 0 0 1 2.504.337c1.909-1.296 2.747-1.027 2.747-1.027.546 1.379.202 2.398.1 2.651.64.7 1.028 1.595 1.028 2.688 0 3.848-2.339 4.695-4.566 4.943.359.309.678.92.678 1.855 0 1.338-.012 2.419-.012 2.747 0 .268.18.58.688.482A10.02 10.02 0 0 0 22 12.017C22 6.484 17.522 2 12 2Z"
              />
            </svg>
            <span>GitHub</span>
          </a>
        </div>

        <!-- 1-Line Copyable Quick Install Bar -->
        <div class="lp-cmd-pill" data-reveal="hero" data-reveal-delay="210">
          <span class="lp-cmd-prompt">$</span>
          <code class="lp-cmd-text">{{ heroCommand }}</code>
          <button
            type="button"
            class="lp-copy-btn"
            :class="{ copied: heroCopied }"
            @click="copyText(heroCommand, 'hero')"
          >
            <svg
              v-if="!heroCopied"
              class="lp-ico-xs"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2"
            >
              <rect x="9" y="9" width="13" height="13" rx="2" />
              <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" />
            </svg>
            <svg
              v-else
              class="lp-ico-xs"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.4"
            >
              <path d="M20 6 9 17l-5-5" />
            </svg>
            <span>{{ heroCopied ? '已复制' : '复制' }}</span>
          </button>
        </div>

        <!-- Subtle Hero Meta Row (Version + Live GitHub Stars) -->
        <div class="lp-hero-meta" data-reveal="hero" data-reveal-delay="250">
          <a
            class="lp-meta-pill"
            href="https://github.com/ZhuAndiliba/one-host-pilot/releases"
            target="_blank"
            rel="noopener noreferrer"
          >
            <span class="lp-meta-dot" aria-hidden="true" />
            <span>{{ appVersionLabel }}</span>
          </a>

          <span class="lp-meta-sep" aria-hidden="true">/</span>

          <a
            class="lp-meta-pill"
            href="https://github.com/ZhuAndiliba/one-host-pilot"
            target="_blank"
            rel="noopener noreferrer"
          >
            <svg
              class="lp-meta-star"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              aria-hidden="true"
            >
              <path
                d="m12 3.2 2.65 5.38 5.93.86-4.29 4.18 1.01 5.91L12 16.74l-5.3 2.79 1.01-5.91-4.29-4.18 5.93-.86L12 3.2Z"
              />
            </svg>
            <span v-if="ghStars !== null && ghStars > 0" class="lp-meta-num">{{ formattedStars }} Stars</span>
            <span v-else>GitHub</span>
          </a>

          <span class="lp-meta-sep" aria-hidden="true">/</span>

          <span class="lp-meta-pill lp-meta-static">Docker (amd64 / arm64)</span>
        </div>

        <!-- Interactive Geist Dark Console Showcase -->
        <div class="lp-showcase-reveal" data-reveal="hero" data-reveal-delay="260">
          <HeroShowcaseWindow />
        </div>
      </div>
    </section>

    <!-- ==================== LIVE METRICS STRIP ==================== -->
    <LiveMetricsStrip />

    <!-- ==================== CORE CAPABILITIES (BENTO) ==================== -->
    <BentoCapabilities />

    <!-- ==================== REAL WORKFLOWS ==================== -->
    <section class="lp-section lp-section-alt">
      <div class="lp-container">
        <div class="lp-sec-header" data-reveal="up" data-reveal-delay="0">
          <span class="lp-eyebrow">REAL WORKFLOWS</span>
          <h2>选一个场景，直接在 Demo 里试</h2>
          <p>使用模拟数据，无需登录，不连接真实主机或模型。</p>
        </div>

        <div
          class="lp-flow-tabs"
          role="tablist"
          aria-label="真实运维场景"
          data-reveal="up"
          data-reveal-delay="60"
        >
          <button
            v-for="sc in scenarios"
            :key="sc.id"
            type="button"
            role="tab"
            :aria-selected="activeScenario === sc.id"
            class="lp-ftab"
            :class="{ active: activeScenario === sc.id }"
            @click="activeScenario = sc.id"
          >
            {{ sc.tab }}
          </button>
        </div>

        <div class="lp-scenario-box" data-reveal="up" data-reveal-delay="100">
          <div class="lp-scenario-info">
            <span class="lp-badge-slate">{{ currentScenario.badge }}</span>
            <h3>{{ currentScenario.title }}</h3>
            <p>{{ currentScenario.desc }}</p>
            <ol class="lp-step-list">
              <li v-for="(step, idx) in currentScenario.steps" :key="idx" class="lp-step-item">
                <span class="lp-step-num">{{ idx + 1 }}</span>
                <span>{{ step }}</span>
              </li>
            </ol>
            <a class="lp-btn lp-btn-primary lp-scene-link" :href="withBase('/demo/#' + demoScenes[currentScenario.id].path)" target="_self">
              体验{{ demoScenes[currentScenario.id].label }} <span aria-hidden="true">→</span>
            </a>
          </div>

          <div class="lp-scenario-panel">
            <div class="lp-scenario-panel-head">
              <span class="lp-status-indicator" />
              <span>{{ currentScenario.codeTitle }}</span>
            </div>
            <pre class="lp-scenario-code"><code>{{ currentScenario.code }}</code></pre>
          </div>
        </div>
      </div>
    </section>

    <!-- ==================== DEPLOYMENT SWITCHER ==================== -->
    <section class="lp-section">
      <div class="lp-container">
        <div class="lp-sec-header" data-reveal="up" data-reveal-delay="0">
          <span class="lp-eyebrow">QUICK START</span>
          <h2>1–2 分钟快速部署</h2>
          <p>推荐使用 <code>Docker Compose</code> 拉取预构建镜像启动；本地开发也可以直接用源码运行。</p>
        </div>

        <div class="lp-deploy-card" data-reveal="up" data-reveal-delay="80">
          <div class="lp-deploy-head">
            <div class="lp-deploy-tabs">
              <button
                type="button"
                class="lp-dtab"
                :class="{ active: activeInstall === 'docker' }"
                @click="activeInstall = 'docker'"
              >
                Docker Compose（推荐）
              </button>
              <button
                type="button"
                class="lp-dtab"
                :class="{ active: activeInstall === 'source' }"
                @click="activeInstall = 'source'"
              >
                源码直接运行
              </button>
            </div>

            <button
              type="button"
              class="lp-copy-btn lp-copy-btn-dark"
              :class="{ copied: installCopied }"
              @click="copyText(installCommands[activeInstall].code, 'install')"
            >
              <span>{{ installCopied ? '已复制 ✓' : '复制命令' }}</span>
            </button>
          </div>

          <div class="lp-deploy-sub">{{ installCommands[activeInstall].subtitle }}</div>
          <pre class="lp-deploy-code"><code>{{ installCommands[activeInstall].code }}</code></pre>
          <div class="lp-deploy-note">
            <strong>提醒：</strong>公网 IP 或域名访问前，按<a class="lp-deploy-link" :href="withBase('/guide/faq.html#q1-cors')">文档</a>补充 <code>.env</code> 中的访问白名单即可。
          </div>
        </div>

        <!-- 4 Guide Quick-Links -->
        <div class="lp-guide-grid">
          <a
            v-for="(guide, idx) in guideCards"
            :key="guide.step"
            class="lp-guide-card"
            :href="withBase(guide.href)"
            data-reveal="up"
            :data-reveal-delay="idx * 55"
          >
            <span class="lp-gstep">{{ guide.step }}</span>
            <strong>{{ guide.title }}</strong>
            <p>{{ guide.desc }}</p>
          </a>
        </div>
      </div>
    </section>

    <!-- ==================== DUAL APPEARANCE COMPARISON ==================== -->
    <ThemeCompareSection :alt="true" />

    <!-- ==================== FINAL CTA BANNER ==================== -->
    <section class="lp-section lp-cta-sec">
      <div class="lp-container">
        <div class="lp-cta-banner" data-reveal="up" data-reveal-delay="0">
          <span class="lp-crosshair tl" aria-hidden="true" />
          <span class="lp-crosshair tr" aria-hidden="true" />
          <span class="lp-crosshair bl" aria-hidden="true" />
          <span class="lp-crosshair br" aria-hidden="true" />
          <h2>现在就可以在自己的服务器上跑起来</h2>
          <p>
            开源免费，数据与密钥加密留在你自己的服务器，零外部遥测。<br />
            基于 GNU AGPL-3.0 开源协议，个人与团队均可自由部署。
          </p>
          <div class="lp-hero-actions">
            <a class="lp-btn lp-btn-primary" :href="withBase('/guide/quick-start.html')">
              <span>阅读快速开始</span>
              <svg class="lp-ico-sm" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <path d="M5 12h14m-6-6 6 6-6 6" />
              </svg>
            </a>
            <a class="lp-btn lp-btn-demo" :href="withBase('/demo/')" target="_self">
              <span class="lp-demo-dot" />
              <span>立即打开在线 Demo</span>
            </a>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
/* ==================== ROOT ==================== */
.ohp-lp {
  color: var(--lp-text);
  background: var(--lp-bg);
  overflow-x: hidden;
  font-family: var(--vp-font-family-base);
}

.ohp-lp button:focus-visible,
.ohp-lp a:focus-visible {
  outline: none;
  box-shadow: var(--lp-focus-ring);
}

.lp-container {
  max-width: 1180px;
  margin: 0 auto;
  padding: 0 24px;
}

.lp-ico-xs {
  width: 14px;
  height: 14px;
  flex-shrink: 0;
}

.lp-ico-sm {
  width: 16px;
  height: 16px;
  flex-shrink: 0;
}

/* ==================== HERO ==================== */
.lp-hero {
  position: relative;
  padding: 72px 0 84px;
}

.lp-hero-inner {
  position: relative;
  z-index: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
}

.lp-pill-badge {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 5px 14px;
  border-radius: 999px;
  border: 1px solid var(--lp-border);
  background: var(--lp-surface);
  font-size: 0.78rem;
  font-weight: 500;
  color: var(--lp-muted);
  text-decoration: none;
  transition: border-color 0.16s ease, color 0.16s ease, background 0.16s ease;
}

.lp-pill-badge:hover {
  border-color: var(--lp-border-strong);
  background: var(--lp-surface-hover);
  color: var(--lp-text);
}

.lp-status-indicator {
  width: 7px;
  height: 7px;
  border-radius: 999px;
  background: #46a758;
  flex-shrink: 0;
}

.lp-hero-title {
  margin: 24px 0 0;
  font-size: clamp(2.35rem, 5.1vw, 4.15rem);
  font-weight: 700;
  line-height: 1.1;
  letter-spacing: -0.045em;
  color: var(--lp-text);
}

.lp-hero-emphasis {
  color: var(--lp-text);
}

.lp-hero-sub {
  margin: 20px 0 0;
  max-width: 660px;
  font-size: clamp(0.98rem, 1.45vw, 1.1rem);
  line-height: 1.72;
  color: var(--lp-muted);
}

.lp-hero-actions {
  margin-top: 30px;
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 10px;
}

.lp-btn {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 42px;
  padding: 0 18px;
  border-radius: 8px;
  font-size: 0.9rem;
  font-weight: 550;
  letter-spacing: -0.01em;
  text-decoration: none;
  transition: border-color 0.16s ease, background 0.16s ease, color 0.16s ease;
}

.lp-btn-primary {
  background: var(--lp-btn-primary-bg);
  color: var(--lp-btn-primary-fg) !important;
  border: 1px solid var(--lp-btn-primary-bg);
}

.lp-btn-primary:hover {
  background: var(--lp-btn-primary-hover);
  border-color: var(--lp-btn-primary-hover);
}

.lp-btn-demo {
  border: 1px solid var(--lp-border-strong);
  background: var(--lp-surface);
  color: var(--lp-text) !important;
}

.lp-btn-demo:hover {
  background: var(--lp-surface-2);
  border-color: var(--lp-text);
}

.lp-demo-dot {
  width: 7px;
  height: 7px;
  border-radius: 999px;
  background: #46a758;
}

.lp-btn-ghost {
  border: 1px solid var(--lp-border);
  background: var(--lp-surface);
  color: var(--lp-muted) !important;
}

.lp-btn-ghost:hover {
  border-color: var(--lp-border-strong);
  background: var(--lp-surface-2);
  color: var(--lp-text) !important;
}

/* 1-line Copyable Command Pill (Geist Mono) */
.lp-cmd-pill {
  margin-top: 22px;
  max-width: 100%;
  display: inline-flex;
  align-items: center;
  gap: 10px;
  padding: 6px 6px 6px 14px;
  border-radius: 8px;
  border: 1px solid var(--lp-border);
  background: var(--lp-bg-alt);
  font-family: var(--vp-font-family-mono);
  font-size: 0.78rem;
}

.lp-cmd-prompt {
  color: var(--lp-dim);
  font-weight: 600;
  user-select: none;
}

.lp-cmd-text {
  color: var(--lp-text);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: min(640px, 64vw);
  background: transparent !important;
  border: none !important;
  padding: 0 !important;
}

.lp-copy-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 5px 10px;
  border-radius: 6px;
  border: 1px solid var(--lp-border);
  background: var(--lp-surface);
  color: var(--lp-text);
  font-family: var(--vp-font-family-base);
  font-size: 0.74rem;
  font-weight: 550;
  cursor: pointer;
  flex-shrink: 0;
  transition: border-color 0.15s ease, background 0.15s ease, color 0.15s ease;
}

.lp-copy-btn:hover {
  border-color: var(--lp-border-strong);
  background: var(--lp-surface-2);
}

.lp-copy-btn.copied {
  border-color: var(--lp-badge-green-border);
  background: var(--lp-badge-green-bg);
  color: var(--lp-badge-green-fg);
}

.lp-copy-btn-dark {
  border-color: rgba(255, 255, 255, 0.14);
  background: #141414;
  color: #ededed;
}

.lp-copy-btn-dark:hover {
  border-color: rgba(255, 255, 255, 0.28);
  background: #1f1f1f;
}

.lp-copy-btn-dark.copied {
  border-color: rgba(98, 192, 115, 0.36);
  background: rgba(70, 167, 88, 0.14);
  color: #62c073;
}

/* Subtle Hero Meta Row */
.lp-hero-meta {
  margin-top: 14px;
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: 6px 8px;
}

.lp-meta-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 10px;
  border-radius: 999px;
  border: 1px solid var(--lp-border);
  background: var(--lp-surface);
  font-family: var(--vp-font-family-mono);
  font-size: 0.72rem;
  font-weight: 500;
  color: var(--lp-muted);
  text-decoration: none;
  font-variant-numeric: tabular-nums;
  transition: border-color 0.15s ease, color 0.15s ease, background 0.15s ease;
}

a.lp-meta-pill:hover {
  border-color: var(--lp-border-strong);
  background: var(--lp-surface-hover);
  color: var(--lp-text);
}

.lp-meta-static {
  background: transparent;
  border-color: transparent;
  padding-inline: 4px;
}

.lp-meta-dot {
  width: 6px;
  height: 6px;
  border-radius: 999px;
  background: var(--lp-accent);
  flex-shrink: 0;
}

.lp-meta-star {
  width: 12px;
  height: 12px;
  color: var(--lp-badge-amber-fg);
  flex-shrink: 0;
}

.lp-meta-num {
  color: var(--lp-text);
  font-weight: 600;
}

.lp-meta-sep {
  font-family: var(--vp-font-family-mono);
  font-size: 0.72rem;
  color: var(--lp-dim);
  user-select: none;
}

.lp-showcase-reveal {
  width: 100%;
  display: flex;
  justify-content: center;
}

/* ==================== SECTIONS ==================== */
.lp-section {
  padding: 84px 0;
}

.lp-section-alt {
  background: var(--lp-bg-alt);
  border-top: 1px solid var(--lp-border);
  border-bottom: 1px solid var(--lp-border);
}

.lp-sec-header {
  text-align: center;
  max-width: 660px;
  margin: 0 auto 44px;
}

.lp-eyebrow {
  display: inline-block;
  font-family: var(--vp-font-family-mono);
  font-size: 0.72rem;
  font-weight: 600;
  letter-spacing: 0.08em;
  color: var(--lp-muted);
  margin-bottom: 10px;
}

.lp-sec-header h2 {
  margin: 0 !important;
  padding: 0 !important;
  border: none !important;
  font-size: clamp(1.65rem, 3vw, 2.3rem);
  font-weight: 700;
  letter-spacing: -0.035em;
  line-height: 1.2;
  color: var(--lp-text);
}

.lp-sec-header p {
  margin: 12px 0 0;
  font-size: 0.95rem;
  line-height: 1.68;
  color: var(--lp-muted);
}

.lp-sec-header code {
  font-family: var(--vp-font-family-mono);
  font-size: 0.85em;
  padding: 2px 6px;
  border-radius: 5px;
  border: 1px solid var(--lp-border);
  background: var(--lp-surface-2);
  color: var(--lp-text);
}

/* ==================== REAL WORKFLOWS ==================== */
.lp-flow-tabs {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 8px;
  margin-bottom: 22px;
}

.lp-ftab {
  min-height: 42px;
  padding: 6px 14px;
  border-radius: 999px;
  border: 1px solid var(--lp-border);
  background: var(--lp-surface);
  color: var(--lp-muted);
  font-size: 0.81rem;
  font-weight: 550;
  cursor: pointer;
  transition: border-color 0.14s ease, background 0.14s ease, color 0.14s ease;
}

.lp-ftab:hover {
  border-color: var(--lp-border-strong);
  color: var(--lp-text);
}

.lp-ftab.active {
  border-color: var(--lp-btn-primary-bg);
  background: var(--lp-btn-primary-bg);
  color: var(--lp-btn-primary-fg);
}

.lp-scene-link { margin-top: 8px; }

.lp-scenario-box {
  display: grid;
  grid-template-columns: minmax(0, 1.02fr) minmax(0, .98fr);
  gap: 20px;
  padding: 24px;
  border-radius: 12px;
  border: 1px solid var(--lp-border);
  background: var(--lp-surface);
  align-items: stretch;
}

.lp-scenario-info {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 10px;
}

.lp-scenario-info h3 {
  margin: 0 !important;
  font-size: 1.18rem;
  font-weight: 650;
  letter-spacing: -0.025em;
  color: var(--lp-text);
}

.lp-scenario-info p {
  margin: 0;
  font-size: 0.87rem;
  line-height: 1.68;
  color: var(--lp-muted);
}

.lp-step-list {
  margin: 6px 0 0;
  padding: 0;
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: 100%;
}

.lp-step-item {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 10px 12px;
  border-radius: 8px;
  border: 1px solid var(--lp-border);
  background: var(--lp-bg-alt);
  font-size: 0.82rem;
  line-height: 1.58;
  color: var(--lp-text);
}

.lp-step-num {
  flex-shrink: 0;
  width: 20px;
  height: 20px;
  border-radius: 999px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-family: var(--vp-font-family-mono);
  font-size: 0.71rem;
  font-weight: 650;
  background: var(--lp-surface);
  border: 1px solid var(--lp-border-strong);
  color: var(--lp-text);
  margin-top: 1px;
}

.lp-scenario-panel {
  display: flex;
  flex-direction: column;
  border-radius: 8px;
  border: 1px solid var(--lp-window-border);
  background: #131316;
  overflow: hidden;
  min-width: 0;
}

.lp-scenario-panel-head {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  background: #18181b;
  border-bottom: 1px solid rgba(255, 255, 255, 0.1);
  font-family: var(--vp-font-family-mono);
  font-size: 0.74rem;
  color: #a1a1a1;
}

.lp-scenario-code {
  margin: 0;
  padding: 16px;
  font-family: var(--vp-font-family-mono);
  font-size: 0.77rem;
  line-height: 1.72;
  color: #e4e4e7;
  overflow-x: auto;
  flex: 1;
  color-scheme: dark;
}

.lp-scenario-code::-webkit-scrollbar,
.lp-deploy-code::-webkit-scrollbar {
  width: 6px;
  height: 6px;
}

.lp-scenario-code::-webkit-scrollbar-track,
.lp-deploy-code::-webkit-scrollbar-track {
  background: transparent;
}

.lp-scenario-code::-webkit-scrollbar-thumb,
.lp-deploy-code::-webkit-scrollbar-thumb {
  background: rgba(255, 255, 255, 0.14);
  border-radius: 999px;
}

.lp-scenario-code::-webkit-scrollbar-thumb:hover,
.lp-deploy-code::-webkit-scrollbar-thumb:hover {
  background: rgba(255, 255, 255, 0.28);
}

.lp-scenario-code::-webkit-scrollbar-corner,
.lp-deploy-code::-webkit-scrollbar-corner {
  background: transparent;
}

@supports not selector(::-webkit-scrollbar) {
  .lp-scenario-code,
  .lp-deploy-code {
    scrollbar-width: thin;
    scrollbar-color: rgba(255, 255, 255, 0.16) transparent;
  }
}

/* ==================== DEPLOYMENT TERMINAL ==================== */
.lp-deploy-card {
  max-width: 980px;
  margin: 0 auto;
  border-radius: 12px;
  border: 1px solid var(--lp-window-border);
  background: #131316;
  color: #ededed;
  overflow: hidden;
  box-shadow: var(--lp-shadow-xl);
}

.lp-deploy-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 16px;
  background: #18181b;
  border-bottom: 1px solid rgba(255, 255, 255, 0.12);
}

.lp-deploy-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.lp-dtab {
  padding: 5px 12px;
  border-radius: 6px;
  border: 1px solid transparent;
  background: transparent;
  color: #a1a1a1;
  font-size: 0.79rem;
  font-weight: 550;
  cursor: pointer;
  transition: background 0.14s ease, color 0.14s ease;
}

.lp-dtab:hover {
  color: #ededed;
}

.lp-dtab.active {
  background: #ededed;
  color: #141417;
  font-weight: 600;
}

.lp-deploy-sub {
  padding: 12px 18px 0;
  font-size: 0.79rem;
  color: #a1a1a1;
}

.lp-deploy-code {
  margin: 0;
  padding: 14px 18px 18px;
  font-family: var(--vp-font-family-mono);
  font-size: 0.78rem;
  line-height: 1.75;
  color: #ededed;
  overflow-x: auto;
  color-scheme: dark;
}

.lp-deploy-note {
  padding: 11px 18px;
  border-top: 1px solid rgba(255, 255, 255, 0.1);
  background: #18181b;
  font-size: 0.78rem;
  line-height: 1.62;
  color: #a1a1aa;
}

.lp-deploy-note strong {
  color: #e4e4e7;
}

.lp-deploy-note code {
  font-family: var(--vp-font-family-mono);
  font-size: 0.75rem;
  padding: 1px 5px;
  border-radius: 4px;
  background: #27272a;
  color: #f4f4f5;
}

.lp-deploy-link {
  color: #52a8ff;
  text-decoration: underline;
  text-underline-offset: 2px;
  margin: 0 2px;
  transition: color 0.14s ease;
}

.lp-deploy-link:hover {
  color: #7cc0ff;
}

.lp-guide-grid {
  margin-top: 28px;
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 1px;
  background: var(--lp-border);
  border: 1px solid var(--lp-border);
  border-radius: 12px;
  overflow: hidden;
}

.lp-guide-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 20px;
  background: var(--lp-surface);
  text-decoration: none;
  transition: background 0.15s ease;
}

.lp-guide-card:hover {
  background: var(--lp-surface-hover);
}

.lp-gstep {
  font-family: var(--vp-font-family-mono);
  font-size: 0.71rem;
  font-weight: 650;
  color: var(--lp-dim);
}

.lp-guide-card strong {
  font-size: 0.93rem;
  font-weight: 650;
  letter-spacing: -0.015em;
  color: var(--lp-text);
}

.lp-guide-card p {
  margin: 0;
  font-size: 0.8rem;
  line-height: 1.58;
  color: var(--lp-muted);
}

/* ==================== FINAL CTA (SWISS ARCHITECTURAL FRAME) ==================== */
.lp-cta-sec {
  padding-top: 72px;
  padding-bottom: 92px;
}

.lp-cta-banner {
  position: relative;
  text-align: center;
  padding: 60px 28px;
  border: 1px solid var(--lp-border);
  background-color: var(--lp-bg-alt);
  background-image:
    linear-gradient(to right, var(--lp-grid-line) 1px, transparent 1px),
    linear-gradient(to bottom, var(--lp-grid-line) 1px, transparent 1px);
  background-size: 40px 40px;
}

.lp-crosshair {
  position: absolute;
  width: 11px;
  height: 11px;
  pointer-events: none;
}

.lp-crosshair::before,
.lp-crosshair::after {
  content: '';
  position: absolute;
  background: var(--lp-crosshair);
}

.lp-crosshair::before {
  left: 5px;
  top: 0;
  width: 1px;
  height: 11px;
}

.lp-crosshair::after {
  top: 5px;
  left: 0;
  width: 11px;
  height: 1px;
}

.lp-crosshair.tl { top: -6px; left: -6px; }
.lp-crosshair.tr { top: -6px; right: -6px; }
.lp-crosshair.bl { bottom: -6px; left: -6px; }
.lp-crosshair.br { bottom: -6px; right: -6px; }

.lp-cta-banner h2 {
  position: relative;
  margin: 0 !important;
  padding: 0 !important;
  border: none !important;
  font-size: clamp(1.55rem, 3vw, 2.2rem);
  font-weight: 700;
  letter-spacing: -0.035em;
  color: var(--lp-text);
}

.lp-cta-banner p {
  position: relative;
  margin: 14px auto 0;
  max-width: 560px;
  font-size: 0.93rem;
  line-height: 1.72;
  color: var(--lp-muted);
}

/* ==================== SHARED GEIST BADGES ==================== */
.lp-badge-slate {
  display: inline-flex;
  align-items: center;
  font-family: var(--vp-font-family-mono);
  font-size: 0.68rem;
  font-weight: 550;
  padding: 2px 8px;
  border-radius: 999px;
  border: 1px solid var(--lp-badge-slate-border);
  background: var(--lp-badge-slate-bg);
  color: var(--lp-badge-slate-fg);
  white-space: nowrap;
}

/* ==================== RESPONSIVE ==================== */
@media (max-width: 1024px) {
  .lp-scenario-box {
    grid-template-columns: 1fr;
  }

  .lp-guide-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 640px) {
  .lp-container {
    padding: 0 16px;
  }

  .lp-hero {
    padding: 28px 0 44px;
  }

  .lp-hero-title {
    font-size: clamp(28px, 9.2vw, 44px);
    margin-top: 18px;
    text-wrap: balance;
  }

  .lp-hero-sub { margin-top: 14px; font-size: 15px; text-wrap: pretty; }
  .lp-hero-actions { margin-top: 20px; gap: 8px; }
  .lp-hero-actions .lp-btn { padding-inline: 12px; min-height: 44px; font-size: 13px; }
  .lp-hero-actions .lp-btn-ghost { display: none; }
  .lp-hero-meta { margin-top: 10px; }
  .lp-hero-meta .lp-meta-static { display: none; }
  .lp-scenario-panel { min-width: 0; }
  .lp-scenario-box { grid-template-columns: minmax(0, 1fr); }
  .lp-flow-tabs { gap: 6px; }
  .lp-ftab { padding: 5px 10px; }
  .lp-hero .lp-cmd-pill {
    margin-top: 14px;
  }

  .lp-section {
    padding: 64px 0;
  }

  .lp-cta-sec {
    padding-top: 56px;
    padding-bottom: 68px;
  }

  .lp-cmd-pill {
    padding: 6px 6px 6px 10px;
    gap: 8px;
  }

  .lp-cmd-text {
    max-width: min(260px, 56vw);
  }

  .lp-meta-sep {
    display: none;
  }

  .lp-scenario-box {
    padding: 18px;
  }

  .lp-guide-grid {
    grid-template-columns: 1fr;
  }

  .lp-cta-banner {
    padding: 44px 20px;
  }
}
</style>
