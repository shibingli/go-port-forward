import { writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'

// Keep the embedded dist directory present before the first frontend build.
// 在首次前端构建前保持内嵌 dist 目录存在。
const root = fileURLToPath(new URL('..', import.meta.url))
writeFileSync(join(root, 'dist', '.gitkeep'), '', 'utf8')
