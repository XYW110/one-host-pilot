import { expect, test } from 'bun:test'
import { keyMaterial, redactLogSelection } from '../src/components/host/hostLogExcerpt'

test('partial log selection cannot strip off the credential label', () => {
  const line = 'failed: token=secret-value'
  expect(redactLogSelection([line], line.indexOf('secret'), line.length)).toBe('[已脱敏]')
})

test('selection remains aligned across lines after masking sensitive text', () => {
  const lines = ['started 192.0.2.1', 'account=ops@example.org', 'booted ok']
  const len = lines.join('\n').length
  expect(redactLogSelection(lines, 0, len - 3)).toBe('started [已脱敏]\naccount=[已脱敏]\nbooted')
  expect(redactLogSelection(lines, len - 9, len)).toBe('booted ok')
})

test('mask addresses without losing the incident timestamp', () => {
  const line = '19:05:26 worker ip=2001:db8::1'
  expect(redactLogSelection([line], 0, line.length)).toBe('19:05:26 worker ip=[已脱敏]')
})

test('key material markers are excluded from the excerpt flow', () => {
  for (const input of ['-----BEGIN PRIVATE KEY-----', '/etc/app/.env', 'secret.pem', '/home/admin/.ssh/id_ed25519']) {
    expect(keyMaterial.test(input)).toBe(true)
  }
})
