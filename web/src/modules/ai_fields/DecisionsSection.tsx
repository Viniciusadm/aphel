import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Check, Loader2, Sparkles, X } from 'lucide-react'
import { useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { ErrorState } from '@/components/ui/error-state'
import { Skeleton, SkeletonLine } from '@/components/ui/skeleton'
import { DecisionLineSkeleton } from './Skeletons'
import { notifyError, notifySuccess } from '@/components/feedback'
import type { RecordTabRenderProps } from '@/kernel/modules/define'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { recordsKeys, useAttachments } from '@/sdk'

const AI_FILE_TYPES = ['application/pdf', 'image/png', 'image/jpeg', 'image/webp', 'image/gif']
const MAX_FILES = 5
import { AI_FIELDS_KEY, aiFieldsApi, aiFieldsKeys, useRecordDecisions, type AiDecision } from './api'

export const STATUS_VARIANT: Record<string, 'secondary' | 'warning' | 'success' | 'outline'> = {
  applied: 'success',
  accepted: 'success',
  suggested: 'warning',
  corrected: 'secondary',
  dismissed: 'outline',
  not_found: 'outline',
}

export function DecisionLine({ decision, actions }: { decision: AiDecision; actions?: React.ReactNode }) {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  return (
    <div className="grid gap-1">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-sm font-medium">{decision.field_label}</span>
        <Badge variant={STATUS_VARIANT[decision.status] ?? 'secondary'}>{t(`status.${decision.status}`, { defaultValue: decision.status })}</Badge>
        <span className="text-xs text-muted-foreground">{t('section.confidence', { value: decision.confidence })}</span>
      </div>
      <p className="text-sm">{decision.value_label ?? <span className="text-muted-foreground">{t('section.noValue')}</span>}</p>
      {decision.rationale && <p className="text-xs text-muted-foreground">{decision.rationale}</p>}
      {actions}
    </div>
  )
}

export function useDecisionActions(recordType: string, recordId: string) {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const queryClient = useQueryClient()
  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: aiFieldsKeys.all })
    void queryClient.invalidateQueries({ queryKey: recordsKeys.all })
  }
  const accept = useMutation({
    mutationFn: (id: string) => aiFieldsApi.accept(id),
    onSuccess: () => {
      notifySuccess(t('section.accepted'))
      refresh()
    },
    onError: (error) => notifyError(error),
  })
  const dismiss = useMutation({
    mutationFn: (id: string) => aiFieldsApi.dismiss(id),
    onSuccess: () => {
      notifySuccess(t('section.dismissed'))
      refresh()
    },
    onError: (error) => notifyError(error),
  })
  const fill = useMutation({
    mutationFn: (fileIds: string[] = []) => aiFieldsApi.fill(recordType, recordId, fileIds),
    onSuccess: () => {
      notifySuccess(t('section.filled'))
      refresh()
    },
    onError: (error) => notifyError(error),
  })
  return { accept, dismiss, fill }
}

export function SuggestionActions({ decision, accept, dismiss }: { decision: AiDecision } & Pick<ReturnType<typeof useDecisionActions>, 'accept' | 'dismiss'>) {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const busy = accept.isPending || dismiss.isPending
  return (
    <div className="flex flex-wrap gap-2">
      {decision.value !== null && decision.value !== undefined && (
        <Button size="sm" disabled={busy} onClick={() => accept.mutate(decision.id)}>
          <Check aria-hidden="true" />
          {t('section.accept')}
        </Button>
      )}
      <Button size="sm" variant="outline" disabled={busy} onClick={() => dismiss.mutate(decision.id)}>
        <X aria-hidden="true" />
        {t('section.dismiss')}
      </Button>
    </div>
  )
}

