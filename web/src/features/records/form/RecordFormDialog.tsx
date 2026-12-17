import { FieldError as SharedFieldError } from '@/components/ui/field-error'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useCallback, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation, useNavigate } from 'react-router'
import { Maximize2 } from 'lucide-react'
import { api } from '@/api'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast-store'
import { recordsApi, recordsKeys, useFieldSchema, useIdempotencyKey } from '../api'
import type { RecordPayload, RecordValues } from '../fields'
import { getRecordResource, recordPath } from '../resources'
import type { RecordItem } from '../types'
import { RecordForm } from './RecordForm'
import { RecordedShapeSkeleton, readRecordedShape, UnsavedChangesDialog, useShapeRecorder } from '@/components/feedback'
import { quickCreateFields, type RecordFormLayout } from './lib/values'
import { savedLayout, useFormLayout } from './layout-api'
import { emitModuleEvent } from '@/kernel/modules/events'

export interface RecordFormDialogProps {
  recordType: string
  open: boolean
  onOpenChange: (open: boolean) => void
  layout?: RecordFormLayout
  defaultValues?: RecordValues
  presetValues?: RecordPayload
  record?: RecordItem
  title?: string
  description?: string
  header?: ReactNode
  movable?: boolean
  onCreated?: (record: RecordItem) => void
  onUpdated?: (record: RecordItem) => void
}

interface DialogBodyProps {
  full?: boolean
  onValuesChange?: (values: RecordValues) => void
  recordType: string
  layout?: RecordFormLayout
  defaultValues?: RecordValues
  presetValues?: RecordPayload
  record?: RecordItem
  onCreated?: (record: RecordItem) => void
  onUpdated?: (record: RecordItem) => void
  onDone: () => void
  onCancel: () => void
  onDirtyChange: (dirty: boolean) => void
}

export function RecordFormDialogBody({
  full = false,
  onValuesChange,
  recordType,
  layout,
  defaultValues,
  presetValues,
  record: editing,
  onCreated,
  onUpdated,
  onDone,
  onCancel,
  onDirtyChange,
}: DialogBodyProps) {
  const { t } = useTranslation('records-form')
  const resource = getRecordResource(recordType)
  const schema = useFieldSchema(recordType)
  const formLayout = useFormLayout(recordType, editing ? 'edit' : 'create', { enabled: Boolean(resource) })
  const queryClient = useQueryClient()
  const idempotencyKey = useIdempotencyKey()
  const shapeRoot = useRef<HTMLDivElement>(null)
  const shapeKey = `${recordType}.${editing ? 'edit' : full ? 'full' : 'quick'}`
  useShapeRecorder(schema.data && !formLayout.isLoading ? shapeKey : null, shapeRoot)
  const create = useMutation({
    mutationFn: ({ payload, idempotencyKey }: { payload: RecordPayload; idempotencyKey: string }) =>
      recordsApi.createRecord(recordPath(resource!), payload, idempotencyKey),
  })
  const update = useMutation({
    mutationFn: (payload: RecordPayload) =>
      api.patch<RecordItem>(recordPath(resource!, editing!.id), payload, {
        headers: typeof editing?.updated_at === 'string' ? { 'If-Match': editing.updated_at } : undefined,
      }),
  })

  if (!resource) return <SharedFieldError>{t('dialog.unavailable')}</SharedFieldError>
  if (schema.isPending || formLayout.isLoading) {
    const shape = readRecordedShape(shapeKey)
    if (shape) return <RecordedShapeSkeleton shape={shape} />
    return (
      <div className="grid gap-4" aria-busy="true">
        <Skeleton className="h-9 w-full" />
        <Skeleton className="h-9 w-full" />
      </div>
    )
  }
  if (schema.isError) {
    return (
      <div className="grid gap-3">
        <SharedFieldError>{t('dialog.loadError')}</SharedFieldError>
        <Button variant="outline" className="justify-self-start" onClick={() => void schema.refetch()}>
          {t('actions.retry')}
        </Button>
      </div>
    )
  }

  const custom = savedLayout(formLayout.data)

  if (editing) {
    return (
      <div ref={shapeRoot}>
        <RecordForm
        schema={schema.data}
        formLayout={custom}
        record={editing}
        mode="edit"
        columns={2}
        guardUnsavedChanges={false}
        onDirtyChange={onDirtyChange}
        onCancel={onCancel}
        onSubmit={async (payload) => {
          const updated = await update.mutateAsync(payload)
          queryClient.setQueryData(recordsKeys.detail(recordType, updated.id), updated)
          void queryClient.invalidateQueries({ queryKey: recordsKeys.list(recordType) })
          void queryClient.invalidateQueries({ queryKey: recordsKeys.lookup(recordType) })
          toast({ title: t('dialog.updated'), variant: 'success' })
          onUpdated?.(updated)
          onDone()
        }}
      />
      </div>
    )
  }

  return (
    <div ref={shapeRoot}>
    <RecordForm
      schema={schema.data}
      fields={custom || full ? undefined : quickCreateFields(schema.data, layout)}
      formLayout={custom}
      defaultValues={defaultValues}
      mode="create"
      columns={full ? 2 : 1}
      onValuesChange={onValuesChange}
      guardUnsavedChanges={false}
      onDirtyChange={onDirtyChange}
      onCancel={onCancel}
      onSubmit={async (payload) => {
        const body = { ...presetValues, ...payload }
        const record = await create.mutateAsync({ payload: body, idempotencyKey: idempotencyKey(body) })
        void queryClient.invalidateQueries({ queryKey: recordsKeys.list(recordType) })
        void queryClient.invalidateQueries({ queryKey: recordsKeys.lookup(recordType) })
        toast({ title: t('dialog.created'), variant: 'success' })
        for (const queryKey of resource.collectionQueryKeys ?? []) void queryClient.invalidateQueries({ queryKey })
        emitModuleEvent('record.created', { recordType, record })
        onCreated?.(record)
        onDone()
      }}
    />
    </div>
  )
}

