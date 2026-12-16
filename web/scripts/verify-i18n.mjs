import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join, extname } from 'node:path'
import { fileURLToPath } from 'node:url'

// Verify static i18n keys exist in both locales.
// 校验静态 i18n 键在两种语言中都存在。
const root = fileURLToPath(new URL('..', import.meta.url))

function load(file) {
  const source = readFileSync(join(root, 'src', 'i18n', 'locales', file), 'utf8').replace(/^export default /, '')
  return eval(`(${source})`)
}

function flatten(value, prefix = '', out = {}) {
  for (const [key, entry] of Object.entries(value)) {
    const full = prefix ? `${prefix}.${key}` : key
    if (entry && typeof entry === 'object') flatten(entry, full, out)
    else out[full] = entry
  }
  return out
}

const zh = flatten(load('zh-CN.ts'))
const en = flatten(load('en-US.ts'))
const used = new Set()

function walk(directory) {
  for (const entry of readdirSync(directory)) {
    const full = join(directory, entry)
    if (statSync(full).isDirectory()) {
      walk(full)
      continue
    }
    if (!['.vue', '.ts'].includes(extname(full)) || full.includes('i18n')) continue
    const text = readFileSync(full, 'utf8')
    for (const match of text.matchAll(/\bt\(\s*['"]([a-zA-Z0-9_.-]+)['"]/g)) used.add(match[1])
  }
}

walk(join(root, 'src'))
const missingZh = [...used].filter((key) => !(key in zh))
const missingEn = [...used].filter((key) => !(key in en))
const onlyZh = Object.keys(zh).filter((key) => !(key in en))
const onlyEn = Object.keys(en).filter((key) => !(key in zh))
const problems = []
for (const key of missingZh) problems.push(`missing zh: ${key}`)
for (const key of missingEn) problems.push(`missing en: ${key}`)
for (const key of onlyZh) problems.push(`only zh: ${key}`)
for (const key of onlyEn) problems.push(`only en: ${key}`)
if (problems.length > 0) {
  console.error('[i18n] verification failed:')
  for (const problem of problems) console.error(`  - ${problem}`)
  process.exit(1)
}
console.log(`[i18n] verified ${used.size} used keys across ${Object.keys(zh).length} entries`)
