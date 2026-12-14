import { Upload } from 'lucide-react'
import { useId, useState, type DragEvent, type ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { defaultUiLabels } from './default-labels'
import { useUiLabels } from './labels-context'
import { Spinner } from './spinner'

export interface FileDropRejection {
  file: File
  reason: 'too-large' | 'wrong-type'
  message: string
}

export interface FileDropProps {
  onFiles: (files: File[]) => void
  onReject?: (rejections: FileDropRejection[]) => void
  accept?: string
  multiple?: boolean
  maxSize?: number
  formatSize?: (bytes: number) => string
  disabled?: boolean
  busy?: boolean
  compact?: boolean
  hint?: ReactNode
  children?: ReactNode
  className?: string
  'aria-describedby'?: string
  'aria-label'?: string
}

function defaultFormatSize(bytes: number): string {
  if (bytes >= 1024 * 1024) return `${Math.round((bytes / (1024 * 1024)) * 10) / 10} MB`
  if (bytes >= 1024) return `${Math.round(bytes / 1024)} KB`
  return `${bytes} B`
}

function accepts(file: File, accept: string | undefined): boolean {
  if (!accept) return true
  const name = file.name.toLowerCase()
  const type = file.type.toLowerCase()
  return accept
    .split(',')
    .map((rule) => rule.trim().toLowerCase())
    .filter(Boolean)
    .some((rule) => {
      if (rule.startsWith('.')) return name.endsWith(rule)
      if (rule.endsWith('/*')) return type.startsWith(rule.slice(0, -1))
      return type === rule
    })
}

export function FileDrop({
  onFiles,
  onReject,
  accept,
  multiple = false,
  maxSize,
  formatSize = defaultFormatSize,
  disabled = false,
  busy = false,
  compact = false,
  hint,
  children,
  className,
  ...aria
}: FileDropProps) {
  const labels = useUiLabels()
  const fallback = defaultUiLabels()
  const inputId = useId()
  const [dragging, setDragging] = useState(false)
  const inactive = disabled || busy

  const receive = (list: FileList | null) => {
    if (!list || inactive) return
    const files = Array.from(list).slice(0, multiple ? undefined : 1)
    const accepted: File[] = []
    const rejections: FileDropRejection[] = []
    for (const file of files) {
      if (!accepts(file, accept)) {
        const message = (labels.fileDropWrongType ?? fallback.fileDropWrongType)?.(file.name) ?? file.name
        rejections.push({ file, reason: 'wrong-type', message })
      } else if (maxSize !== undefined && file.size > maxSize) {
        const message = (labels.fileDropTooLarge ?? fallback.fileDropTooLarge)?.(file.name, formatSize(maxSize)) ?? file.name
        rejections.push({ file, reason: 'too-large', message })
      } else {
        accepted.push(file)
      }
    }
    if (rejections.length > 0) onReject?.(rejections)
    if (accepted.length > 0) onFiles(accepted)
  }

  const onDrop = (event: DragEvent<HTMLDivElement>) => {
    event.preventDefault()
    setDragging(false)
    receive(event.dataTransfer.files)
  }

  return (
    <div
      data-slot="file-drop"
      data-dragging={dragging || undefined}
      data-disabled={inactive || undefined}
      onDragOver={(event) => {
        event.preventDefault()
        if (!inactive) setDragging(true)
      }}
      onDragLeave={() => setDragging(false)}
      onDrop={onDrop}
      className={cn(
        'flex items-center justify-center gap-3 rounded-lg border border-dashed border-input bg-background text-center text-sm text-muted-foreground transition-colors',
        compact ? 'px-3 py-2' : 'flex-col px-4 py-6',
        'data-[dragging]:border-primary data-[dragging]:bg-primary/5 data-[disabled]:opacity-60',
        className,
      )}
    >
      {busy ? <Spinner className="size-5" /> : <Upload aria-hidden className={cn('shrink-0', compact ? 'size-4' : 'size-6')} />}
      <div className="grid gap-1">
        <p>
          {children ?? labels.fileDropPrompt ?? fallback.fileDropPrompt}{' '}
          <label
            htmlFor={inputId}
            className={cn(
              'font-medium text-primary underline-offset-4',
              inactive ? 'cursor-not-allowed' : 'cursor-pointer hover:underline',
            )}
          >
            {labels.fileDropChoose ?? fallback.fileDropChoose}
          </label>
        </p>
        {hint && <p className="text-xs">{hint}</p>}
      </div>
      <input
        id={inputId}
        type="file"
        className="sr-only"
        accept={accept}
        multiple={multiple}
        disabled={inactive}
        aria-describedby={aria['aria-describedby']}
        aria-label={aria['aria-label']}
        onChange={(event) => {
          receive(event.target.files)
          event.target.value = ''
        }}
      />
    </div>
  )
}
