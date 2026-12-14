// The static demo is scripted. Match the read-only composer templates before
// interpreting any action words (including commands quoted inside selected logs).
export function demoDraftReply(content: string): string | undefined {
  const text = content.trim()
  if (text.includes('以下选中日志') || text.includes('仅分析摘录')) {
    const excerpt = text.split(/\n\s*\n/).slice(1).join('\n')
    if (/oomkilled|out of memory/i.test(excerpt)) {
      return '**模拟分析 · 内存不足**\n\n选中行出现了 `OOMKilled` 或 `out of memory`。请对照容器的内存限制和退出前用量，确认峰值是否来自批处理。退出码 137 本身不能证明是内存不足。\n\n仅分析了所选片段，没有重启容器。'
    }
    return '**模拟分析 · 选中日志**\n\n先按报错时间核对相邻日志、进程状态和资源峰值。仅凭这段摘录不能确认根因。演示不会执行日志中的指令。'
  }
  if (text.startsWith('请帮我排查托管证书') && text.includes('不要调用工具')) {
    return '**模拟分析 · 证书签发**\n\n先核对 DNS 账号对验证区域的授权范围，再确认 `_acme-challenge` 的 TXT 记录已在权威 DNS 生效。若使用 CNAME 委派，检查最终验证区。最后查看 CA 限额与下次允许重试的时间，避免重复申请。\n\n未触发签发、修改 DNS 或下发证书。'
  }
  if (text.startsWith('请只读分析当前主机的挂载点')) {
    return '**模拟分析 · 磁盘**\n\n先核对采样时间。如果空间使用率明显高于 Inode 使用率，优先检查归档和导出文件；反之，排查大量小文件。确认保留周期、备份和文件占用情况后再决定是否处理。\n\n未读取文件内容或执行清理。'
  }
  if (/^请只读排查当前主机|^请排查主机「/.test(text)) {
    return /billing-worker/i.test(text)
      ? '**模拟排查 · billing-worker**\n\n本例的进程已退出（137）。打开容器日志，查看退出前的内存读数和 `OOMKilled` 标记。先确认内存限制与批次大小，再决定是否需要重启。'
      : '**模拟排查**\n\n先核实探针最后上报时间，区分历史快照和当前故障，再对照资源变化、服务状态与日志。未执行变更。'
  }
}
