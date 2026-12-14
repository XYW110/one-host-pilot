<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import {
  AlertTriangle,
  ArrowLeft,
  Clock,
  KeyRound,
  Loader2,
  ShieldAlert,
  ShieldBan,
  ShieldCheck,
} from 'lucide-vue-next'
import { Badge, Button, Dialog, Input } from '@/components/ui'
import { computeRemainingSeconds, useClaudeStore } from '@/stores/claude'
import { useThemeStore } from '@/stores/theme'
import type { BreakGlassChallengeResponse, ClaudeHostPolicyDTO } from '@/types/claude'

const props = defineProps<{
  open: boolean
  hostId: string
  hostName: string
}>()

const emit = defineEmits<{
  'update:open': [open: boolean]
  enabled: [policy: ClaudeHostPolicyDTO]
}>()

const claudeStore = useClaudeStore()
const { isLooseleaf } = useThemeStore()

const DURATION_OPTIONS: ReadonlyArray<{ value: number; label: string; badge?: string }> = [
  { value: 5, label: '5 分钟' },
  { value: 15, label: '15 分钟', badge: '推荐' },
  { value: 30, label: '30 分钟' },
]

const QUICK_REASONS: ReadonlyArray<string> = [
  '查杀木马 / 挖矿进程',
  '排查清理异常后门密钥',
  '应急修复防火墙与 SSH',
]

const demoConfirmation = import.meta.env.VITE_DEMO_MODE === 'true'
  ? '模拟环境：使用内置演示口令，无需输入真实密码。只模拟授权状态，不连接主机。'
  : ''
const step = ref<1 | 2>(1)
const durationMinutes = ref<number>(15)
const reason = ref<string>('')
const passwordStep1 = ref<string>('')
const passwordStep2 = ref<string>('')
const confirmRisk = ref<boolean>(false)

const challenge = ref<BreakGlassChallengeResponse | null>(null)
const challengeNowMs = ref<number>(Date.now())
let challengeTimer: ReturnType<typeof setInterval> | null = null

const submittingStep1 = ref<boolean>(false)
const submittingStep2 = ref<boolean>(false)
const errorMessage = ref<string | null>(null)

const globalKillSwitch = computed(() => Boolean(claudeStore.config.value?.globalWriteKillSwitch))
const togglingKillSwitch = computed(() => claudeStore.togglingKillSwitch.value)

const challengeRemainingSec = computed<number>(() => {
  if (!challenge.value?.expiresAt) return 0
  return computeRemainingSeconds(challenge.value.expiresAt, 0, challengeNowMs.value)
})

const isChallengeExpired = computed<boolean>(
  () => step.value === 2 && (!challenge.value || challengeRemainingSec.value <= 0),
)

const canSubmitStep1 = computed<boolean>(() => {
  const trimmedReason = reason.value.trim()
  return (
    !submittingStep1.value &&
    !globalKillSwitch.value &&
    Boolean(props.hostId) &&
    durationMinutes.value >= 5 &&
    durationMinutes.value <= 30 &&
    trimmedReason.length >= 2 &&
    trimmedReason.length <= 200 &&
    (!!demoConfirmation || passwordStep1.value.length > 0)
  )
})

const canSubmitStep2 = computed<boolean>(() => {
  return (
    !submittingStep2.value &&
    !globalKillSwitch.value &&
    !isChallengeExpired.value &&
    Boolean(challenge.value?.challengeToken) &&
    confirmRisk.value &&
    (!!demoConfirmation || passwordStep2.value.length > 0)
  )
})

function clearChallengeTimer() {
  if (challengeTimer) {
    clearInterval(challengeTimer)
    challengeTimer = null
  }
}

function startChallengeTimer() {
  clearChallengeTimer()
  challengeNowMs.value = Date.now()
  if (typeof window === 'undefined') return
  challengeTimer = setInterval(() => {
    challengeNowMs.value = Date.now()
    if (challengeRemainingSec.value <= 0) {
      clearChallengeTimer()
    }
  }, 1000)
}

function resetState() {
  clearChallengeTimer()
  step.value = 1
  durationMinutes.value = 15
  reason.value = ''
  passwordStep1.value = ''
  passwordStep2.value = ''
  confirmRisk.value = false
  challenge.value = null
  errorMessage.value = null
  submittingStep1.value = false
  submittingStep2.value = false
}

watch(
  () => [props.open, props.hostId] as const,
  ([isOpen]) => {
    if (isOpen) {
      resetState()
    } else {
      clearChallengeTimer()
      passwordStep1.value = ''
      passwordStep2.value = ''
    }
  },
)

onBeforeUnmount(() => {
  clearChallengeTimer()
  passwordStep1.value = ''
  passwordStep2.value = ''
})

