import type { RouteLocationRaw } from 'vue-router'
import type {
  BusinessService, ManagedCertificateDTO, PluginId, RegisteredDomain, RuntimeIndexItem, ServerNode,
} from '@/types/domain'

export interface SearchEntry {
  kind: '功能' | '主机' | 'SSH' | '服务' | '域名' | '证书' | 'Docker' | 'systemd'
  label: string
  detail: string
  keywords?: string
  to: RouteLocationRaw
}

interface SearchSources {
  hosts: Pick<ServerNode, 'id' | 'name' | 'hostname' | 'ip' | 'region'>[]
  services: Pick<BusinessService, 'id' | 'name' | 'instances'>[]
  domains: Pick<RegisteredDomain, 'id' | 'domain' | 'registrar'>[]
  certificates: Pick<ManagedCertificateDTO, 'id' | 'name' | 'domains'>[]
  runtimes: RuntimeIndexItem[]
  groups?: { name: string; hostIds: string[] }[]
  enabled: (plugin: PluginId) => boolean
}

export function searchEntries({ hosts, services, domains, certificates, runtimes, groups = [], enabled }: SearchSources) {
  const entries: SearchEntry[] = [
    { kind: '功能', label: '服务器总览', detail: '全部主机', to: '/' },
    { kind: '功能', label: '需关注的主机', detail: '异常、断联和旧样本', to: '/?filter=abnormal' },
    { kind: '功能', label: '服务总览', detail: '项目与部署实例', to: '/services' },
  ]
  if (enabled('domains')) entries.push({ kind: '功能', label: '域名资产', detail: 'DNS 解析和站点入口', to: '/domains' })
  if (enabled('certificates')) entries.push({ kind: '功能', label: '自动证书', detail: 'TLS 签发与下发', to: '/certificates' })
  entries.push(
    { kind: '功能', label: '插件中心', detail: '插件与设置', to: '/plugins' },
    { kind: '功能', label: '系统设置', detail: '常规与外观', to: '/plugins?tab=settings' },
    { kind: '功能', label: 'AI 与权限', detail: '系统设置 · Claude', to: '/plugins?tab=settings&section=ai' },
    { kind: '功能', label: '安全与凭据', detail: '系统设置', to: '/plugins?tab=settings&section=security' },
    { kind: '功能', label: '版本与系统', detail: '检查更新', to: '/plugins?tab=settings&section=updates' },
    { kind: '功能', label: '审计记录', detail: '历史操作', to: '/plugins?tab=audit' },
  )
  const groupNames = new Map(groups.flatMap(g => g.hostIds.map(id => [id, g.name] as const)))
  const hostNames = new Map(hosts.map(h => [h.id, h.name]))
  for (const h of hosts) {
    const to = { name: 'host-detail', params: { hostId: h.id } }
    const detail = [groupNames.get(h.id), h.region, h.ip].filter(Boolean).join(' · ')
    const keywords = `${h.id} ${h.hostname}`
    entries.push({ kind: '主机', label: h.name, detail, keywords, to })
    if (enabled('web-ssh')) entries.push({ kind: 'SSH', label: `打开终端 · ${h.name}`, detail, keywords,
      to: { ...to, query: { tab: 'terminal' } } })
  }
  for (const svc of services) {
    const owners = new Set(svc.instances.map(i => hostNames.get(i.hostId)).filter(Boolean))
    entries.push({ kind: '服务', label: svc.name, detail: [...owners].join(' · ') || '服务总览',
      to: { name: 'services', query: { focus: svc.id } } })
  }
  if (enabled('domains')) {
    for (const d of domains) entries.push({ kind: '域名', label: d.domain, detail: d.registrar || 'DNS',
      to: { name: 'domains', query: { focus: d.id } } })
  }
  if (enabled('certificates')) {
    for (const c of certificates) entries.push({ kind: '证书', label: c.name, detail: c.domains.join(' · '),
      to: { name: 'certificates', query: { tab: 'managed', focus: c.id } } })
  }
  for (const item of runtimes) {
    const host = hostNames.get(item.hostId)
    if (!host || !enabled(item.kind)) continue
    entries.push({ kind: item.kind === 'docker' ? 'Docker' : 'systemd', label: item.name, detail: host,
      keywords: `${item.kind === 'docker' ? '容器' : '系统服务'} ${item.id} ${groupNames.get(item.hostId) ?? ''}`,
      to: { name: 'host-detail', params: { hostId: item.hostId }, query: { tab: item.kind, focus: item.id } } })
  }
  return entries
}

// Token matching avoids regex syntax and supports e.g. “sg redis” in either order.
export function matchEntries(entries: SearchEntry[], query: string) {
  const text = query.trim().toLowerCase()
  if (!text) return entries.filter(e => e.kind === '功能')
  const terms = text.split(/\s+/)
  const matches = []
  for (const entry of entries) {
    const label = entry.label.toLowerCase()
    const fields = `${label} ${entry.kind} ${entry.detail} ${entry.keywords ?? ''}`.toLowerCase()
    if (!terms.every(term => fields.includes(term))) continue
    const rank = label === text ? 0 : label.startsWith(text) ? 1 : label.includes(text) ? 2 : 3
    matches.push({ entry, rank })
  }
  return matches.sort((a, b) => a.rank - b.rank).map(m => m.entry)
}
