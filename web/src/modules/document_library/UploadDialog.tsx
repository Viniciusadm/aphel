import { ChevronDown, ChevronRight } from 'lucide-react'
import { useId, useState } from 'react'
import { fieldViolations, isApiError } from '@/api'
import { notifyError, notifySuccess } from '@/components/feedback'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { DOCUMENT_LIBRARY_KEY, libraryApi, useInvalidateLibrary, type DocumentMetadata, type DocumentType } from './api'
import { MetadataFields } from './shared'

export function UploadDialog({
  recordType,
  recordId,
  types,
  onClose,
}: {
  recordType: string
  recordId: string
  types: DocumentType[]
  onClose: () => void
}) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const formId = useId()
  const invalidate = useInvalidateLibrary()
  const [file, setFile] = useState<File | null>(null)
  const [typeId, setTypeId] = useState('')
  const [showDetails, setShowDetails] = useState(false)
  const [metadata, setMetadata] = useState<DocumentMetadata>({})
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [saving, setSaving] = useState(false)

  const submit = async () => {
    if (!file) return setErrors({ file: t('upload.fileRequired') })
    setSaving(true)
    setErrors({})
    try {
      const result = await libraryApi.upload({ file, recordType, recordId, documentTypeId: typeId || undefined, metadata })
      await invalidate()
      if (result.outcome === 'pending') {
        notifySuccess(t('upload.pending'), { description: t(`reasons.${result.pending?.reason ?? 'unrecognized'}`) })
      } else {
        notifySuccess(t(result.outcome === 'stored' ? 'upload.stored' : 'upload.alreadyStored', { name: result.document?.name ?? '' }))
      }
      onClose()
    } catch (failure) {
      const violations = isApiError(failure) ? fieldViolations(failure.details) : []
      if (violations.length > 0) {
        setShowDetails(true)
        const known: Record<string, string> = { metadata: t('upload.missingInfo'), document_type_id: t('upload.typeNotAllowed') }
        setErrors(Object.fromEntries(violations.map((violation) => [violation.field, known[violation.field] ?? violation.message])))
      } else if (isApiError(failure) && failure.code === 'file_type_not_allowed') {
        setErrors({ file: t('upload.fileType') })
      } else notifyError(failure)
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t('upload.title')}</DialogTitle>
          <DialogDescription>{t('upload.description')}</DialogDescription>
        </DialogHeader>
        <form
          id={formId}
          className="grid gap-4"
          noValidate
          onSubmit={(event) => {
            event.preventDefault()
            void submit()
          }}
        >
          <Field label={t('upload.file')} error={errors.file}>
            {(control) => <Input {...control} type="file" autoFocus onChange={(event) => setFile(event.target.files?.[0] ?? null)} />}
          </Field>
          <Field label={t('upload.type')} error={errors.document_type_id}>
            {(control) => (
              <NativeSelect {...control} value={typeId} onValueChange={setTypeId}>
                <option value="">{t('upload.recognize')}</option>
                {types.map((kind) => (
                  <option key={kind.id} value={kind.id}>
                    {kind.name}
                  </option>
                ))}
              </NativeSelect>
            )}
          </Field>
          <div className="grid gap-3">
            <Button type="button" variant="ghost" size="sm" className="justify-self-start" aria-expanded={showDetails} onClick={() => setShowDetails((value) => !value)}>
              {showDetails ? <ChevronDown aria-hidden="true" /> : <ChevronRight aria-hidden="true" />}
              {t('upload.details')}
            </Button>
            {showDetails && <MetadataFields value={metadata} onChange={setMetadata} errors={errors} />}
          </div>
        </form>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" form={formId} disabled={saving}>
            {t('upload.submit')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
