import { readFileSync, readdirSync, statSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { join, extname } from 'node:path'

// Scan the built SPA for runtime external dependencies and source maps.
// 扫描构建后的 SPA，拒绝运行时外部依赖与 source map。
const root = fileURLToPath(new URL('..', import.meta.url))
const dist = join(root, 'dist')
const textExtensions = new Set(['.html', '.js', '.mjs', '.css', '.json', '.svg', '.txt', '.webmanifest'])
// www.w3.org is an XML namespace, vuejs.org is a static documentation URL emitted by Vue
// and never fetched. | www.w3.org 是 XML 命名空间，vuejs.org 是 Vue 输出的静态文档链接，不会被请求。
const allowedHosts = new Set(['www.w3.org', 'vuejs.org', 'developer.mozilla.org', 'acme.example'])
const problems = []
let scanned = 0

function walk(directory) {
  for (const entry of readdirSync(directory)) {
    const full = join(directory, entry)
    const info = statSync(full)
    if (info.isDirectory()) {
      walk(full)
      continue
    }
    if (entry.endsWith('.map')) {
      problems.push(`source map present: ${full.slice(root.length)}`)
      continue
    }
    if (!textExtensions.has(extname(entry))) continue
    scanned++
    const text = readFileSync(full, 'utf8')
    if (/sourceMappingURL=/.test(text)) {
      problems.push(`sourceMappingURL found: ${full.slice(root.length)}`)
    }
    for (const match of text.matchAll(/https?:\/\/([a-z0-9.-]+)/gi)) {
      const host = match[1].toLowerCase()
      if (!allowedHosts.has(host)) {
        problems.push(`external URL ${match[0]} in ${full.slice(root.length)}`)
      }
    }
  }
}

try {
  walk(dist)
} catch {
  console.error('[offline] dist is missing; run pnpm run build first')
  process.exit(1)
}
if (problems.length > 0) {
  console.error('[offline] verification failed:')
  for (const problem of problems.slice(0, 50)) console.error(`  - ${problem}`)
  process.exit(1)
}
console.log(`[offline] verified ${scanned} text assets; no external URLs or source maps`)