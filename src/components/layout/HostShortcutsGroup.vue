<script setup lang="ts">
import { ref } from 'vue'
import { Trash2, X } from 'lucide-vue-next'
import { useHostPreferences, type HostGroup } from '@/stores/hostPreferences'
import { useOpsStore } from '@/stores/ops'

const props = defineProps<{ group?: HostGroup }>()
const emit = defineEmits<{ close: [] }>()
const { groups, saveGroup, removeGroup } = useHostPreferences()
const { servers } = useOpsStore()
const name = ref(props.group?.name ?? '')
const selected = ref([...(props.group?.hostIds ?? [])])
const duplicate = ref(false)
const confirmingDelete = ref(false)

function save() {
  if (saveGroup(props.group?.name ?? '', name.value, selected.value)) emit('close')
  else duplicate.value = true
}

function otherGroup(hostId: string) {
  return groups.value.find((g) => g !== props.group && g.hostIds.includes(hostId))?.name
}
</script>

<template>
  <form class="flex min-h-0 flex-1 flex-col gap-2" @submit.prevent="save" @keydown.esc.stop.prevent="emit('close')">
    <div class="flex items-center justify-between">
      <strong class="font-medium">{{ group ? '编辑分组' : '新建分组' }}</strong>
      <button type="button" class="group-action" aria-label="取消编辑" title="取消编辑" @click="emit('close')">
        <X class="size-4" />
      </button>
    </div>
    <input
      v-model="name"
      aria-label="分组名称"
      placeholder="分组名称"
      required
      maxlength="32"
      autocomplete="off"
      class="min-h-[40px] w-full shrink-0 rounded-md border border-input bg-background px-2.5 text-[16px] lg:min-h-[32px] lg:text-[13px]"
      @input="duplicate = false"
    />
    <p v-if="duplicate" role="alert" class="text-status-danger">分组名称已存在</p>
    <p class="text-[13px] text-ink-muted">勾选主机移入此组，仅保存于当前浏览器。</p>
    <div class="min-h-[90px] max-h-[36dvh] overflow-y-auto overscroll-contain lg:max-h-none lg:flex-1" role="group" aria-label="组内主机">
      <label
        v-for="host in servers"
        :key="host.id"
        :title="`${host.name} · ${host.id} · ${host.ip}`"
        class="flex min-h-[44px] cursor-pointer items-center gap-2 rounded-md px-1.5 hover:bg-[var(--sb-hover)] lg:min-h-[32px]"
      >
        <input v-model="selected" type="checkbox" :value="host.id" class="size-[16px] shrink-0 accent-marker" />
        <span class="truncate">{{ host.name }}</span>
        <span class="ml-auto max-w-1/3 truncate text-[13px] text-ink-muted">{{ otherGroup(host.id) }}</span>
      </label>
    </div>
    <div v-if="group && confirmingDelete" class="flex flex-wrap items-center justify-end gap-1">
      <span class="w-full">仅删除分组，主机不受影响。</span>
      <button type="button" class="group-action" @click="confirmingDelete = false">取消</button>
      <button type="button" class="group-action text-status-danger" @click="removeGroup(group.name); emit('close')">确认删除</button>
    </div>
    <div v-else class="flex items-center justify-end gap-1">
      <button
        v-if="group"
        type="button"
        class="group-action mr-auto text-status-danger"
        title="删除分组"
        aria-label="删除分组"
        @click="confirmingDelete = true"
      >
        <Trash2 class="size-4" />
      </button>
      <button type="button" class="group-action" @click="emit('close')">取消</button>
      <button
        type="submit"
        class="min-h-[40px] cursor-pointer rounded-md bg-primary px-3 text-primary-foreground disabled:opacity-50 lg:min-h-[30px]"
        :disabled="!name.trim()"
      >保存</button>
    </div>
  </form>
</template>

<style scoped>
.group-action {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 40px;
  min-height: 40px;
  padding: 0 7px;
  cursor: pointer;
  border-radius: var(--radius);
}
.group-action:hover { background: var(--sb-hover); }
@media (min-width: 64rem) {
  .group-action { min-height: 30px; min-width: 30px; }
}
</style>
