import { Placeholder } from '@tiptap/extensions'
import {
  EditorContent,
  Editor,
  Node,
  NodeViewWrapper,
  ReactNodeViewRenderer,
  mergeAttributes,
  useEditor,
  useEditorState,
  type Extensions,
  type JSONContent,
  type NodeViewProps,
  type UseEditorOptions,
} from '@tiptap/react'
import StarterKit from '@tiptap/starter-kit'
import {
  Bold,
  Code,
  Heading2,
  Heading3,
  Italic,
  Link2,
  Link2Off,
  List,
  ListOrdered,
  Quote,
  Redo2,
  Strikethrough,
  Underline,
  Undo2,
  type LucideIcon,
} from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { Button } from './button'
import { defaultUiLabels } from './default-labels'
import { Input } from './input'
import { useUiLabels, type RichActionLabelKey } from './labels-context'

export type { Editor as RichEditor, JSONContent as RichDocument, NodeViewProps as RichNodeViewProps }
export { Node as RichNode, NodeViewWrapper as RichNodeView, ReactNodeViewRenderer as richNodeView, mergeAttributes as mergeRichAttributes }
export { EditorContent as RichEditorContent }

export type RichActionKey = RichActionLabelKey

interface RichAction {
  icon: LucideIcon
  active?: (editor: Editor) => boolean
  disabled?: (editor: Editor) => boolean
  run: (editor: Editor) => void
}

const RICH_ACTIONS: Record<RichActionKey, RichAction> = {
  bold: { icon: Bold, active: (editor) => editor.isActive('bold'), run: (editor) => editor.chain().focus().toggleBold().run() },
  italic: { icon: Italic, active: (editor) => editor.isActive('italic'), run: (editor) => editor.chain().focus().toggleItalic().run() },
  underline: { icon: Underline, active: (editor) => editor.isActive('underline'), run: (editor) => editor.chain().focus().toggleUnderline().run() },
  strike: { icon: Strikethrough, active: (editor) => editor.isActive('strike'), run: (editor) => editor.chain().focus().toggleStrike().run() },
  heading2: { icon: Heading2, active: (editor) => editor.isActive('heading', { level: 2 }), run: (editor) => editor.chain().focus().toggleHeading({ level: 2 }).run() },
  heading3: { icon: Heading3, active: (editor) => editor.isActive('heading', { level: 3 }), run: (editor) => editor.chain().focus().toggleHeading({ level: 3 }).run() },
  bulletList: { icon: List, active: (editor) => editor.isActive('bulletList'), run: (editor) => editor.chain().focus().toggleBulletList().run() },
  orderedList: { icon: ListOrdered, active: (editor) => editor.isActive('orderedList'), run: (editor) => editor.chain().focus().toggleOrderedList().run() },
  blockquote: { icon: Quote, active: (editor) => editor.isActive('blockquote'), run: (editor) => editor.chain().focus().toggleBlockquote().run() },
  code: { icon: Code, active: (editor) => editor.isActive('code'), run: (editor) => editor.chain().focus().toggleCode().run() },
  undo: { icon: Undo2, disabled: (editor) => !editor.can().undo(), run: (editor) => editor.chain().focus().undo().run() },
  redo: { icon: Redo2, disabled: (editor) => !editor.can().redo(), run: (editor) => editor.chain().focus().redo().run() },
}

export interface RichFeatures {
  headings?: (1 | 2 | 3 | 4 | 5 | 6)[]
  underline?: boolean
  strike?: boolean
  code?: boolean
  codeBlock?: boolean
  horizontalRule?: boolean
}

export function richExtensions(features: RichFeatures = {}, placeholder?: string, extra: Extensions = []): Extensions {
  const { headings = [], underline = false, strike = false, code = false, codeBlock = false, horizontalRule = false } = features
  return [
    StarterKit.configure({
      heading: headings.length > 0 ? { levels: headings } : false,
      underline: underline ? undefined : false,
      strike: strike ? undefined : false,
      code: code ? undefined : false,
      codeBlock: codeBlock ? undefined : false,
      horizontalRule: horizontalRule ? undefined : false,
      link: { openOnClick: false, autolink: true, defaultProtocol: 'https' },
    }),
    ...(placeholder ? [Placeholder.configure({ placeholder })] : []),
    ...extra,
  ]
}

export function parseRichHtml(html: string, features: RichFeatures = {}, extra: Extensions = []): JSONContent {
  const editor = new Editor({ extensions: richExtensions(features, undefined, extra), content: html })
  const document = editor.getJSON()
  editor.destroy()
  return document
}

export const RICH_CONTENT_CLASS =
  'px-3 py-2 text-sm outline-none [&_.is-editor-empty:first-child]:before:pointer-events-none [&_.is-editor-empty:first-child]:before:float-left [&_.is-editor-empty:first-child]:before:h-0 [&_.is-editor-empty:first-child]:before:text-muted-foreground [&_.is-editor-empty:first-child]:before:content-[attr(data-placeholder)] [&_a]:text-primary [&_a]:underline [&_blockquote]:border-l-2 [&_blockquote]:pl-3 [&_blockquote]:text-muted-foreground [&_code]:rounded [&_code]:bg-muted [&_code]:px-1 [&_h2]:mt-3 [&_h2]:text-lg [&_h2]:font-semibold [&_h3]:mt-2 [&_h3]:font-semibold [&_ol]:list-decimal [&_ol]:pl-6 [&_p]:my-1 [&_ul]:list-disc [&_ul]:pl-6'

