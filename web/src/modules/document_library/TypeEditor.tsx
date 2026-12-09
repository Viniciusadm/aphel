import { FlaskConical, Plus, X } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { useId, useState } from 'react'
import { api, fieldViolations, isApiError } from '@/api'
import { notifyError, notifySuccess } from '@/components/feedback'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field } from '@/components/ui/field'
import { FieldError } from '@/components/ui/field-error'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'
import { ToggleField } from '@/components/ui/toggle-field'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { PRIMARY_TYPE_TRAIT, formatDate, useEntities, useFieldSchema, useRecordFormatting, useRecordTypeName } from '@/sdk'
import {
  DOCUMENT_LIBRARY_KEY,
  libraryApi,
  useInvalidateLibrary,
  type DocumentExtraction,
  type DocumentRule,
  type DocumentType,
  type DocumentTypeRequest,
  type TestResult,
} from './api'
import { PortalRoles } from './PortalRoles'
import { monthLabel } from './format'

const EXTRACTIONS = ['expires', 'issued', 'period', 'year', 'identifier'] as const
type ExtractionKey = (typeof EXTRACTIONS)[number]

function emptyType(position: number): DocumentTypeRequest {
  return {
    key: '',
    name: '',
    group_name: '',
    record_types: ['organizations.organization'],
    name_pattern: '',
    validity: 'none',
    validity_days: null,
    versioning: 'replace',
    owner_by_root: false,
    rules: [],
    extraction: {},
    position,
    is_active: true,
    is_expected: false,
    warn_days: 30,
    portal_roles: [],
    request_assignee_field: null,
    request_service: null,
    tracking_field: null,
  }
}

function toRequest(kind: DocumentType): DocumentTypeRequest {
  const { id: _id, ...request } = kind
  return request
}

function slug(value: string): string {
  return value
    .normalize('NFKD')
    .replace(/[̀-ͯ]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '')
    .slice(0, 64)
}

function TestPanel({ draft }: { draft: DocumentTypeRequest }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const formatting = useRecordFormatting()
  const [result, setResult] = useState<TestResult | null>(null)
  const [busy, setBusy] = useState(false)
  const run = async (file: File | undefined) => {
    if (!file) return
    setBusy(true)
    try {
      setResult(await libraryApi.testType(file, draft))
    } catch (failure) {
      notifyError(failure)
    } finally {
      setBusy(false)
    }
  }
  const detected = (result?.detected ?? {}) as Record<string, string | number | null>
  const date = (key: string) => (typeof detected[key] === 'string' ? formatDate(detected[key], formatting) : '')
  return (
    <section className="grid gap-2 rounded-md bg-muted/40 p-3">
      <h3 className="flex items-center gap-2 text-sm font-medium">
        <FlaskConical className="size-4" aria-hidden="true" />
        {t('editor.test.title')}
      </h3>
      <Field label={t('editor.test.file')} description={t('editor.test.help')}>
        {(control) => <Input {...control} type="file" accept="application/pdf,.pdf" disabled={busy} onChange={(event) => void run(event.target.files?.[0])} />}
      </Field>
      {result && (
        <dl className="grid gap-1 text-sm sm:grid-cols-[auto_1fr] sm:gap-x-4">
          <dt className="text-muted-foreground">{t('editor.test.rules')}</dt>
          <dd>{result.rules_match === null || result.rules_match === undefined ? t('editor.test.noText') : result.rules_match ? t('editor.test.match') : t('editor.test.noMatch')}</dd>
          <dt className="text-muted-foreground">{t('editor.test.owner')}</dt>
          <dd>{result.owner?.title ?? (result.identifiers.length > 0 ? t('editor.test.ownerMissing', { identifiers: result.identifiers.join(', ') }) : t('editor.test.none'))}</dd>
          <dt className="text-muted-foreground">{t('metadata.issued')}</dt>
          <dd>{date('issued_on') || t('editor.test.none')}</dd>
          <dt className="text-muted-foreground">{t('metadata.expires')}</dt>
          <dd>{date('expires_on') || t('editor.test.none')}</dd>
          <dt className="text-muted-foreground">{t('metadata.period')}</dt>
          <dd>{monthLabel(typeof detected.period === 'string' ? detected.period : null) || t('editor.test.none')}</dd>
          <dt className="text-muted-foreground">{t('metadata.identifier')}</dt>
          <dd>{detected.identifier ?? detected.year ?? t('editor.test.none')}</dd>
          <dt className="text-muted-foreground">{t('editor.test.fileName')}</dt>
          <dd>{result.file_name ?? t('editor.test.incomplete')}</dd>
        </dl>
      )}
      {result?.text_excerpt && (
        <details>
          <summary className="cursor-pointer text-sm text-muted-foreground">{t('editor.test.text')}</summary>
          <pre className="mt-1 max-h-48 overflow-auto rounded border bg-background p-2 text-xs whitespace-pre-wrap">{result.text_excerpt}</pre>
        </details>
      )}
    </section>
  )
}

