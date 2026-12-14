import { useEffect, useRef } from 'react'
import { RichEditorContent, RichEditorFrame, RichToolbar, useRichEditor } from '@/components/ui/rich-editor'
import { BLOCK_RICH_ACTIONS, BLOCK_RICH_FEATURES } from './richActions'
import { docToMarkdown, markdownToHtml } from './richtext'

export interface RichTextEditorProps {
  id?: string
  label: string
  value: string
  disabled?: boolean
  invalid?: boolean
  describedBy?: string
  onChange: (markdown: string) => void
}

export default function RichTextEditor({ id, label, value, disabled, invalid, describedBy, onChange }: RichTextEditorProps) {
  const emitted = useRef(value)
  const editor = useRichEditor({
    id,
    label,
    invalid,
    describedBy,
    features: BLOCK_RICH_FEATURES,
    content: markdownToHtml(value),
    editable: !disabled,
    onUpdate: ({ editor: current }) => {
      const markdown = current.isEmpty ? '' : docToMarkdown(current.getJSON())
      emitted.current = markdown
      onChange(markdown)
    },
  })

  useEffect(() => {
    if (!editor || value === emitted.current) return
    emitted.current = value
    editor.commands.setContent(markdownToHtml(value), { emitUpdate: false })
  }, [editor, value])

  return (
    <RichEditorFrame invalid={invalid}>
      <RichToolbar editor={editor} actions={BLOCK_RICH_ACTIONS} allowRelativeLinks disabled={disabled} />
      <RichEditorContent editor={editor} />
    </RichEditorFrame>
  )
}
