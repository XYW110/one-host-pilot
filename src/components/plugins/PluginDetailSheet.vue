<script setup lang="ts">
import { computed, type Component } from 'vue'
import { DialogDescription, DialogTitle } from 'reka-ui'
import {
  Activity,
  ArrowUpRight,
  Boxes,
  Compass,
  LayoutGrid,
  Palette,
  Play,
  Server,
  Settings2,
  ShieldCheck,
  SlidersHorizontal,
  Wrench,
} from 'lucide-vue-next'
import { InkCard } from '@/components/looseleaf'
import { Badge, Button, Sheet } from '@/components/ui'
import PluginToggle from './PluginToggle.vue'
import type { PluginWithState } from '@/stores/plugins'
import type { PluginId, PluginScope } from '@/types/domain'

const props = withDefaults(
  defineProps<{
    open: boolean
    plugin: PluginWithState | null
    resetting?: boolean
  }>(),
  {
    resetting: false,
  },
)

const emit = defineEmits<{
  'update:open': [open: boolean]
  'toggle-enabled': [pluginId: PluginId, enabled: boolean]
  'open-settings': [plugin: PluginWithState]
  'go-hosts': []
}>()

interface ContributionGroup {
  key: string
  label: string
  icon: Component
  items: string[]
}

const RUNTIME_PROVIDER_LABELS: Record<string, string> = {
  'bt-project': '宝塔项目',
  'bt-site': '宝塔站点',
  docker: 'Docker',
  systemd: 'systemd',
}

function getScopeMeta(scope: PluginScope): {
  label: string
  variant: 'outline' | 'muted'
} {
  if (scope === 'global') return { label: '全局配置', variant: 'outline' }
  if (scope === 'host') return { label: '按主机配置', variant: 'outline' }
  return { label: '免配置', variant: 'muted' }
}

function getOriginMeta(plugin: PluginWithState): {
  label: string
  variant: 'default' | 'outline' | 'secondary'
} {
  if (plugin.builtin === false) {
    return { label: '社区扩展', variant: 'default' }
  }
  if (plugin.category === 'integration' || !plugin.defaultEnabled) {
    return { label: '可选集成', variant: 'outline' }
  }
  return { label: '内置模块', variant: 'secondary' }
}

const scopeMeta = computed(() =>
  props.plugin ? getScopeMeta(props.plugin.scope) : getScopeMeta('none'),
)

const originMeta = computed(() => (props.plugin ? getOriginMeta(props.plugin) : null))

const contributionGroups = computed<ContributionGroup[]>(() => {
  const plugin = props.plugin
  if (!plugin) return []

  const c = plugin.contributes ?? {}
  const groups: ContributionGroup[] = []

  if (c.hostTabs?.length) {
    groups.push({
      key: 'hostTabs',
      label: '主机详情页签',
      icon: LayoutGrid,
      items: c.hostTabs,
    })
  }
  if (c.navItems?.length) {
    groups.push({
      key: 'navItems',
      label: '一级导航入口',
      icon: Compass,
      items: c.navItems,
    })
  }
  if (c.cardSummaries?.length) {
    groups.push({
      key: 'cardSummaries',
      label: '总览卡片摘要',
      icon: Activity,
      items: c.cardSummaries,
    })
  }
  if (c.runtimeProviders?.length) {
    groups.push({
      key: 'runtimeProviders',
      label: '支持的运行环境',
      icon: Boxes,
      items: c.runtimeProviders.map((id) => RUNTIME_PROVIDER_LABELS[id] ?? id),
    })
  }
  if (c.serviceActions?.length) {
    groups.push({
      key: 'serviceActions',
      label: '服务操作能力',
      icon: Play,
      items: c.serviceActions,
    })
  }
  if (c.hostActions?.length) {
    groups.push({
      key: 'hostActions',
      label: '主机操作',
      icon: Wrench,
      items: c.hostActions,
    })
  }
  if (plugin.hostSettingsSection?.title) {
    groups.push({
      key: 'hostSettingsSection',
      label: '主机设置扩展',
      icon: SlidersHorizontal,
      items: [plugin.hostSettingsSection.title],
    })
  }
  if (c.themeLayers?.length) {
    groups.push({
      key: 'themeLayers',
      label: '主题外观层',
      icon: Palette,
      items: c.themeLayers,
    })
  }

  return groups
})

const configHint = computed(() => {
  if (props.plugin?.scope === 'host') return '启用后，选择目标主机，在「主机设置」或对应页签中单独配置。'
  if (props.plugin?.id === 'domains' || props.plugin?.id === 'certificates') {
    return '域名资产与自动证书共用 DNS 账号池。修改账号会影响引用该账号的配置。'
  }
  return ''
})

