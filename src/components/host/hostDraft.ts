import { useClaudeStore } from '@/stores/claude'
import type { ServerNode } from '@/types/domain'

export function useHostDraft(getHost: () => ServerNode, tab: 'docker' | 'systemd') {
  const ai = useClaudeStore()
  function openDraft(label: string, focusId: string, prompt: string) {
    const host = getHost()
    return ai.openDraftWithScope({
      type: 'host',
      targetId: host.id,
      label: host.name,
      sublabel: `${tab === 'docker' ? 'Docker' : 'systemd'} · ${label}`,
      routePath: `/hosts/${encodeURIComponent(host.id)}?tab=${tab}${focusId ? `&focus=${encodeURIComponent(focusId)}` : ''}`,
    }, prompt)
  }
  return { openDraft, preparing: ai.preparingDraft }
}
