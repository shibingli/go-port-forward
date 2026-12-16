import { createRequire } from 'node:module'
import { fileURLToPath } from 'node:url'
import { readFileSync, readdirSync, statSync, writeFileSync, mkdirSync } from 'node:fs'
import { join, extname } from 'node:path'

// Build a subset of the local Lucide collection for the icons referenced by the SPA.
// 为 SPA 引用的图标构建本地 Lucide 子集。
const require = createRequire(import.meta.url)
const lucide = require('@iconify-json/lucide/icons.json')
const root = fileURLToPath(new URL('..', import.meta.url))
const sourceRoot = join(root, 'src')
const used = new Set()

function walk(directory) {
  for (const entry of readdirSync(directory)) {
    const full = join(directory, entry)
    const info = statSync(full)
    if (info.isDirectory()) {
      walk(full)
      continue
    }
    if (!['.vue', '.ts', '.tsx'].includes(extname(full))) continue
    const text = readFileSync(full, 'utf8')
    for (const match of text.matchAll(/lucide:([a-z0-9-]+)/g)) {
      used.add(match[1])
    }
  }
}

walk(sourceRoot)
const icons = {}
for (const name of [...used].sort()) {
  const icon = lucide.icons[name]
  if (!icon) {
    console.error(`[icons] missing local Lucide icon: ${name}`)
    process.exitCode = 1
    continue
  }
  icons[name] = icon
}
const collection = {
  prefix: 'lucide',
  width: lucide.width ?? 24,
  height: lucide.height ?? 24,
  icons,
}
mkdirSync(join(sourceRoot, 'icons'), { recursive: true })
writeFileSync(join(sourceRoot, 'icons', 'generated.json'), JSON.stringify(collection, null, 2) + '\n', 'utf8')
console.log(`[icons] generated ${Object.keys(icons).length} local icons`)