import { FileStack, FolderTree, Pencil, Plus, Trash2, X } from 'lucide-react'
import { useId, useState } from 'react'
import { fieldViolations, isApiError } from '@/api'
import { ConfirmDialog, notifyError, notifySuccess } from '@/components/feedback'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { ItemList, ItemRow } from '@/components/ui/item-list'
import { Skeleton } from '@/components/ui/skeleton'
import { ListSkeleton } from '@/features/settings/components/ListSkeleton'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { PRIMARY_TYPE_TRAIT, useEntities, useRecordTypeName } from '@/sdk'
import {
  DOCUMENT_LIBRARY_KEY,
  libraryApi,
  useDocumentTypes,
  useInvalidateLibrary,
  useOwnerRules,
  type DocumentType,
  type OwnerRule,
} from './api'
import { groupTypes } from './format'
import { TypeEditor } from './TypeEditor'

function OwnerRules() {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const formId = useId()
  const saved = useOwnerRules()
  const entities = useEntities()
  const typeName = useRecordTypeName()
  const invalidate = useInvalidateLibrary()
  const [rules, setRules] = useState<OwnerRule[] | null>(null)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [saving, setSaving] = useState(false)
  const ownerTypes = (entities.data ?? []).filter((entity) => entity.traits[PRIMARY_TYPE_TRAIT] !== undefined && !entity.record_type.startsWith(`${DOCUMENT_LIBRARY_KEY}.`))
  const current = rules ?? saved.data ?? []
  const update = (index: number, patch: Partial<OwnerRule>) => setRules(current.map((rule, position) => (position === index ? { ...rule, ...patch } : rule)))

  const save = async () => {
    setSaving(true)
    setErrors({})
    try {
      setRules(await libraryApi.saveOwnerRules(current))
      await invalidate()
      notifySuccess(t('ownerRules.saved'))
    } catch (failure) {
      const violations = isApiError(failure) ? fieldViolations(failure.details) : []
      if (violations.length > 0) setErrors(Object.fromEntries(violations.map((violation) => [violation.field, violation.message])))
      else notifyError(failure)
    } finally {
      setSaving(false)
    }
  }

  return (
    <section className="grid gap-3" aria-labelledby={`${formId}-title`}>
      <div className="grid gap-1">
        <h2 id={`${formId}-title`} className="flex items-center gap-2 text-base font-semibold">
          <FolderTree className="size-4" aria-hidden="true" />
          {t('ownerRules.title')}
        </h2>
        <p className="text-sm text-muted-foreground">{t('ownerRules.description')}</p>
      </div>
      {saved.isPending ? (
        <Skeleton className="h-16 w-full" />
      ) : (
        <form
          id={formId}
          className="grid gap-2"
          noValidate
          onSubmit={(event) => {
            event.preventDefault()
            void save()
          }}
        >
          {current.map((rule, index) => (
            <div key={index} className="grid gap-2 rounded-md border p-2 sm:grid-cols-[1fr_12rem_10rem_auto] sm:items-end">
              <Field label={t('ownerRules.pattern')} description={index === 0 ? t('ownerRules.patternHelp') : undefined} error={errors[`rules.${index}.pattern`]}>
                {(control) => <Input {...control} spellCheck={false} className="font-mono text-xs" value={rule.pattern} onChange={(event) => update(index, { pattern: event.target.value })} />}
              </Field>
              <Field label={t('ownerRules.recordType')} error={errors[`rules.${index}.record_type`]}>
                {(control) => (
                  <NativeSelect {...control} value={rule.record_type} onValueChange={(record_type) => update(index, { record_type })}>
                    {ownerTypes.map((entity) => (
                      <option key={entity.record_type} value={entity.record_type}>
                        {typeName(entity.record_type)}
                      </option>
                    ))}
                  </NativeSelect>
                )}
              </Field>
              <Field label={t('ownerRules.field')} error={errors[`rules.${index}.field`]}>
                {(control) => <Input {...control} spellCheck={false} value={rule.field} placeholder="client_code" onChange={(event) => update(index, { field: event.target.value })} />}
              </Field>
              <Button type="button" size="icon" variant="ghost" aria-label={t('ownerRules.remove')} onClick={() => setRules(current.filter((_, position) => position !== index))}>
                <X />
              </Button>
            </div>
          ))}
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setRules([...current, { pattern: '(?:^|/)(?<value>\\d{6})/', record_type: 'organizations.organization', field: '' }])}
            >
              <Plus aria-hidden="true" />
              {t('ownerRules.add')}
            </Button>
            <Button type="submit" size="sm" disabled={saving}>
              {t('ownerRules.save')}
            </Button>
          </div>
        </form>
      )}
    </section>
  )
}

