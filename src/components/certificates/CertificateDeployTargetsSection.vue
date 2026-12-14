<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  AlertTriangle,
  Pencil,
  Plus,
  RefreshCw,
  Send,
  Server,
  Terminal,
  Trash2,
  WifiOff,
} from 'lucide-vue-next'
import { Badge, Button } from '@/components/ui'
import { formatTimeShort } from '@/components/host/hostFormat'
import CertificateDeployTargetForm from './CertificateDeployTargetForm.vue'
import type { CertificateDeployTargetPrefill } from './certificateObservation'
import {
  getBtSiteTypeLabel,
  getDeployTargetStatusMeta,
  getDeployTargetTypeShortLabel,
  getHostReloadActionLabel,
  useCertificatesStore,
} from '@/stores/certificates'
import type {
  CertificateDeployTargetDTO,
  ManagedCertificateDTO,
} from '@/types/domain'

const props = defineProps<{
  cert: ManagedCertificateDTO
  loading: boolean
  loadFailed: boolean
  initialTargetPrefill?: CertificateDeployTargetPrefill | null
}>()

const emit = defineEmits<{
  'prefill-consumed': []
}>()

const certStore = useCertificatesStore()

const showForm = ref(false)
const formAnchor = ref<HTMLElement | null>(null)
const editingTarget = ref<CertificateDeployTargetDTO | null>(null)
const activePrefill = ref<CertificateDeployTargetPrefill | null>(null)

const targets = computed<CertificateDeployTargetDTO[]>(
  () => certStore.activeCertificateTargets.value[props.cert.id] ?? [],
)

const enabledTargetCount = computed(() => targets.value.filter((t) => t.enabled).length)
const isBatchDeploying = computed(() => certStore.isDeployingCert(props.cert.id))
const deploying = computed(() => isBatchDeploying.value || targets.value.some((t) => certStore.isDeployingTarget(t.id)))
const canDeploy = computed(() =>
  props.cert.hasCertificate && !props.loading && !props.loadFailed && !deploying.value &&
  props.cert.status !== 'issuing' && !certStore.isIssuingCert(props.cert.id),
)

watch(formAnchor, (el) => el?.scrollIntoView({ block: 'start' }), { flush: 'post' })

watch(
  () => props.cert.id,
  () => {
    if (!props.initialTargetPrefill) {
      showForm.value = false
      editingTarget.value = null
      activePrefill.value = null
    }
  },
)

watch(
  [() => props.cert.id, () => props.initialTargetPrefill],
  ([, prefill]) => {
    if (prefill) {
      editingTarget.value = null
      activePrefill.value = prefill
      showForm.value = true
    }
  },
  { immediate: true },
)

function openAddForm() {
  editingTarget.value = null
  activePrefill.value = null
  showForm.value = true
}

function openEditForm(target: CertificateDeployTargetDTO) {
  editingTarget.value = target
  activePrefill.value = null
  showForm.value = true
}

function closeForm() {
  const hadPrefill = activePrefill.value !== null
  showForm.value = false
  editingTarget.value = null
  activePrefill.value = null
  if (hadPrefill) {
    emit('prefill-consumed')
  }
}

function handleBatchDeploy() {
  if (!canDeploy.value || enabledTargetCount.value === 0) return
  certStore.requestDeployCertificate(props.cert, enabledTargetCount.value)
}

function handleSingleDeploy(target: CertificateDeployTargetDTO) {
  if (!canDeploy.value || !target.enabled) return
  certStore.requestDeployTarget(props.cert, target)
}

function handleDeleteTarget(target: CertificateDeployTargetDTO) {
  certStore.requestDeleteDeployTarget(props.cert, target)
}

function hostStatusBadge(status: string | undefined): { label: string; variant: 'ok' | 'warn' | 'danger' | 'secondary' } {
  switch (status) {
    case 'online':
      return { label: '在线', variant: 'ok' }
    case 'stale':
      return { label: '旧样本', variant: 'warn' }
    case 'disconnected':
      return { label: '断联', variant: 'danger' }
    default:
      return { label: '未知', variant: 'secondary' }
  }
}
</script>

