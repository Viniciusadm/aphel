import { FieldError as SharedFieldError } from '@/components/ui/field-error'
import { useQueryClient } from '@tanstack/react-query'
import { X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { notifyError, notifySuccess } from '@/components/feedback'
import { RecordFieldInput } from '@/components/fields'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { NativeSelect } from '@/components/ui/native-select'
import { entityLabel, getRecordResource, useEntities } from '@/sdk'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { MESSAGING_KEY, messagingApi, messagingKeys, type Conversation, type LinkedRecord } from './api'
import { errorText } from './errors'
import { linksWithPage } from './linked-records'
import { LinkedRecordLabel } from './shared'
import { Field } from '@/components/ui/field'
import { Spinner } from '@/components/ui/spinner'

interface LinkDialogProps {
  conversation: Conversation
  open: boolean
  onOpenChange: (open: boolean) => void
}

const MAX_LINKS = 20

export function LinkDialog({ conversation, open, onOpenChange }: LinkDialogProps) {
  const t = useModuleTranslation(MESSAGING_KEY)
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('links.title')}</DialogTitle>
          <DialogDescription>{t('links.description')}</DialogDescription>
        </DialogHeader>
        {open && <LinkForm conversation={conversation} onDone={() => onOpenChange(false)} />}
      </DialogContent>
    </Dialog>
  )
}

function sameLink(left: LinkedRecord, right: LinkedRecord) {
  return left.record_type === right.record_type && left.id === right.id
}

function LinkForm({ conversation, onDone }: { conversation: Conversation; onDone: () => void }) {
  const t = useModuleTranslation(MESSAGING_KEY)
  const { i18n } = useTranslation()
  const queryClient = useQueryClient()
  const entities = useEntities()
  const types = useMemo(
    () =>
      (entities.data ?? [])
        .filter((entity) => entity.access.read && getRecordResource(entity.record_type))
        .map((entity) => ({ recordType: entity.record_type, label: entityLabel(entity, i18n.language, entity.record_type) }))
        .sort((left, right) => left.label.localeCompare(right.label)),
    [entities.data, i18n.language],
  )
  const [links, setLinks] = useState<LinkedRecord[]>(conversation.links)
  const shown = linksWithPage(links)
  const [targetType, setTargetType] = useState('people.person')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const selectedType = types.some((type) => type.recordType === targetType) ? targetType : (types[0]?.recordType ?? '')

  const add = (id: string | null) => {
    if (!id || !selectedType) return
    const link: LinkedRecord = { record_type: selectedType, id, accessible: true }
    setLinks((current) => (current.some((item) => sameLink(item, link)) ? current : [...current, link]))
  }

  const save = async () => {
    setSaving(true)
    setError(null)
    try {
      await messagingApi.link(
        conversation.id,
        links.map((link) => ({ record_type: link.record_type, record_id: link.id })),
      )
      notifySuccess(t('links.saved'))
      await queryClient.invalidateQueries({ queryKey: messagingKeys.conversations() })
      onDone()
    } catch (caught) {
      const known = errorText(t, caught)
      setError(known)
      if (!known) notifyError(caught)
    } finally {
      setSaving(false)
    }
  }

  return (
    <form
      className="grid gap-4"
      onSubmit={(event) => {
        event.preventDefault()
        void save()
      }}
    >
      {shown.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('links.empty')}</p>
      ) : (
        <ul className="grid gap-1" aria-label={t('links.current')}>
          {shown.map((link) => (
            <li key={`${link.record_type}:${link.id}`} className="flex min-w-0 items-center gap-2 rounded-md border px-2 py-1 text-sm">
              <span className="min-w-0 flex-1 truncate">
                <LinkedRecordLabel record={link} />
              </span>
              <span className="shrink-0 text-xs text-muted-foreground">
                {types.find((type) => type.recordType === link.record_type)?.label ?? ''}
              </span>
              {link.accessible && (
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  aria-label={t('links.remove')}
                  onClick={() => setLinks((current) => current.filter((item) => !sameLink(item, link)))}
                >
                  <X aria-hidden="true" />
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      {links.length < MAX_LINKS && types.length > 0 && (
        <div className="grid gap-2 sm:grid-cols-[minmax(0,10rem)_minmax(0,1fr)]">
          <Field id={`link-type-${conversation.id}`} label={t('links.type')}>
            {(control) => (
              <NativeSelect {...control} value={selectedType} onValueChange={setTargetType}>
                {types.map((type) => (
                  <option key={type.recordType} value={type.recordType}>
                    {type.label}
                  </option>
                ))}
              </NativeSelect>
            )}
          </Field>
          <Field id={`link-record-${conversation.id}`} label={t('links.record')}>
            {(control) => (
              <RecordFieldInput {...control} key={selectedType} targetRecordType={selectedType} value={null} onChange={add} />
            )}
          </Field>
        </div>
      )}
      {error && <SharedFieldError>{error}</SharedFieldError>}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {t('actions.cancel')}
        </Button>
        <Button type="submit" disabled={saving}>
          {saving && <Spinner />}
          {t('actions.save')}
        </Button>
      </DialogFooter>
    </form>
  )
}
