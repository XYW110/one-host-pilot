export const MAX_LOG_CHARS = 4000
export const MAX_LOG_LINES = 80

// Reject key material before filtering: a search or a partial selection could hide the markers.
export const keyMaterial = /-----\s*(?:BEGIN|END)\b|\b(?:ssh-(?:rsa|ed25519|dss)|ecdsa-sha2-\S+)\s+AAAA|\bid_(?:rsa|dsa|ed25519|ecdsa)\b|\.(?:env|pem|key|p12|pfx|ppk|jks)\b/im

// Match against the full source line, not just the highlighted text. Mask before slicing so
// selecting only the value in e.g. `password=...` cannot bypass the field-name check.
// Drop the remainder of an assignment/header to cover quoted values and cookie lists.
const secretField = /(?:authorization|cookie|token|password|passwd|passphrase|secret|api[-_ ]?key|access[-_ ]?key(?:[-_]?id)?|private[-_ ]?key|session(?:[-_]?id)?|credentials?|signature|\bsig|pwd|\bauth|\bkey|密码|密钥|令牌)["'\\]*(?:\s|[:=]).*/gi
const credential = /\b(?:bearer|basic)\s+\S+|\b(?:sk-|gh[pousr]_|github_pat_|AKIA|ASIA|xox[baprs]-|eyJ)[\w./+=-]{6,}|:\/\/[^/\s]*@|[\w+/=-]{32,}/gi
const address = /\b(?:\d{1,3}\.){3}\d{1,3}\b|(?:[a-f\d]{1,4}:){0,6}[a-f\d]{0,4}::(?:[a-f\d]{1,4}:){0,6}[a-f\d]{0,4}|(?:[a-f\d]{1,4}:){7}[a-f\d]{1,4}|[\w.+-]{1,128}@[\w.-]{1,255}\.[a-z]{2,}/gi
const mask = (value: string) => '█'.repeat(value.length)

export function redactLogSelection(lines: string[], start: number, end: number) {
  let offset = 0
  const result: string[] = []
  for (const line of lines) {
    if (offset >= end) break
    if (offset + line.length >= start) {
      const masked = line
        .replace(secretField, mask)
        .replace(credential, mask)
        .replace(address, mask)
        .slice(Math.max(0, start - offset), end - offset)
        .replace(/█+/g, '[已脱敏]')
      result.push(masked)
    }
    offset += line.length + 1
  }
  return result.join('\n').trim()
}