export function TypesPage() {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const types = useDocumentTypes()
  const invalidate = useInvalidateLibrary()
  const typeName = useRecordTypeName()
  const [editing, setEditing] = useState<DocumentType | 'new' | null>(null)
  const [removing, setRemoving] = useState<DocumentType | null>(null)

  return (
    <Page>
      <PageHeader
        title={t('types.title')}
        description={t('types.description')}
        actions={
          <Button size="sm" onClick={() => setEditing('new')}>
            <Plus aria-hidden="true" />
            {t('types.new')}
          </Button>
        }
      />
      {types.isPending ? (
        <ListSkeleton />
      ) : types.isError ? (
        <ErrorState onRetry={() => void types.refetch()} />
      ) : types.data.length === 0 ? (
        <EmptyState icon={FileStack} title={t('types.emptyTitle')} description={t('types.emptyDescription')} />
      ) : (
        groupTypes(types.data).map(([group, kinds]) => (
          <section key={group} className="grid gap-2">
            <h2 className="text-sm font-semibold">{group}</h2>
            <ItemList>
              {kinds.map((kind) => (
                <ItemRow key={kind.id} className="gap-3">
                  <div className="grid min-w-0 flex-1 gap-0.5">
                    <span className="flex flex-wrap items-center gap-2">
                      <span className="font-medium">{kind.name}</span>
                      {!kind.is_active && <Badge tone="neutral">{t('types.inactive')}</Badge>}
                    </span>
                    <span className="truncate text-xs text-muted-foreground">
                      {[
                        kind.name_pattern,
                        t(`validity.${kind.validity}`) + (kind.validity_days ? ` (${t('types.days', { count: kind.validity_days })})` : ''),
                        t(`versioning.${kind.versioning}`),
                        t('types.rules', { count: kind.rules.length }),
                        kind.record_types.map((recordType) => typeName(recordType)).join(', '),
                      ].join(' · ')}
                    </span>
                  </div>
                  <Button size="sm" variant="outline" onClick={() => setEditing(kind)}>
                    <Pencil aria-hidden="true" />
                    {t('types.edit')}
                  </Button>
                  <Button size="icon" variant="ghost" aria-label={t('types.remove', { name: kind.name })} onClick={() => setRemoving(kind)}>
                    <Trash2 />
                  </Button>
                </ItemRow>
              ))}
            </ItemList>
          </section>
        ))
      )}
      {!types.isPending && <OwnerRules />}
      {editing && (
        <TypeEditor
          kind={editing === 'new' ? null : editing}
          position={(types.data?.length ?? 0) + 1}
          onClose={() => setEditing(null)}
        />
      )}
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => !open && setRemoving(null)}
        title={t('types.removeTitle')}
        description={t('types.removeDescription', { name: removing?.name ?? '' })}
        confirmLabel={t('types.removeConfirm')}
        variant="destructive"
        onConfirm={async () => {
          if (!removing) return
          try {
            await libraryApi.deleteType(removing.id)
            await invalidate()
            notifySuccess(t('types.removed'))
          } catch (failure) {
            if (isApiError(failure) && failure.code === 'document_type_in_use') notifyError(new Error(t('types.inUse')))
            else throw failure
          }
        }}
      />
    </Page>
  )
}