export interface UseRichEditorOptions extends Omit<UseEditorOptions, 'extensions'> {
  label: string
  id?: string
  placeholder?: string
  invalid?: boolean
  describedBy?: string
  features?: RichFeatures
  extensions?: Extensions
  contentClassName?: string
}

export function useRichEditor({
  label,
  id,
  placeholder,
  invalid,
  describedBy,
  features,
  extensions,
  contentClassName,
  editorProps,
  ...options
}: UseRichEditorOptions, deps?: unknown[]) {
  return useEditor(
    {
      ...options,
      extensions: richExtensions(features, placeholder, extensions),
      editorProps: {
        ...editorProps,
        attributes: {
          ...(id ? { id } : {}),
          role: 'textbox',
          'aria-multiline': 'true',
          'aria-label': label,
          ...(placeholder ? { 'aria-placeholder': placeholder } : {}),
          ...(describedBy ? { 'aria-describedby': describedBy } : {}),
          ...(invalid ? { 'aria-invalid': 'true' } : {}),
          class: contentClassName ?? cn('min-h-40', RICH_CONTENT_CLASS),
        },
      },
    },
    deps,
  )
}

export function RichEditorFrame({ invalid, className, children }: { invalid?: boolean; className?: string; children: ReactNode }) {
  return (
    <div
      className={cn(
        'relative rounded-md border border-input bg-background shadow-xs focus-within:ring-2 focus-within:ring-ring',
        invalid && 'border-destructive',
        className,
      )}
    >
      {children}
    </div>
  )
}

const SAFE_LINK = /^(https?:|mailto:|tel:)/i

export function normalizeRichLink(raw: string, allowRelative = false): string | null {
  const value = raw.trim()
  if (!value) return null
  if (SAFE_LINK.test(value) || (allowRelative && value.startsWith('/'))) return value
  if (/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value)) return `mailto:${value}`
  return `https://${value}`
}

export interface RichToolbarProps {
  editor: Editor | null
  actions: RichActionKey[]
  links?: boolean
  allowRelativeLinks?: boolean
  disabled?: boolean
  children?: ReactNode
}

export function RichToolbar({ editor, actions, links = true, allowRelativeLinks = false, disabled, children }: RichToolbarProps) {
  const labels = useUiLabels()
  const fallback = defaultUiLabels()
  const text = <K extends keyof typeof fallback>(key: K) => (labels[key] ?? fallback[key]) as NonNullable<(typeof fallback)[K]>
  const actionLabel = text('richAction')
  const [linkDraft, setLinkDraft] = useState<string | null>(null)
  const state = useEditorState({
    editor,
    selector: ({ editor: current }) =>
      current
        ? {
            active: Object.fromEntries(actions.map((key) => [key, RICH_ACTIONS[key].active?.(current) ?? false])),
            disabled: Object.fromEntries(actions.map((key) => [key, RICH_ACTIONS[key].disabled?.(current) ?? false])),
            link: current.isActive('link'),
          }
        : null,
  })

  const applyLink = () => {
    if (!editor || linkDraft === null) return
    const href = normalizeRichLink(linkDraft, allowRelativeLinks)
    const chain = editor.chain().focus().extendMarkRange('link')
    if (href) chain.setLink({ href }).run()
    else chain.unsetLink().run()
    setLinkDraft(null)
  }

  return (
    <>
      <div role="toolbar" aria-label={text('richToolbar')} className="flex flex-wrap items-center gap-0.5 border-b p-1">
        {actions.map((key) => {
          const action = RICH_ACTIONS[key]
          const Icon = action.icon
          const pressed = state?.active[key] ?? false
          return (
            <Button
              key={key}
              type="button"
              variant="ghost"
              size="icon"
              className={cn('size-7', pressed && 'bg-accent text-accent-foreground')}
              aria-label={actionLabel(key)}
              title={actionLabel(key)}
              aria-pressed={action.active ? pressed : undefined}
              disabled={disabled || !editor || (state?.disabled[key] ?? false)}
              onClick={() => editor && action.run(editor)}
            >
              <Icon aria-hidden="true" />
            </Button>
          )
        })}
        {links && (
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className={cn('size-7', state?.link && 'bg-accent text-accent-foreground')}
            aria-label={text('richLink')}
            title={text('richLink')}
            aria-pressed={state?.link ?? false}
            disabled={disabled || !editor}
            onClick={() => editor && setLinkDraft(String(editor.getAttributes('link').href ?? ''))}
          >
            <Link2 aria-hidden="true" />
          </Button>
        )}
        {links && state?.link && (
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-7"
            aria-label={text('richUnlink')}
            title={text('richUnlink')}
            disabled={disabled}
            onClick={() => editor?.chain().focus().extendMarkRange('link').unsetLink().run()}
          >
            <Link2Off aria-hidden="true" />
          </Button>
        )}
        {children}
      </div>
      {linkDraft !== null && (
        <div className="flex flex-wrap items-center gap-2 border-b p-2">
          <Input
            autoFocus
            type="url"
            inputMode="url"
            aria-label={text('richLinkUrl')}
            placeholder="https://"
            value={linkDraft}
            className="h-8 min-w-0 flex-1"
            onChange={(event) => setLinkDraft(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Enter') {
                event.preventDefault()
                applyLink()
              } else if (event.key === 'Escape') {
                event.preventDefault()
                event.stopPropagation()
                setLinkDraft(null)
                editor?.commands.focus()
              }
            }}
          />
          <Button type="button" size="sm" onClick={applyLink}>
            {text('richApply')}
          </Button>
          <Button type="button" size="sm" variant="ghost" onClick={() => setLinkDraft(null)}>
            {text('richCancel')}
          </Button>
        </div>
      )}
    </>
  )
}
