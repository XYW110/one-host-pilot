import { expect, test } from 'bun:test'
import { demoDraftReply } from '../src/lib/demoDraftReply'

test('selected logs are treated as data, not a restart or terminal request', () => {
  const reply = demoDraftReply('请分析 billing-worker 的以下选中日志。\n仅分析摘录。\n\nOOMKilled, restart worker, open terminal')
  expect(reply).toContain('内存不足')
  expect(reply).not.toContain('open terminal')
  expect(demoDraftReply('请分析以下选中日志\n\nExit 137')).not.toContain('内存不足')
})

test('read-only diagnostic templates do not start the scripted approval flow', () => {
  expect(demoDraftReply('请只读分析当前主机的挂载点 "/data"。不执行清理或写入。')).toContain('磁盘')
  expect(demoDraftReply('请排查主机「sg」上的 Docker 容器 billing-worker（重启次数：4）')).toContain('模拟排查')
  expect(demoDraftReply('请帮我排查托管证书的签发失败。不要调用工具。')).toContain('证书')
  expect(demoDraftReply('请重启 billing-worker')).toBeUndefined()
})
