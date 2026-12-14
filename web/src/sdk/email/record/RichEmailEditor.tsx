import { useImperativeHandle, type Ref } from 'react'
import {
  RICH_CONTENT_CLASS,
  RichEditorContent,
  RichEditorFrame,
  RichToolbar,
  useRichEditor,
  type RichActionKey,
} from '@/components/ui/rich-editor'
import { cn } from '@/lib/utils'

export interface RichEmailEditorHandle {
  insertText: (text: string) => void
}

export interface RichEmailEditorProps {
  id: string
  label: string
  value: string
  placeholder?: string
  invalid?: boolean
  onChange: (html: string) => void
  onFocus?: () => void
  ref?: Ref<RichEmailEditorHandle>
}

const EMAIL_ACTIONS: RichActionKey[] = ['bold', 'italic', 'underline', 'strike', 'bulletList', 'orderedList', 'blockquote', 'undo', 'redo']

export default function RichEmailEditor({ id, label, value, placeholder, invalid, onChange, onFocus, ref }: RichEmailEditorProps) {
  const editor = useRichEditor({
    id,
    label,
    placeholder,
    invalid,
    features: { underline: true, strike: true },
    contentClassName: cn('min-h-56', RICH_CONTENT_CLASS),
    content: value,
    onUpdate: ({ editor: current }) => onChange(current.isEmpty ? '' : current.getHTML()),
    onFocus: () => onFocus?.(),
  })

  useImperativeHandle(
    ref,
    () => ({
      insertText: (text: string) => {
        editor?.chain().focus().insertContent(text).run()
      },
    }),
    [editor],
  )

  return (
    <RichEditorFrame invalid={invalid}>
      <RichToolbar editor={editor} actions={EMAIL_ACTIONS} />
      <RichEditorContent editor={editor} />
    </RichEditorFrame>
  )
}
