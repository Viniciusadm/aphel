import type { RichActionKey, RichFeatures } from '@/components/ui/rich-editor'

export const BLOCK_RICH_ACTIONS: RichActionKey[] = [
  'bold',
  'italic',
  'heading2',
  'heading3',
  'bulletList',
  'orderedList',
  'blockquote',
  'code',
  'undo',
  'redo',
]

export const BLOCK_RICH_FEATURES: RichFeatures = { headings: [1, 2, 3, 4, 5, 6], code: true }