function handleToggle(next: boolean) {
  if (!props.plugin || props.plugin.toggleable === false) return
  emit('toggle-enabled', props.plugin.id, next)
}

function handleOpenSettings() {
  if (!props.plugin) return
  emit('open-settings', props.plugin)
}

function handleGoHosts() {
  emit('update:open', false)
  emit('go-hosts')
}
</script>

<template>
  <Sheet
    :open="open"
    side="right"
    size="md"
    :title="plugin?.name ?? '插件详情'"
    class="[&_button:not([role=switch])]:min-h-[42px] [&_button:not([role=switch])]:min-w-[42px]"
    @update:open="emit('update:open', $event)"
  >
    <template v-if="plugin" #header>
      <div class="flex min-w-0 items-start gap-3">
        <span class="grid size-[40px] shrink-0 place-items-center rounded-lg border" :class="plugin.iconTileClass" aria-hidden="true">
          <component :is="plugin.icon" :size="20" />
        </span>
        <div class="min-w-0 space-y-1">
          <DialogTitle class="font-hand text-[16px] font-semibold leading-snug text-ink">
            {{ plugin.name }}
          </DialogTitle>
          <DialogDescription class="flex flex-wrap items-center gap-x-2 text-[13px] text-ink-muted">
            <span class="font-mono-num">{{ plugin.id }}</span>
            <span v-if="plugin.version">v{{ plugin.version }}</span>
            <span v-if="plugin.author">{{ plugin.author }}</span>
          </DialogDescription>
        </div>
      </div>
    </template>

    <div v-if="plugin" class="min-w-0 space-y-4 text-[13px] leading-relaxed text-ink-2">
      <InkCard :seed="`plugin-detail-status:${plugin.id}`" density="crisp" padding="sm">
        <div class="flex flex-wrap items-center justify-between gap-2 border-b border-border pb-1.5">
          <PluginToggle :plugin="plugin" :resetting="resetting" @change="handleToggle" />
          <span class="text-ink-muted">{{ plugin.defaultEnabled ? '默认开启' : '默认关闭' }}</span>
        </div>
        <div class="mt-3 flex gap-2">
          <ShieldCheck :size="16" class="mt-0.5 shrink-0 text-marker" aria-hidden="true" />
          <div>
            <h3 class="font-semibold text-ink">停用影响</h3>
            <p class="mt-1">{{ plugin.disableImpactNote }}</p>
          </div>
        </div>
      </InkCard>

      <section class="space-y-2">
        <div class="flex flex-wrap items-center gap-1.5">
          <Badge :variant="scopeMeta.variant">{{ scopeMeta.label }}</Badge>
          <Badge v-if="originMeta" :variant="originMeta.variant">{{ originMeta.label }}</Badge>
          <Badge variant="secondary">{{ plugin.categoryLabel }}</Badge>
        </div>
        <p>{{ plugin.longDesc || plugin.shortDesc }}</p>
        <p v-if="configHint" class="text-ink-muted">{{ configHint }}</p>
      </section>

      <section v-if="plugin.prerequisites?.length" class="space-y-1">
        <h3 class="text-[14px] font-semibold text-ink">使用前提</h3>
        <ul class="list-disc space-y-1 pl-5">
          <li v-for="item in plugin.prerequisites" :key="item">{{ item }}</li>
        </ul>
      </section>

      <details v-if="contributionGroups.length || plugin.tags?.length" :key="plugin.id" class="border-t border-border">
        <summary class="min-h-[44px] cursor-pointer py-3 font-medium text-ink">能力扩展点与标签</summary>
        <dl class="space-y-2.5">
          <div v-for="group in contributionGroups" :key="group.key" class="flex flex-wrap gap-2">
            <dt class="inline-flex min-w-[120px] items-center gap-2 text-ink-muted">
              <component :is="group.icon" :size="14" />{{ group.label }}
            </dt>
            <dd class="break-words">{{ group.items.join('、') }}</dd>
          </div>
          <div v-if="plugin.tags?.length" class="flex flex-wrap gap-1.5">
            <Badge v-for="tag in plugin.tags" :key="tag" variant="outline">{{ tag }}</Badge>
          </div>
        </dl>
      </details>
    </div>

    <template v-if="plugin" #footer>
      <div class="flex flex-wrap justify-end gap-2">
        <Button variant="ghost" @click="emit('update:open', false)">关闭</Button>
        <Button v-if="plugin.hasGlobalSettings" variant="default" @click="handleOpenSettings">
          <Settings2 :size="15" />打开全局配置
        </Button>
        <Button v-else-if="plugin.scope === 'host'" @click="handleGoHosts">
          <Server :size="15" />前往主机列表<ArrowUpRight :size="14" />
        </Button>
      </div>
    </template>
  </Sheet>
</template>