function handleUpdateOpen(next: boolean) {
  if (submittingStep1.value || submittingStep2.value) return
  emit('update:open', next)
}

function handleBackToStep1() {
  clearChallengeTimer()
  step.value = 1
  challenge.value = null
  passwordStep1.value = ''
  passwordStep2.value = ''
  confirmRisk.value = false
  errorMessage.value = null
}

async function handleDisableKillSwitch() {
  errorMessage.value = null
  await claudeStore.toggleGlobalWriteKillSwitch(false)
}

async function handleSubmitStep1() {
  if (!canSubmitStep1.value) return
  submittingStep1.value = true
  errorMessage.value = null
  const pwd = import.meta.env.VITE_DEMO_MODE === 'true' ? 'demo' : passwordStep1.value
  try {
    const res = await claudeStore.createBreakGlassChallenge(props.hostId, {
      password: pwd,
      durationMinutes: durationMinutes.value,
      reason: reason.value.trim(),
    })
    passwordStep1.value = ''
    passwordStep2.value = ''
    confirmRisk.value = false
    challenge.value = res
    step.value = 2
    startChallengeTimer()
  } catch (err) {
    passwordStep1.value = ''
    errorMessage.value = err instanceof Error ? err.message : '第 1 次管理密码校验失败'
  } finally {
    submittingStep1.value = false
  }
}

async function handleSubmitStep2() {
  if (!canSubmitStep2.value || !challenge.value) return
  submittingStep2.value = true
  errorMessage.value = null
  const pwd = import.meta.env.VITE_DEMO_MODE === 'true' ? 'demo' : passwordStep2.value
  try {
    const updatedPolicy = await claudeStore.enableBreakGlass(props.hostId, {
      challengeToken: challenge.value.challengeToken,
      password: pwd,
      confirmRisk: true,
    })
    passwordStep2.value = ''
    clearChallengeTimer()
    emit('enabled', updatedPolicy)
    emit('update:open', false)
  } catch (err) {
    passwordStep2.value = ''
    errorMessage.value = err instanceof Error ? err.message : '第 2 次确认失败，请重试'
  } finally {
    submittingStep2.value = false
  }
}
</script>

