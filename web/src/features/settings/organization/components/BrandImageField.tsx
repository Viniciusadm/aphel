import { ImageUp, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState, type ChangeEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { FieldError } from '@/components/ui/field-error'
import { cn } from '@/lib/utils'
import {
  LOGO_MIME_TYPES,
  MAX_LOGO_BYTES,
  MIN_ICON_SIZE,
  brandImageUrl,
  readImageSize,
  uploadLogo,
  type BrandImageKind,
} from '../api'

interface BrandImageFieldProps {
  kind: BrandImageKind
  label: string
  hint: string
  fileId: string | null
  onChange: (fileId: string | null) => void
  onUploadingChange: (uploading: boolean) => void
  serverError?: string | null
  className?: string
  previewClassName?: string
  dark?: boolean
}

export function BrandImageField({
  kind,
  label,
  hint,
  fileId,
  onChange,
  onUploadingChange,
  serverError,
  className,
  previewClassName,
  dark = false,
}: BrandImageFieldProps) {
  const { t } = useTranslation('organization-settings')
  const input = useRef<HTMLInputElement>(null)
  const [preview, setPreview] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [uploading, setUploading] = useState(false)
  const id = `brand-image-${kind}`

  useEffect(
    () => () => {
      if (preview) URL.revokeObjectURL(preview)
    },
    [preview],
  )

  const select = async (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0]
    event.target.value = ''
    if (!file) return
    setError(null)
    if (!LOGO_MIME_TYPES.includes(file.type)) {
      setError(t('logo.invalidType'))
      return
    }
    if (file.size > MAX_LOGO_BYTES) {
      setError(t('logo.tooLarge'))
      return
    }
    if (kind === 'icon') {
      const size = await readImageSize(file)
      if (!size || size.width !== size.height || size.width < MIN_ICON_SIZE) {
        setError(t('brand.iconSize', { size: MIN_ICON_SIZE }))
        return
      }
    }
    setUploading(true)
    onUploadingChange(true)
    try {
      const uploaded = await uploadLogo(file)
      setPreview(URL.createObjectURL(file))
      onChange(uploaded)
    } catch {
      setError(t('logo.uploadFailed'))
    } finally {
      setUploading(false)
      onUploadingChange(false)
    }
  }

  const remove = () => {
    setError(null)
    setPreview(null)
    onChange(null)
  }

  const current = preview ?? (fileId ? brandImageUrl(kind, fileId) : null)
  const message = error ?? serverError ?? null

  return (
    <div className={cn('grid content-start gap-2', className)}>
      <span className="text-sm font-medium" id={`${id}-label`}>
        {label}
      </span>
      <div className="flex flex-wrap items-center gap-3">
        <div
          className={cn(
            'flex size-16 items-center justify-center overflow-hidden rounded-md border',
            dark ? 'bg-foreground' : 'bg-muted/40',
            previewClassName,
          )}
        >
          {current ? (
            <img src={current} alt="" className="size-full object-contain" />
          ) : (
            <ImageUp className={cn('size-6', dark ? 'text-background' : 'text-muted-foreground')} aria-hidden />
          )}
        </div>
        <input
          ref={input}
          id={id}
          type="file"
          accept={LOGO_MIME_TYPES.join(',')}
          className="sr-only"
          aria-labelledby={`${id}-label`}
          aria-describedby={`${id}-hint`}
          onChange={(event) => void select(event)}
        />
        <Button type="button" variant="outline" onClick={() => input.current?.click()}>
          {uploading ? t('logo.uploading') : current ? t('logo.replace') : t('logo.upload')}
        </Button>
        {current && (
          <Button type="button" variant="ghost" onClick={remove}>
            <Trash2 aria-hidden />
            {t('logo.remove')}
          </Button>
        )}
      </div>
      <p id={`${id}-hint`} className="text-xs text-muted-foreground">
        {hint}
      </p>
      {message && <FieldError>{message}</FieldError>}
    </div>
  )
}
