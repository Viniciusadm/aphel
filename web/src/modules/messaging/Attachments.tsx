import { FileText, Image, Mic, Video } from 'lucide-react'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { MESSAGING_KEY, attachmentUrl, type Attachment } from './api'
import { Spinner } from '@/components/ui/spinner'

const ICONS = { image: Image, sticker: Image, audio: Mic, voice: Mic, video: Video } as const

function isAudio(attachment: Attachment) {
  return attachment.kind === 'audio' || attachment.kind === 'voice' || Boolean(attachment.mime_type?.startsWith('audio/'))
}

function isImage(attachment: Attachment) {
  return attachment.kind === 'image' || attachment.kind === 'sticker' || Boolean(attachment.mime_type?.startsWith('image/'))
}

export function MessageAttachments({ attachments }: { attachments: Attachment[] }) {
  if (attachments.length === 0) return null
  return (
    <ul className="grid gap-2">
      {attachments.map((attachment) => (
        <li key={attachment.id}>
          <AttachmentView attachment={attachment} />
        </li>
      ))}
    </ul>
  )
}

function AttachmentView({ attachment }: { attachment: Attachment }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const Icon = ICONS[attachment.kind as keyof typeof ICONS] ?? FileText
  const url = attachmentUrl(attachment.id)
  const name = attachment.filename || t(`attachments.kind.${attachment.kind}`, { defaultValue: t('attachments.kind.document') })
  return (
    <div className="grid gap-1">
      {attachment.downloadable && isImage(attachment) ? (
        <a href={url} target="_blank" rel="noreferrer">
          <img src={url} alt={name} loading="lazy" className="max-h-64 rounded-md border object-contain" />
        </a>
      ) : attachment.downloadable && isAudio(attachment) ? (
        <audio controls preload="none" src={url} className="w-full max-w-xs" aria-label={name} />
      ) : (
        <span className="flex min-w-0 items-center gap-2 text-sm">
          {attachment.status === 'pending' ? (
            <Spinner className="size-4 shrink-0 text-muted-foreground" />
          ) : (
            <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          )}
          {attachment.downloadable ? (
            <a href={url} className="truncate text-primary underline-offset-4 hover:underline" download={name}>
              {name}
            </a>
          ) : (
            <span className="truncate">{name}</span>
          )}
          {!attachment.downloadable && (
            <span className="shrink-0 text-xs text-muted-foreground">{t(`attachments.status.${attachment.status}`)}</span>
          )}
        </span>
      )}
      {isAudio(attachment) && attachment.transcript_status === 'done' && attachment.transcript && (
        <blockquote className="border-l-2 pl-2 text-sm whitespace-pre-wrap">
          <span className="block text-xs text-muted-foreground">{t('attachments.transcript')}</span>
          {attachment.transcript}
        </blockquote>
      )}
      {isAudio(attachment) && attachment.transcript_status === 'failed' && (
        <span className="text-xs text-muted-foreground">{t('attachments.transcriptFailed')}</span>
      )}
    </div>
  )
}