<template>
  <Dialog
    :open="open"
    tone="danger"
    size="md"
    title="开启高危应急破窗模式"
    description="仅供安全事件应急响应（查杀木马、清理后门、修复 SSH/防火墙）使用，需通过双次管理密码确认。"
    audit-note="本次授权及窗口内执行的每条高危命令均会强制写入内核审计日志。"
    :prevent-close="submittingStep1 || submittingStep2"
    @update:open="handleUpdateOpen"
  >
    <div class="space-y-3.5">
      <!-- Step Indicator & Target Host -->
      <div class="flex flex-wrap items-center justify-between gap-2 rounded-[6px] border border-[var(--ll-danger-border)] bg-status-danger-bg/55 px-3 py-2">
        <div class="flex min-w-0 items-center gap-2 text-[12.5px]">
          <ShieldAlert class="h-4 w-4 shrink-0 text-status-danger" />
          <span class="font-semibold text-foreground truncate">{{ hostName || hostId }}</span>
          <code class="rounded bg-card/80 px-1.5 py-[1px] font-mono-num text-[10.5px] text-muted-foreground">
            {{ hostId }}
          </code>
        </div>
        <Badge variant="danger" size="xs" mono>
          步骤 {{ step }} / 2
        </Badge>
      </div>

      <!-- Global Kill Switch Blocker Notice with 1-Click Disable -->
      <div
        v-if="globalKillSwitch"
        class="flex flex-wrap items-center justify-between gap-2 rounded-[6px] border border-[var(--ll-warn-border)] bg-status-warn-bg/75 px-3 py-2 text-[12px] text-status-warn"
      >
        <span class="inline-flex min-w-0 flex-1 items-center gap-1.5">
          <ShieldBan class="h-3.5 w-3.5 shrink-0" />
          <span>全局 AI 写权限急停开关当前已开启，需先关闭全局急停才能启用应急破窗。</span>
        </span>
        <Button
          type="button"
          variant="outline"
          size="xs"
          class="shrink-0 whitespace-nowrap"
          :disabled="togglingKillSwitch"
          @click="handleDisableKillSwitch"
        >
          <Loader2 v-if="togglingKillSwitch" class="h-3 w-3 animate-spin" />
          <span>先关闭全局急停</span>
        </Button>
      </div>

      <!-- Error Alert -->
      <div
        v-if="errorMessage"
        class="flex items-start gap-2 rounded-[6px] border border-[var(--ll-danger-border)] bg-status-danger-bg px-3 py-2 text-[12px] text-status-danger"
      >
        <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" />
        <span class="min-w-0 flex-1 leading-snug">{{ errorMessage }}</span>
      </div>

      <!-- ================================================================
           STEP 1: Scope, TTL, Reason + 1st Admin Password
           ================================================================ -->
      <form
        v-if="step === 1"
        id="break-glass-step1-form"
        class="space-y-3.5"
        @submit.prevent="handleSubmitStep1"
      >
        <!-- Duration Pills -->
        <div class="space-y-1.5">
          <label class="block text-[12px] font-medium text-foreground">
            授权有效期（最长 30 分钟，永不永久开启）
          </label>
          <div class="grid grid-cols-3 gap-2">
            <button
              v-for="opt in DURATION_OPTIONS"
              :key="opt.value"
              type="button"
              class="flex cursor-pointer items-center justify-center gap-1.5 rounded-[6px] border px-2.5 py-2 text-[12.5px] font-medium transition-colors"
              :class="
                durationMinutes === opt.value
                  ? 'border-[var(--ll-danger-border)] bg-status-danger-bg text-status-danger shadow-xs'
                  : 'border-border bg-card text-muted-foreground hover:bg-muted/50 hover:text-foreground'
              "
              @click="durationMinutes = opt.value"
            >
              <Clock class="h-3.5 w-3.5 shrink-0" />
              <span>{{ opt.label }}</span>
              <span
                v-if="opt.badge"
                class="rounded bg-status-danger/15 px-1 py-[0.5px] text-[10px] font-semibold"
              >
                {{ opt.badge }}
              </span>
            </button>
          </div>
        </div>

        <!-- Required Reason + 3 Quick-Fill Chips -->
        <div class="space-y-1.5">
          <label for="bg-reason-input" class="block text-[12px] font-medium text-foreground">
            应急原因 <span class="text-status-danger">*</span>
          </label>
          <Input
            id="bg-reason-input"
            v-model="reason"
            size="sm"
            maxlength="200"
            placeholder="请填写本次应急处置原因（2–200 字，将记录至高危审计日志）"
            class="h-8.5 text-[12.5px]"
          />
          <div class="flex flex-wrap items-center gap-1.5 pt-0.5">
            <span class="text-[11px] text-muted-foreground">快捷填入：</span>
            <button
              v-for="chip in QUICK_REASONS"
              :key="chip"
              type="button"
              class="cursor-pointer rounded border border-border bg-muted/45 px-2 py-0.5 text-[11px] text-foreground transition-colors hover:border-[var(--ll-danger-border)] hover:bg-status-danger-bg/50"
              @click="reason = chip"
            >
              {{ chip }}
            </button>
          </div>
        </div>

        <!-- 1st Admin Password -->
        <p v-if="demoConfirmation" class="rounded-md bg-muted p-3 text-[13px] text-ink">{{ demoConfirmation }}</p>
        <div v-else class="space-y-1.5">
          <label for="bg-password-step1" class="flex items-center gap-1.5 text-[12px] font-medium text-foreground">
            <KeyRound class="h-3.5 w-3.5 text-status-danger" />
            <span>第 1 次输入当前面板管理密码</span>
          </label>
          <Input
            id="bg-password-step1"
            v-model="passwordStep1"
            type="password"
            autocomplete="off"
            size="sm"
            placeholder="输入控制端管理密码以签发 60 秒一次性挑战令牌"
            class="h-8.5 font-mono-num text-[12.5px]"
          />
        </div>
      </form>

      <!-- ================================================================
           STEP 2: Explicit Risk Verification + 2nd Admin Password
           ================================================================ -->
      <form
        v-else
        id="break-glass-step2-form"
        class="space-y-3.5"
        @submit.prevent="handleSubmitStep2"
      >
        <!-- Challenge Countdown & Selected Scope Summary -->
        <div class="flex flex-wrap items-center justify-between gap-2 rounded-[6px] border border-border bg-muted/35 px-3 py-2 text-[12px]">
          <div class="min-w-0 space-y-0.5">
            <div class="text-foreground">
              有效期：<strong class="font-mono-num">{{ challenge?.durationMinutes ?? durationMinutes }} 分钟</strong>
              <span class="mx-1.5 text-border">·</span>
              原因：<span class="font-medium">{{ challenge?.reason ?? reason }}</span>
            </div>
          </div>
          <Badge
            :variant="isChallengeExpired ? 'danger' : 'warn'"
            size="xs"
            mono
          >
            <Clock class="h-3 w-3" />
            <span>{{ isChallengeExpired ? '验证已超时' : `令牌剩余 ${challengeRemainingSec}s` }}</span>
          </Badge>
        </div>

        <!-- Explicit Red Risk Summary Box -->
        <div
          :class="
            isLooseleaf
              ? 'space-y-1.5 rounded-[var(--ll-radius)] border-[1.5px] border-[var(--ll-danger-border)] bg-status-danger-bg/65 p-3 text-[12px]'
              : 'space-y-1.5 rounded-[6px] border border-[var(--ll-danger-border)] bg-status-danger-bg/65 p-3 text-[12px]'
          "
        >
          <div class="flex items-center gap-1.5 font-semibold text-status-danger">
            <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
            <span>最终高危风险核对（请务必确认）</span>
          </div>
          <ul class="list-disc space-y-1 pl-4 text-[11.5px] leading-relaxed text-foreground/90">
            <li>窗口内默认<strong>免逐条审批直接执行</strong>，除非权限矩阵要求审批或禁用（仅通过专属高危工具 <code>ssh_emergency_exec</code>）</li>
            <li>允许检查/修改敏感路径（含 <code>authorized_keys</code>）、重启 <code>sshd</code> 与调整防火墙</li>
            <li>常规命令限制不再适用，仅拦截部分危险模式。输出可能包含敏感信息并发送给模型。</li>
            <li>授权到期自动失效。<strong>一键急停</strong>会请求中止在途任务，不能撤销已生效的更改。</li>
          </ul>
        </div>

        <!-- Expired Challenge Prompt -->
        <div
          v-if="isChallengeExpired"
          class="flex items-center justify-between gap-2 rounded-[6px] border border-[var(--ll-warn-border)] bg-status-warn-bg px-3 py-2 text-[12px] text-status-warn"
        >
          <span>60 秒二次验证窗口已过期，请返回步骤 1 重新验证密码。</span>
          <Button
            type="button"
            variant="outline"
            size="xs"
            class="shrink-0 whitespace-nowrap"
            @click="handleBackToStep1"
          >
            返回步骤 1
          </Button>
        </div>

        <!-- 2nd Admin Password (Intentionally Separate Input) -->
        <p v-if="demoConfirmation" class="rounded-md bg-muted p-3 text-[13px] text-ink">{{ demoConfirmation }}</p>
        <div v-else class="space-y-1.5">
          <label for="bg-password-step2" class="flex items-center gap-1.5 text-[12px] font-medium text-foreground">
            <KeyRound class="h-3.5 w-3.5 text-status-danger" />
            <span>第 2 次再次输入管理密码以最终授权</span>
          </label>
          <Input
            id="bg-password-step2"
            v-model="passwordStep2"
            type="password"
            autocomplete="off"
            size="sm"
            :disabled="isChallengeExpired"
            placeholder="请再次输入管理密码完成双次校验"
            class="h-8.5 font-mono-num text-[12.5px]"
          />
        </div>

        <!-- Explicit Risk Checkbox -->
        <label class="flex cursor-pointer items-start gap-2 rounded-[6px] border border-border bg-card px-3 py-2 text-[12px] select-none">
          <input
            v-model="confirmRisk"
            type="checkbox"
            :disabled="isChallengeExpired"
            class="mt-0.5 h-3.5 w-3.5 shrink-0 cursor-pointer accent-[var(--ds-red-700)]"
          />
          <span class="leading-snug text-foreground">
            我已确认上述高危风险，授权本次限时应急破窗
          </span>
        </label>
      </form>
    </div>

    <template #footer>
      <template v-if="step === 1">
        <Button
          type="button"
          variant="outline"
          size="sm"
          :disabled="submittingStep1"
          @click="handleUpdateOpen(false)"
        >
          取消
        </Button>
        <Button
          type="submit"
          form="break-glass-step1-form"
          variant="destructive"
          size="sm"
          :disabled="!canSubmitStep1"
        >
          <Loader2 v-if="submittingStep1" class="h-3.5 w-3.5 animate-spin" />
          <ShieldCheck v-else class="h-3.5 w-3.5" />
          <span>验证密码，进入最终确认 (1/2)</span>
        </Button>
      </template>

      <template v-else>
        <Button
          type="button"
          variant="outline"
          size="sm"
          :disabled="submittingStep2"
          @click="handleBackToStep1"
        >
          <ArrowLeft class="h-3.5 w-3.5" />
          <span>返回上一步</span>
        </Button>
        <Button
          type="submit"
          form="break-glass-step2-form"
          variant="destructive"
          size="sm"
          :disabled="!canSubmitStep2"
        >
          <Loader2 v-if="submittingStep2" class="h-3.5 w-3.5 animate-spin" />
          <ShieldAlert v-else class="h-3.5 w-3.5" />
          <span>确认开启高危破窗 (2/2)</span>
        </Button>
      </template>
    </template>
  </Dialog>
</template>
