import { addCollection } from '@iconify/vue/offline'
import generated from './generated.json'

// Register the generated local Lucide subset exactly once.
// 仅注册一次生成的本地 Lucide 子集。
addCollection(generated as Parameters<typeof addCollection>[0])