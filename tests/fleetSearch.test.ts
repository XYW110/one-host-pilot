import { expect, test } from 'bun:test'
import { matchEntries, searchEntries } from '../src/lib/fleetSearch'

const sources: Parameters<typeof searchEntries>[0] = {
  hosts: [
    { id: 'one', name: 'sg', hostname: 'worker', region: '新加坡', ip: '192.0.2.1' },
    { id: 'two', name: 'hk', hostname: 'edge', region: '香港', ip: '192.0.2.2' },
  ],
  services: [{ id: 'svc', name: 'Redis UI', instances: [] }],
  domains: [{ id: 'dns', domain: 'example.org', registrar: 'test' }],
  certificates: [{ id: 'tls', name: '站点证书', domains: ['*.example.org'] }],
  runtimes: [
    { kind: 'docker', id: 'ctr#1', hostId: 'one', name: 'redis' },
    { kind: 'systemd', id: 'redis.service', hostId: 'two', name: 'redis.service' },
    { kind: 'docker', id: 'deleted', hostId: 'unknown', name: 'redis' },
  ],
  groups: [{ name: '生产', hostIds: ['one'] }],
  enabled: () => true,
}
const search = (q: string) => matchEntries(searchEntries(sources), q)

test('exact names precede prefixes; host-qualified searches preserve the object ID', () => {
  expect(search(' REdIS ').map(r => r.label)).toEqual(['redis', 'Redis UI', 'redis.service'])
  expect(search('redis sg')[0]?.to).toEqual({ name: 'host-detail', params: { hostId: 'one' }, query: { tab: 'docker', focus: 'ctr#1' } })
  expect(search('hk Redis')[0]?.kind).toBe('systemd')
  expect(search('生产 redis').map(r => r.label)).toEqual(['redis'])
  expect(search('生产 主机').map(r => r.label)).toEqual(['sg'])
  expect(search('192.0.2.2 ssh')[0]?.kind).toBe('SSH')
  expect(search('[')).toHaveLength(0)
})

test('direct links distinguish domain and certificate results', () => {
  expect(search('example.org').map(r => r.to)).toEqual([
    { name: 'domains', query: { focus: 'dns' } },
    { name: 'certificates', query: { tab: 'managed', focus: 'tls' } },
  ])
  expect(search('Redis UI')[0]?.to).toEqual({ name: 'services', query: { focus: 'svc' } })
})

test('disabled plugins and missing hosts do not produce stale search links', () => {
  const entries = searchEntries({ ...sources, enabled: () => false })
  expect(entries.every(r => ['功能', '主机', '服务'].includes(r.kind))).toBe(true)
  expect(matchEntries(entries, 'example.org')).toEqual([])
  expect(matchEntries(entries, '')).not.toContainEqual(expect.objectContaining({ label: '自动证书' }))
})