function TrackingField({ draft, error, onChange }: { draft: DocumentTypeRequest; error?: string; onChange: (patch: Partial<DocumentTypeRequest>) => void }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const schema = useFieldSchema(draft.record_types[0] ?? '')
  const fields = (schema.data?.fields ?? []).filter((field) => field.field_type === 'multi_select' || field.field_type === 'checkbox')
  const current = draft.tracking_field ?? ''
  return (
    <Field label={t('editor.tracking')} description={t('editor.trackingHelp')} error={error}>
      {(control) => (
        <NativeSelect {...control} value={current} onValueChange={(value) => onChange({ tracking_field: value || null })}>
          <option value="">{t('editor.trackingAll')}</option>
          {fields.map((field) => (
            <option key={field.key} value={field.key}>{field.label}</option>
          ))}
          {current && !fields.some((field) => field.key === current) && <option value={current}>{current}</option>}
        </NativeSelect>
      )}
    </Field>
  )
}

function RequestRouting({ draft, errors, onChange }: { draft: DocumentTypeRequest; errors: Record<string, string>; onChange: (patch: Partial<DocumentTypeRequest>) => void }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const schema = useFieldSchema(draft.record_types[0] ?? '')
  const services = useQuery({
    queryKey: ['document-library', 'request-services'],
    queryFn: () => api.get<{ data: { id: string; name: string }[] }>('/v1/entities/service_catalog.service/records', { query: { per_page: 100 } }),
    retry: false,
  })
  const userFields = (schema.data?.fields ?? []).filter((field) => field.field_type === 'user' && field.key !== 'owner_id')
  const assignee = draft.request_assignee_field ?? ''
  const service = draft.request_service ?? ''
  const names = (services.data?.data ?? []).map((item) => item.name)
  return (
    <fieldset className="grid gap-3">
      <legend className="mb-1 text-sm font-medium">{t('editor.requests')}</legend>
      <p className="text-sm text-muted-foreground">{t('editor.requestsHelp')}</p>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t('editor.requestAssignee')} error={errors.request_assignee_field}>
          {(control) => (
            <NativeSelect {...control} value={assignee} onValueChange={(value) => onChange({ request_assignee_field: value || null })}>
              <option value="">{t('editor.requestOwner')}</option>
              {userFields.map((field) => (
                <option key={field.key} value={field.key}>{field.label}</option>
              ))}
              {assignee && !userFields.some((field) => field.key === assignee) && <option value={assignee}>{assignee}</option>}
            </NativeSelect>
          )}
        </Field>
        <Field label={t('editor.requestService')} error={errors.request_service}>
          {(control) => (
            <NativeSelect {...control} value={service} onValueChange={(value) => onChange({ request_service: value || null })}>
              <option value="">{t('editor.requestNoService')}</option>
              {names.map((name) => (
                <option key={name} value={name}>{name}</option>
              ))}
              {service && !names.includes(service) && <option value={service}>{service}</option>}
            </NativeSelect>
          )}
        </Field>
      </div>
    </fieldset>
  )
}

