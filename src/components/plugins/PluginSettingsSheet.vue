<script setup lang="ts">
import { computed } from 'vue'
import type { PluginId } from '@/types/domain'
import { useOpsStore } from '@/stores/ops'
import { usePluginStore } from '@/stores/plugins'
import { Sheet } from '@/components/ui'
import DnsAccountManager from '@/components/dns/DnsAccountManager.vue'

const props = defineProps<{
  open: boolean
  pluginId: PluginId | null
  pluginName?: string
}>()

const emit = defineEmits<{
  'update:open': [open: boolean]
}>()

const opsStore = useOpsStore()
const pluginStore = usePluginStore()
const hasPendingConfirm = computed(() => opsStore.pendingAction.value !== null)
const isDomainsEnabled = computed(() => pluginStore.hasHydrated.value && pluginStore.isEnabled('domains'))
const isSharedDnsSheet = computed(
  () => props.pluginId === 'domains' || props.pluginId === 'certificates',
)

const title = computed(() => {
  if (isSharedDnsSheet.value) return '共享 DNS 账号池'
  return props.pluginName ? `配置 · ${props.pluginName}` : '插件配置'
})

const description = computed(() => {
  if (isSharedDnsSheet.value) {
    return '支持 Cloudflare、阿里云 DNS、腾讯云 API 3.0 与 DNSPod Token。'
  }
  return '保存插件参数与加密凭据。'
})

function handleSheetOpenChange(next: boolean) {
  if (!next && hasPendingConfirm.value) return
  emit('update:open', next)
}
</script>

<template>
  <Sheet
    :open="open"
    side="right"
    :size="isSharedDnsSheet ? 'lg' : 'md'"
    :prevent-close="hasPendingConfirm"
    class="[&_p]:text-[13px] [&_input]:text-[13px] [&_button:not([role=switch])]:text-[13px] max-md:[&_input]:min-h-[42px] max-md:[&_button:not([role=switch])]:min-h-[42px] max-md:[&_button:not([role=switch])]:min-w-[42px]"
    :title="title"
    :description="description"
    @update:open="handleSheetOpenChange"
  >
    <DnsAccountManager
      v-if="isSharedDnsSheet"
      class="dns-settings"
      :active="open"
      :show-sync-action="isDomainsEnabled"
      layout="stack"
    />
  </Sheet>
</template>

<style scoped>
.dns-settings, .dns-settings :deep(form label), .dns-settings :deep(.text-xs) { font-size: 13px; }
/* Extend the touch area without stretching the shared switch track. */
.dns-settings :deep([role=switch])::before {
  content: '';
  position: absolute;
  inset: -13px -6px;
}
</style>
