<script setup lang="ts">
import { computed } from 'vue'
import { Switch } from '@/components/ui'
import { usePluginStore, type PluginWithState } from '@/stores/plugins'

const props = defineProps<{ plugin: PluginWithState; resetting: boolean }>()
const emit = defineEmits<{ change: [enabled: boolean] }>()
const store = usePluginStore()
const saving = computed(() => store.isSaving(props.plugin.id))
</script>

<template>
  <!-- A label makes the status and the space around the switch one touch target. -->
  <label
    class="inline-flex min-h-[42px] shrink-0 cursor-pointer items-center gap-2 px-1 text-[13px] font-medium"
    @click.stop
  >
    <span v-if="!store.hasHydrated.value" class="text-ink-muted">
      {{ store.isHydrating.value ? '同步中…' : '状态未知' }}
    </span>
    <template v-else>
      <span v-if="saving" role="status" class="text-ink-muted">保存中…</span>
      <span v-else :class="plugin.enabled ? 'text-status-ok' : 'text-ink-muted'">
        {{ plugin.enabled ? '已启用' : '未启用' }}
      </span>
      <Switch
        v-if="plugin.toggleable !== false"
        :model-value="plugin.enabled"
        :disabled="saving || resetting || store.isHydrating.value"
        :aria-label="`切换 ${plugin.name}`"
        @update:model-value="emit('change', $event)"
      />
    </template>
  </label>
</template>