export function TypeEditor({ kind, position, onClose }: { kind: DocumentType | null; position: number; onClose: () => void }) {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const formId = useId()
  const entities = useEntities()
  const typeName = useRecordTypeName()
  const invalidate = useInvalidateLibrary()
  const [draft, setDraft] = useState<DocumentTypeRequest>(() => (kind ? toRequest(kind) : emptyType(position)))
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [saving, setSaving] = useState(false)
  const [keyTouched, setKeyTouched] = useState(Boolean(kind))
  const set = (patch: Partial<DocumentTypeRequest>) => setDraft((current) => ({ ...current, ...patch }))
  const rules = draft.rules ?? []
  const extraction = (draft.extraction ?? {}) as DocumentExtraction
  const setRule = (index: number, patch: Partial<DocumentRule>) =>
    set({ rules: rules.map((rule, position) => (position === index ? { ...rule, ...patch } : rule)) })
  const setPatterns = (key: ExtractionKey, text: string) =>
    set({ extraction: { ...extraction, [key]: text.split('\n').map((line) => line.trim()).filter(Boolean) } })
  const ownerTypes = (entities.data ?? []).filter((entity) => entity.traits[PRIMARY_TYPE_TRAIT] !== undefined && !entity.record_type.startsWith(`${DOCUMENT_LIBRARY_KEY}.`))

  const save = async () => {
    const missing: Record<string, string> = {}
    if (!draft.name.trim()) missing.name = t('editor.required')
    if (!draft.group_name.trim()) missing.group_name = t('editor.required')
    if (!draft.name_pattern.trim()) missing.name_pattern = t('editor.required')
    if (!draft.key.trim()) missing.key = t('editor.required')
    if (draft.record_types.length === 0) missing.record_types = t('editor.recordTypesRequired')
    if (draft.validity === 'fixed_days' && !draft.validity_days) missing.validity_days = t('editor.daysRequired')
    setErrors(missing)
    if (Object.keys(missing).length > 0) return
    setSaving(true)
    try {
      if (kind) await libraryApi.updateType(kind.id, draft)
      else await libraryApi.createType(draft)
      await invalidate()
      notifySuccess(t('editor.saved', { name: draft.name }))
      onClose()
    } catch (failure) {
      const violations = isApiError(failure) ? fieldViolations(failure.details) : []
      if (violations.length > 0) setErrors(Object.fromEntries(violations.map((violation) => [violation.field, violation.message])))
      else if (isApiError(failure) && failure.code === 'document_type_key_taken') setErrors({ key: t('editor.keyTaken') })
      else notifyError(failure)
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[92dvh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{kind ? t('editor.editTitle', { name: kind.name }) : t('editor.newTitle')}</DialogTitle>
          <DialogDescription>{t('editor.description')}</DialogDescription>
        </DialogHeader>
        <form
          id={formId}
          className="grid gap-5"
          noValidate
          onSubmit={(event) => {
            event.preventDefault()
            void save()
          }}
        >
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label={t('editor.name')} error={errors.name}>
              {(control) => (
                <Input
                  {...control}
                  autoFocus
                  maxLength={150}
                  value={draft.name}
                  placeholder={t('editor.namePlaceholder')}
                  onChange={(event) => set({ name: event.target.value, ...(keyTouched ? {} : { key: slug(event.target.value) }) })}
                />
              )}
            </Field>
            <Field label={t('editor.group')} error={errors.group_name}>
              {(control) => <Input {...control} maxLength={100} value={draft.group_name} placeholder={t('editor.groupPlaceholder')} onChange={(event) => set({ group_name: event.target.value })} />}
            </Field>
            <Field label={t('editor.key')} description={t('editor.keyHelp')} error={errors.key}>
              {(control) => (
                <Input
                  {...control}
                  maxLength={64}
                  spellCheck={false}
                  value={draft.key}
                  onChange={(event) => {
                    setKeyTouched(true)
                    set({ key: event.target.value.toLowerCase() })
                  }}
                />
              )}
            </Field>
            <Field label={t('editor.pattern')} description={t('editor.patternHelp')} error={errors.name_pattern}>
              {(control) => <Input {...control} maxLength={200} spellCheck={false} value={draft.name_pattern} placeholder="Cert_CND_{DDMMAA}.pdf" onChange={(event) => set({ name_pattern: event.target.value })} />}
            </Field>
          </div>
          <fieldset className="grid gap-2">
            <legend className="mb-1 text-sm font-medium">{t('editor.recordTypes')}</legend>
            <div className="flex flex-wrap gap-4">
              {ownerTypes.map((entity) => (
                <label key={entity.record_type} className="flex items-center gap-2 text-sm">
                  <Checkbox
                    checked={draft.record_types.includes(entity.record_type)}
                    onCheckedChange={(checked) =>
                      set({ record_types: checked === true ? [...draft.record_types, entity.record_type] : draft.record_types.filter((value) => value !== entity.record_type) })
                    }
                  />
                  {typeName(entity.record_type)}
                </label>
              ))}
            </div>
            {errors.record_types && <FieldError>{errors.record_types}</FieldError>}
          </fieldset>
          <div className="grid gap-3 sm:grid-cols-3">
            <Field label={t('editor.validity')}>
              {(control) => (
                <NativeSelect {...control} value={draft.validity} onValueChange={(validity) => set({ validity })}>
                  {['none', 'fixed_days', 'from_document'].map((value) => (
                    <option key={value} value={value}>
                      {t(`validity.${value}`)}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
            {draft.validity !== 'none' && (
              <Field label={t('editor.days')} description={draft.validity === 'from_document' ? t('editor.daysFallback') : undefined} error={errors.validity_days}>
                {(control) => (
                  <Input
                    {...control}
                    type="number"
                    min={1}
                    max={3650}
                    value={draft.validity_days ?? ''}
                    onChange={(event) => set({ validity_days: event.target.value ? Number(event.target.value) : null })}
                  />
                )}
              </Field>
            )}
            <Field label={t('editor.versioning')}>
              {(control) => (
                <NativeSelect {...control} value={draft.versioning} onValueChange={(versioning) => set({ versioning })}>
                  {['replace', 'sequence', 'period'].map((value) => (
                    <option key={value} value={value}>
                      {t(`versioning.${value}`)}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
          </div>
          <div className="grid gap-2 sm:grid-cols-2">
            <ToggleField type="switch" label={t('editor.byRoot')} description={t('editor.byRootHelp')} checked={draft.owner_by_root ?? false} onCheckedChange={(owner_by_root) => set({ owner_by_root })} />
            <ToggleField type="switch" label={t('editor.active')} checked={draft.is_active ?? true} onCheckedChange={(is_active) => set({ is_active })} />
            <ToggleField type="switch" label={t('editor.expected')} description={t('editor.expectedHelp')} checked={draft.is_expected ?? false} onCheckedChange={(is_expected) => set({ is_expected })} />
            <Field label={t('editor.warnDays')} error={errors.warn_days}>
              <Input type="number" min={0} max={365} value={draft.warn_days ?? 30} onChange={(event) => set({ warn_days: Number(event.target.value) })} />
            </Field>
            <TrackingField draft={draft} error={errors.tracking_field} onChange={set} />
            <PortalRoles value={draft.portal_roles ?? []} onChange={(portal_roles) => set({ portal_roles })} />
          </div>
          <RequestRouting draft={draft} errors={errors} onChange={set} />
          <fieldset className="grid gap-2">
            <legend className="mb-1 text-sm font-medium">{t('editor.rules')}</legend>
            <p className="text-sm text-muted-foreground">{t('editor.rulesHelp')}</p>
            {rules.map((rule, index) => (
              <div key={index} className="grid gap-2 rounded-md border p-2 sm:grid-cols-[10rem_5rem_1fr_auto_auto] sm:items-end">
                <Field label={t('editor.ruleScope')}>
                  {(control) => (
                    <NativeSelect {...control} value={rule.scope} onValueChange={(scope) => setRule(index, { scope: scope as DocumentRule['scope'] })}>
                      {['anywhere', 'header', 'line'].map((value) => (
                        <option key={value} value={value}>
                          {t(`scope.${value}`)}
                        </option>
                      ))}
                    </NativeSelect>
                  )}
                </Field>
                <Field label={t('editor.ruleLine')} error={errors[`rules.${index}.line`]}>
                  {(control) => (
                    <Input {...control} type="number" min={1} disabled={rule.scope !== 'line'} value={rule.line ?? ''} onChange={(event) => setRule(index, { line: event.target.value ? Number(event.target.value) : null })} />
                  )}
                </Field>
                <Field label={t('editor.ruleText')} error={errors[`rules.${index}.text`]}>
                  {(control) => <Input {...control} maxLength={500} value={rule.text} onChange={(event) => setRule(index, { text: event.target.value })} />}
                </Field>
                <ToggleField type="switch" label={t('editor.ruleRequired')} checked={rule.required ?? true} onCheckedChange={(required) => setRule(index, { required })} />
                <Button type="button" size="icon" variant="ghost" aria-label={t('editor.removeRule')} onClick={() => set({ rules: rules.filter((_, position) => position !== index) })}>
                  <X />
                </Button>
              </div>
            ))}
            <Button type="button" variant="outline" size="sm" className="justify-self-start" onClick={() => set({ rules: [...rules, { scope: 'anywhere', text: '', required: true }] })}>
              <Plus aria-hidden="true" />
              {t('editor.addRule')}
            </Button>
          </fieldset>
          <fieldset className="grid gap-3">
            <legend className="mb-1 text-sm font-medium">{t('editor.extraction')}</legend>
            <p className="text-sm text-muted-foreground">{t('editor.extractionHelp')}</p>
            <div className="grid gap-3 sm:grid-cols-2">
              {EXTRACTIONS.map((key) => (
                <Field key={key} label={t(`extraction.${key}`)} error={Object.entries(errors).find(([field]) => field.startsWith(`extraction.${key}`))?.[1]}>
                  {(control) => (
                    <Textarea
                      {...control}
                      rows={2}
                      spellCheck={false}
                      className="font-mono text-xs"
                      value={(extraction[key] ?? []).join('\n')}
                      onChange={(event) => setPatterns(key, event.target.value)}
                    />
                  )}
                </Field>
              ))}
            </div>
          </fieldset>
          <TestPanel draft={draft} />
        </form>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" form={formId} disabled={saving}>
            {t('editor.save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
