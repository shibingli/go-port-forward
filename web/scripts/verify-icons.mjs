import { readFileSync, readdirSync, statSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { join, extname } from 'node:path'

// Verify every referenced icon exists in the generated local subset.
// 校验每个被引用的图标都存在于本地生成子集中。
const root = fileURLToPath(new URL('..', import.meta.url))
const generatedPath = join(root, 'src', 'icons', 'generated.json')
let collection
try {
  collection = JSON.parse(readFileSync(generatedPath, 'utf8'))
} catch {
  console.error('[icons] generated.json is missing; run pnpm run icons:build')
  process.exit(1)
}
const available = new Set(Object.keys(collection.icons ?? {}))
const missing = new Set()

function walk(directory) {
  for (const entry of readdirSync(directory)) {
    const full = join(directory, entry)
    const info = statSync(full)
    if (info.isDirectory()) {
      walk(full)
      continue
    }
    if (!['.vue', '.ts', '.tsx'].includes(extname(full))) continue
    if (full.endsWith('generated.json')) continue
    const text = readFileSync(full, 'utf8')
    for (const match of text.matchAll(/lucide:([a-z0-9-]+)/g)) {
      if (!available.has(match[1])) missing.add(match[1])
    }
  }
}

walk(join(root, 'src'))
if (missing.size > 0) {
  console.error(`[icons] missing icons: ${[...missing].join(', ')}`)
  process.exit(1)
}
console.log(`[icons] verified ${available.size} local icons`)