export function DecisionsSection({ recordType, recordId, readOnly }: RecordTabRenderProps) {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const decisions = useRecordDecisions(recordType, recordId)
  const { accept, dismiss, fill } = useDecisionActions(recordType, recordId)
  const attachments = useAttachments({ recordType, recordId })
  const [choosing, setChoosing] = useState(false)
  const readable = (attachments.data?.data ?? []).filter((attachment) =>
    AI_FILE_TYPES.includes(attachment.file.mime_type.split(';')[0].trim().toLowerCase()),
  )
  if (decisions.isPending) {
    return (
      <section className="grid gap-3" aria-busy="true">
        <div className="flex items-center justify-between gap-2">
          <SkeletonLine line="h-5" className="h-3.5 w-28" />
          {!readOnly && <Skeleton className="h-(--control-height-sm) w-28" />}
        </div>
        <ul className="grid gap-2">
          <li className="rounded-md border bg-card px-3 py-2">
            <DecisionLineSkeleton actions={false} />
          </li>
        </ul>
        <SkeletonLine line="h-4" className="h-3 w-64 max-w-full" />
      </section>
    )
  }
  if (decisions.isError) return <ErrorState onRetry={() => void decisions.refetch()} />
  return (
    <section className="grid gap-3" aria-label={t('section.title')}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">{t('section.title')}</h3>
        {!readOnly && (
          <Button
            size="sm"
            variant="outline"
            disabled={fill.isPending}
            onClick={() => (readable.length > 0 ? setChoosing(true) : fill.mutate([]))}
          >
            {fill.isPending ? <Loader2 className="animate-spin" aria-hidden="true" /> : <Sparkles aria-hidden="true" />}
            {fill.isPending ? t('section.filling') : t('section.fill')}
          </Button>
        )}
      </div>
      <ul className="grid gap-2">
        {decisions.data.map((decision) => (
          <li key={decision.id} className="rounded-md border bg-card px-3 py-2">
            <DecisionLine
              decision={decision}
              actions={!readOnly && decision.status === 'suggested' ? <SuggestionActions decision={decision} accept={accept} dismiss={dismiss} /> : undefined}
            />
          </li>
        ))}
      </ul>
      <p className="text-xs text-muted-foreground">{t('section.help')}</p>
      {choosing && (
        <FillDialog
          files={readable.map((attachment) => ({ id: attachment.file.id, name: attachment.file.original_name }))}
          pending={fill.isPending}
          onClose={() => setChoosing(false)}
          onFill={(fileIds) => fill.mutate(fileIds, { onSuccess: () => setChoosing(false) })}
        />
      )}
    </section>
  )
}

function FillDialog({
  files,
  pending,
  onClose,
  onFill,
}: {
  files: { id: string; name: string }[]
  pending: boolean
  onClose: () => void
  onFill: (fileIds: string[]) => void
}) {
  const t = useModuleTranslation(AI_FIELDS_KEY)
  const [selected, setSelected] = useState<string[]>([])
  const toggle = (id: string, checked: boolean) =>
    setSelected((current) => (checked ? [...current, id] : current.filter((item) => item !== id)))
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogForm
          onSubmit={(event) => {
            event.preventDefault()
            onFill(selected)
          }}
          title={t('section.fillTitle')}
          description={t('section.fillDescription', { count: MAX_FILES })}
          cancelLabel={t('section.cancel')}
          submitLabel={pending ? t('section.filling') : t('section.fillSubmit')}
          onCancel={onClose}
          pending={pending}
          submitDisabled={pending}
        >
          <ul className="grid gap-2">
            {files.map((file) => {
              const checked = selected.includes(file.id)
              return (
                <li key={file.id}>
                  <label className="flex items-center gap-2 text-sm">
                    <Checkbox
                      checked={checked}
                      disabled={!checked && selected.length >= MAX_FILES}
                      onCheckedChange={(value) => toggle(file.id, value === true)}
                    />
                    <span className="truncate">{file.name}</span>
                  </label>
                </li>
              )
            })}
          </ul>
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}
