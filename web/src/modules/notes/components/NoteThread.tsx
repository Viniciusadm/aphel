import { MessageSquareReply } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useNoteReplies, type Note, type NoteTarget, type NoteVisibility } from '../api'
import { NoteCard } from './NoteCard'
import { NoteEditor } from './NoteEditor'

export interface NoteThreadProps {
  note: Note
  target: NoteTarget
  canReply: boolean
  pending: boolean
  onReply: (note: Note, body: string) => Promise<void>
  onSave: (note: Note, body: string, visibility: NoteVisibility) => Promise<void>
  onTogglePin: (note: Note) => void
  onDelete: (note: Note) => Promise<void>
}

export function NoteThread({ note, target, canReply, pending, onReply, onSave, onTogglePin, onDelete }: NoteThreadProps) {
  const { t } = useTranslation('notes')
  const [open, setOpen] = useState(false)
  const [replying, setReplying] = useState(false)
  const replies = useNoteReplies(target, note.id, open)
  if (note.reply_count === 0 && !canReply) return null

  return (
    <div className="grid gap-2 border-l-2 pl-3">
      <div className="flex flex-wrap gap-2">
        {note.reply_count > 0 && (
          <Button size="sm" variant="ghost" onClick={() => setOpen((current) => !current)} aria-expanded={open}>
            {open ? t('thread.hide') : t('thread.show', { count: note.reply_count })}
          </Button>
        )}
        {canReply && !replying && (
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              setOpen(true)
              setReplying(true)
            }}
          >
            <MessageSquareReply aria-hidden="true" />
            {t('thread.reply')}
          </Button>
        )}
      </div>
      {open &&
        (replies.isPending ? (
          <Skeleton className="h-12 w-full" />
        ) : (
          <ul className="grid gap-2" aria-label={t('thread.label')}>
            {(replies.data?.data ?? []).map((reply) => (
              <NoteCard key={reply.id} note={reply} pending={pending} onSave={onSave} onTogglePin={onTogglePin} onDelete={onDelete} />
            ))}
          </ul>
        ))}
      {replying && (
        <NoteEditor
          submitLabel={t('thread.send')}
          allowVisibility={false}
          subject={{ recordType: target.recordType, recordId: target.recordId }}
          onCancel={() => setReplying(false)}
          onSubmit={async (value) => {
            await onReply(note, value.body)
            setReplying(false)
          }}
        />
      )}
    </div>
  )
}