export function RecordFormDialog({
  recordType,
  open,
  onOpenChange,
  layout,
  defaultValues,
  presetValues,
  record,
  title,
  description,
  header,
  movable,
  onCreated,
  onUpdated,
}: RecordFormDialogProps) {
  const { t } = useTranslation('records-form')
  const navigate = useNavigate()
  const location = useLocation()
  const draft = useRef<RecordValues>({})
  const captureValues = useCallback((values: RecordValues) => { draft.current = values }, [])
  const [dirty, setDirty] = useState(false)
  const [confirming, setConfirming] = useState(false)

  const close = () => {
    setDirty(false)
    setConfirming(false)
    onOpenChange(false)
  }
  const requestClose = () => (dirty ? setConfirming(true) : close())

  return (
    <>
      <Dialog movable={movable} open={open} onOpenChange={(next) => (next ? onOpenChange(true) : requestClose())}>
        <DialogContent size={record ? '2xl' : 'md'}>
          <DialogHeader>
            <DialogTitle>{title ?? t(record ? 'dialog.editTitle' : 'dialog.title')}</DialogTitle>
            <DialogDescription>{description ?? t(record ? 'dialog.editDescription' : 'dialog.description')}</DialogDescription>
          </DialogHeader>
          {!record && <Button variant="ghost" size="sm" className="w-fit" onClick={() => {
            const values = { ...defaultValues, ...draft.current }
            close()
            void navigate(`/records/${encodeURIComponent(recordType)}/new`, { state: { defaultValues: values, presetValues, returnTo: `${location.pathname}${location.search}` } })
          }}><Maximize2 aria-hidden />{t('dialog.fullForm')}</Button>}
          {header}
          {open && (
            <RecordFormDialogBody
              recordType={recordType}
              onValuesChange={captureValues}
              layout={layout}
              defaultValues={defaultValues}
              presetValues={presetValues}
              record={record}
              onCreated={onCreated}
              onUpdated={onUpdated}
              onDone={close}
              onCancel={requestClose}
              onDirtyChange={setDirty}
            />
          )}
        </DialogContent>
      </Dialog>
      <UnsavedChangesDialog open={confirming} onStay={() => setConfirming(false)} onLeave={close} />
    </>
  )
}
