<script setup lang="ts">
import { ref } from 'vue'
import { Search, X } from 'lucide-vue-next'
import { Input } from '@/components/ui'

const query = defineModel<string>({ required: true })
defineProps<{ label: string; placeholder: string }>()
const emit = defineEmits<{ submit: [] }>()
const field = ref<HTMLElement>()

function clear() {
  query.value = ''
  field.value?.querySelector('input')?.focus()
}

function onKeydown(event: KeyboardEvent) {
  if (event.isComposing) return
  if (event.key === 'Enter' && query.value.trim()) emit('submit')
  if (event.key === 'Escape' && query.value) {
    event.stopPropagation()
    clear()
  }
}
</script>

<template>
  <div ref="field" class="relative min-w-0">
    <Search :size="15" class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-muted" aria-hidden="true" />
    <Input
      v-model="query"
      role="searchbox"
      enterkeyhint="search"
      autocomplete="off"
      :aria-label="label"
      :placeholder="placeholder"
      class="h-[36px] pr-[40px] pl-[32px] text-[13px] max-md:h-[42px]"
      @keydown="onKeydown"
    />
    <button
      v-if="query"
      type="button"
      class="absolute inset-y-0 right-0 grid w-[42px] cursor-pointer place-items-center rounded-md text-ink-muted hover:text-ink"
      :aria-label="`清空${label}`"
      @click="clear"
    >
      <X :size="16" />
    </button>
  </div>
</template>
