import { ref, watch } from 'vue'

export interface HostGroup {
  name: string
  hostIds: string[]
}

const demoMode = import.meta.env.VITE_DEMO_MODE === 'true'
const storageKey = demoMode ? 'ohp_demo_host_preferences_v1' : 'ohp_host_preferences_v1'

function defaultPreferences() {
  return {
    sidebarCollapsed: false,
    favoriteIds: demoMode ? ['host-sg-app-01'] : [],
    groups: demoMode ? [
      { name: '生产', hostIds: ['host-sg-app-01', 'host-tokyo-db-01'] },
      { name: '边缘节点', hostIds: ['host-hk-edge-01'] },
    ] : [] as HostGroup[],
  }
}

function readIds(value: unknown): string[] {
  if (!Array.isArray(value)) return []
  return [...new Set(value.filter((id): id is string => typeof id === 'string' && !!id))]
}

function loadPreferences() {
  const groups: HostGroup[] = []
  try {
    const saved = (demoMode ? window.sessionStorage : window.localStorage).getItem(storageKey)
    if (!saved) return defaultPreferences()
    const data = JSON.parse(saved)
    if (Array.isArray(data?.groups)) {
      for (const group of data.groups) {
        const name = typeof group?.name === 'string' ? group.name.trim() : ''
        if (name && !groups.some((g) => g.name === name)) {
          groups.push({ name, hostIds: readIds(group.hostIds) })
        }
      }
    }
    return { sidebarCollapsed: data?.sidebarCollapsed === true, favoriteIds: readIds(data?.favoriteIds), groups }
  } catch {
    return defaultPreferences()
  }
}

const initial = loadPreferences()
const sidebarCollapsed = ref(initial.sidebarCollapsed)
const favoriteIds = ref(initial.favoriteIds)
const groups = ref(initial.groups)

// Never cache host records, search text or operational state in the navigation preferences.
watch([sidebarCollapsed, favoriteIds, groups], ([sidebarCollapsed, favoriteIds, groups]) => {
  try {
    const storage = demoMode ? window.sessionStorage : window.localStorage
    storage.setItem(storageKey, JSON.stringify({ sidebarCollapsed, favoriteIds, groups }))
  } catch {
    // Storage may be disabled. Keep the in-memory preferences for this session.
  }
})

function toggleFavorite(id: string) {
  favoriteIds.value = favoriteIds.value.includes(id)
    ? favoriteIds.value.filter((item) => item !== id)
    : [...favoriteIds.value, id]
}

// A host belongs to at most one group. Moving it doesn't affect its star.
function saveGroup(previousName: string, name: string, hostIds: string[]) {
  const next = { name: name.trim(), hostIds: readIds(hostIds) }
  if (!next.name || groups.value.some((g) => g.name === next.name && g.name !== previousName)) return false
  const updated = groups.value.map((group) => group.name === previousName ? next : {
    name: group.name,
    hostIds: group.hostIds.filter((id) => !next.hostIds.includes(id)),
  })
  if (!previousName) updated.push(next)
  groups.value = updated
  return true
}

function removeGroup(name: string) {
  groups.value = groups.value.filter((group) => group.name !== name)
}

function resetDemoPreferences() {
  if (!demoMode) return
  const defaults = defaultPreferences()
  sidebarCollapsed.value = defaults.sidebarCollapsed
  favoriteIds.value = defaults.favoriteIds
  groups.value = defaults.groups
}

export function useHostPreferences() {
  return { sidebarCollapsed, favoriteIds, groups, toggleFavorite, saveGroup, removeGroup, resetDemoPreferences }
}