<template>
  <section class="space-y-2.5 rounded-lg border border-border bg-card p-3">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex flex-wrap items-center gap-1.5">
        <span class="inline-flex items-center gap-1.5 font-semibold text-ink">
          <Server class="h-3.5 w-3.5 text-ink-muted" />
          <span>证书部署目标</span>
        </span>
        <Badge variant="secondary" size="xs" mono>
          {{ cert.targetSummary.enabled }} / {{ cert.targetSummary.total }} 已启用
        </Badge>
        <Badge v-if="cert.targetSummary.synced > 0" variant="ok" size="xs" mono>
          已同步 {{ cert.targetSummary.synced }}
        </Badge>
        <Badge v-if="cert.targetSummary.pendingCatchup > 0" variant="warn" size="xs" mono>
          待补发 {{ cert.targetSummary.pendingCatchup }}
        </Badge>
        <Badge v-if="cert.targetSummary.failed > 0" variant="danger" size="xs" mono>
          失败 {{ cert.targetSummary.failed }}
        </Badge>
      </div>

      <div v-if="!showForm" class="flex flex-wrap items-center gap-1.5">
        <Button
          v-if="enabledTargetCount > 0"
          size="xs"
          variant="outline"
          :disabled="!canDeploy"
          @click="handleBatchDeploy"
        >
          <RefreshCw v-if="isBatchDeploying" class="h-3 w-3 animate-spin" />
          <Send v-else class="h-3 w-3" />
          <span>{{ isBatchDeploying ? '下发中…' : `下发全部启用目标 (${enabledTargetCount})` }}</span>
        </Button>

        <Button
          size="xs"
          variant="outline"
          :disabled="loading || loadFailed || deploying"
          @click="openAddForm"
        >
          <Plus class="h-3 w-3" />
          <span>添加部署目标</span>
        </Button>
      </div>
    </div>

    <div v-if="showForm" ref="formAnchor" class="scroll-mt-3">
      <CertificateDeployTargetForm
        :cert="cert"
        :editing-target="editingTarget"
        :prefill="activePrefill"
        @cancel="closeForm"
        @saved="closeForm"
      />
    </div>
    <p v-else-if="loading" role="status" class="text-ink-muted">正在加载部署目标…</p>
    <p v-else-if="loadFailed" class="text-status-warn">请重新加载详情后再操作部署目标。</p>
    <p v-else-if="!targets.length" class="text-ink-muted">
      当前仅托管证书。添加主机文件、1Panel 或宝塔站点后，才能向目标下发证书和私钥。
    </p>
    <p v-else-if="!cert.hasCertificate" class="text-ink-2">已保存目标，需先签发证书才能下发。</p>
    <p v-else-if="!enabledTargetCount" class="text-ink-muted">所有目标均已停用。编辑目标并启用后才能下发。</p>
    <div v-else class="space-y-1 text-ink-2">
      <p>手动签发后需另行确认下发。批量操作会覆盖所有启用目标，包括已同步的目标，并按各自配置重载服务。</p>
      <p v-if="cert.targetSummary.pendingCatchup" class="text-status-warn">
        断联目标恢复在线后，后台可自动补发。因证书更新而待同步的目标，请手动下发。
      </p>
      <p v-if="cert.targetSummary.failed" class="text-status-danger">请检查失败目标的主机连接和配置，修复后可单独重试，无需重新签发。</p>
    </div>

    <div v-if="!showForm && !loadFailed && targets.length" class="space-y-2">
      <div
        v-for="target in targets"
        :key="target.id"
        class="space-y-2 rounded-md border bg-muted/15 p-2.5"
        :class="!target.enabled ? 'border-border opacity-70' : target.status === 'failed' ? 'border-[var(--ll-danger-border)]' : 'border-border'"
      >
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div class="min-w-0 flex-[1_1_230px] space-y-1">
            <div class="flex flex-wrap items-center gap-1.5">
              <span class="truncate font-semibold text-ink" :title="target.name">
                {{ target.name }}
              </span>
              <Badge variant="outline" size="xs">
                {{ getDeployTargetTypeShortLabel(target.targetType) }}
              </Badge>
              <Badge
                :variant="getDeployTargetStatusMeta(target.status, target.needsSync).variant"
                size="xs"
              >
                {{ getDeployTargetStatusMeta(target.status, target.needsSync).label }}
              </Badge>
              <Badge v-if="!target.enabled" variant="secondary" size="xs">已停用</Badge>
            </div>

            <div class="flex flex-wrap items-center gap-1.5 text-[13px] text-ink-2">
              <span>主机：{{ target.hostName || target.hostId }}</span>
              <Badge :variant="hostStatusBadge(target.hostProbeStatus).variant" size="xs">
                <WifiOff v-if="target.hostProbeStatus === 'disconnected'" class="mr-0.5 h-2.5 w-2.5" />
                {{ hostStatusBadge(target.hostProbeStatus).label }}
              </Badge>
              <template v-if="target.targetType === 'managed_host_file'">
                <span class="text-ink-faint">·</span>
                <span>重载：{{ getHostReloadActionLabel(target.config.reloadAction) }}</span>
                <span
                  v-if="target.config.systemdUnit"
                  class="font-mono-num text-ink-muted"
                >
                  ({{ target.config.systemdUnit }})
                </span>
                <span
                  v-if="target.config.dockerContainer"
                  class="font-mono-num text-ink-muted"
                >
                  ({{ target.config.dockerContainer }})
                </span>
              </template>
              <template v-else-if="target.targetType === 'one_panel_site'">
                <span class="text-ink-faint">·</span>
                <span>
                  {{
                    target.config.deployMode === 'website_id'
                      ? `1Panel 绑定网站 #${target.config.websiteId ?? '—'}`
                      : `1Panel 覆盖证书 #${target.config.sslId ?? '—'}`
                  }}
                </span>
              </template>
              <template v-else-if="target.targetType === 'bt_panel_site'">
                <span class="text-ink-faint">·</span>
                <span>{{ getBtSiteTypeLabel(target.config.siteType) }}</span>
                <span v-if="target.config.projectType" class="text-ink-muted">
                  ({{ target.config.projectType }})
                </span>
              </template>
            </div>
          </div>

          <div class="flex flex-wrap items-center gap-1">
            <Button
              size="xs"
              variant="outline"
              class="h-6 px-2 text-[13px]"
              :disabled="!canDeploy || !target.enabled"
              @click="handleSingleDeploy(target)"
            >
              <RefreshCw v-if="certStore.isDeployingTarget(target.id)" class="h-3 w-3 animate-spin" />
              <Send v-else class="h-3 w-3" />
              <span>
                {{
                  certStore.isDeployingTarget(target.id) ? '下发中…'
                    : target.status === 'failed' ? '重试下发'
                      : target.status === 'blocked_disconnected' || target.status === 'pending_retry' ? '立即补发'
                        : '立即下发'
                }}
              </span>
            </Button>

            <Button
              size="xs"
              variant="ghost"
              class="h-6 px-1.5 text-[13px]"
              :aria-label="`编辑部署目标 ${target.name}`"
              title="编辑部署目标"
              :disabled="deploying || loading"
              @click="openEditForm(target)"
            >
              <Pencil class="h-3 w-3" />
            </Button>

            <Button
              size="xs"
              variant="ghost"
              class="h-6 px-1.5 text-[13px] text-ink-muted hover:bg-status-danger-bg hover:text-status-danger"
              :aria-label="`删除部署目标 ${target.name}`"
              title="删除部署目标"
              :disabled="deploying || loading"
              @click="handleDeleteTarget(target)"
            >
              <Trash2 class="h-3 w-3" />
            </Button>
          </div>
        </div>

        <!-- 路径与自定义命令摘要 -->
        <div
          v-if="target.targetType === 'managed_host_file'"
          class="space-y-1 rounded border border-border/60 bg-card/80 px-2.5 py-1.5 text-[12px]"
        >
          <div class="font-mono-num break-all text-ink-2" :title="target.config.certPath">
            <span class="text-ink-muted">fullchain (0644):</span> {{ target.config.certPath }}
          </div>
          <div class="font-mono-num break-all text-ink-2" :title="target.config.keyPath">
            <span class="text-ink-muted">privkey (0600):</span> {{ target.config.keyPath }}
          </div>
          <div
            v-if="target.config.reloadAction === 'custom_shell' && target.config.customShellCommand"
            class="flex items-start gap-1.5 pt-0.5 text-ink-2"
          >
            <Terminal class="mt-0.5 h-3 w-3 shrink-0 text-status-warn" />
            <code class="font-mono-num break-all text-ink">{{ target.config.customShellCommand }}</code>
            <Badge variant="outline" size="xs" class="shrink-0">
              {{ target.config.rollbackOnFailure === false ? '失败不回滚' : '失败自动回滚' }}
            </Badge>
          </div>
        </div>

        <!-- 1Panel 网站证书目标摘要 -->
        <div
          v-else-if="target.targetType === 'one_panel_site'"
          class="space-y-1 rounded border border-border/60 bg-card/80 px-2.5 py-1.5 text-[12px]"
        >
          <div class="flex flex-wrap items-center justify-between gap-1.5 text-ink-2">
            <span>
              <span class="text-ink-muted">下发模式：</span>
              {{
                target.config.deployMode === 'website_id'
                  ? '绑定到指定网站'
                  : '覆盖已有证书并同步所有关联站点'
              }}
            </span>
            <Badge variant="outline" size="xs">仅网站 SSL</Badge>
          </div>
          <div class="font-mono-num truncate text-ink-2">
            <template v-if="target.config.deployMode === 'website_id'">
              <span class="text-ink-muted">websiteId:</span> #{{ target.config.websiteId ?? '—' }}
              <span v-if="target.config.websiteName" class="text-ink-muted">
                · {{ target.config.websiteName }}
              </span>
            </template>
            <template v-else>
              <span class="text-ink-muted">sslId:</span> #{{ target.config.sslId ?? '—' }}
              <span v-if="target.config.sslPrimaryDomain" class="text-ink-muted">
                · {{ target.config.sslPrimaryDomain }}
              </span>
              <span v-if="target.config.description" class="text-ink-muted">
                · {{ target.config.description }}
              </span>
            </template>
          </div>
        </div>

        <!-- 宝塔面板站点 SSL 摘要 -->
        <div
          v-else-if="target.targetType === 'bt_panel_site'"
          class="space-y-1 rounded border border-border/60 bg-card/80 px-2.5 py-1.5 text-[12px]"
        >
          <div class="flex flex-wrap items-center gap-1.5 text-ink-2">
            <span class="text-ink-muted">宝塔站点：</span>
            <span class="font-mono-num font-medium text-ink">{{ target.config.siteName || '—' }}</span>
            <Badge
              :variant="target.config.siteType === 'docker' ? 'default' : 'secondary'"
              size="xs"
            >
              {{ getBtSiteTypeLabel(target.config.siteType) }}
            </Badge>
            <span v-if="target.config.siteId" class="font-mono-num text-ink-muted">
              #{{ target.config.siteId }}
            </span>
          </div>
          <div class="font-mono-num text-ink-muted">
            仅更新网站 SSL，不修改宝塔控制台证书。
          </div>
        </div>

        <!-- 最近下发指纹与时间 / 报错提示 -->
        <div class="flex flex-wrap items-center justify-between gap-2 text-[12px] text-ink-faint">
          <span class="font-mono-num">
            <template v-if="target.lastDeployedFingerprint">
              上次下发指纹 {{ target.lastDeployedFingerprint.slice(0, 16) }}…
            </template>
            <template v-else>尚未下发</template>
          </span>
          <span v-if="target.lastDeployedAt" class="font-mono-num">
            上次成功：{{ formatTimeShort(target.lastDeployedAt) }}
          </span>
        </div>

        <div
          v-if="target.lastError"
          class="flex items-start gap-1.5 rounded border border-[var(--ll-danger-border)] bg-status-danger-bg/80 px-2 py-1.5 text-[13px] text-status-danger"
        >
          <AlertTriangle class="mt-0.5 h-3 w-3 shrink-0" />
          <span class="break-words">{{ target.lastError }}</span>
        </div>
      </div>
    </div>
  </section>
</template>
