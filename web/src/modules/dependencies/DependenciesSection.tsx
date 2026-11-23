import { Link2, Plus, X } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { isApiError } from '@/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import { RecordFieldInput } from '@/components/fields/RecordFieldInput'
import { notifyError } from '@/components/feedback'
import type { RecordTabRenderProps } from '@/kernel/modules/define'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { recordDetailHref, useStagedRecordTypes } from '@/sdk'
import { useDependencies, useDependencyMutations, type DependencyItem } from './api'

const KEY = 'dependencies'

function ItemRow({ item, onRemove }: { item: DependencyItem; onRemove?: () => void }) {
  const t = useModuleTranslation(KEY)
  const href = item.visible ? (recordDetailHref(item.record_type, item.record_id) ?? null) : null
  const title = item.visible ? (item.title ?? t('untitled')) : t('hidden')
  return (
    <li className="flex items-center gap-2 rounded-md border bg-card px-3 py-2 text-sm">
      <span className="min-w-0 flex-1 truncate">
        {href ? (
          <Link to={href} className="text-primary underline-offset-4 hover:underline">
            {title}
          </Link>
        ) : (
          title
        )}
      </span>
      {item.stage && (
        <Badge variant={item.open ? 'warning' : item.stage.kind === 'done' ? 'success' : 'secondary'}>
          {item.stage.name}
        </Badge>
      )}
      {onRemove && (
        <Button size="icon" variant="ghost" onClick={onRemove} aria-label={t('remove')}>
          <X aria-hidden="true" />
        </Button>
      )}
    </li>
  )
}

function errorText(error: unknown, t: ReturnType<typeof useModuleTranslation>): string {
  if (isApiError(error) && ['dependency_cycle', 'dependency_not_staged', 'too_many_dependencies'].includes(error.code)) {
    return t(`errors.${error.code}`)
  }
  return t('errors.generic')
}

export function DependenciesSection({ recordType, recordId, readOnly }: RecordTabRenderProps) {
  const t = useModuleTranslation(KEY)
  const overview = useDependencies(recordType, recordId)
  const { add, remove } = useDependencyMutations(recordType, recordId)
  const staged = useStagedRecordTypes()
  const [adding, setAdding] = useState(false)
  const [targetType, setTargetType] = useState(recordType)
  const [error, setError] = useState<string | null>(null)

  if (overview.isPending) return <Skeleton className="h-24 w-full" />
  if (overview.isError) return <ErrorState onRetry={() => void overview.refetch()} />
  const data = overview.data

  return (
    <section className="grid gap-4" aria-label={t('title')}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="grid gap-0.5">
          <h3 className="text-sm font-semibold">{t('title')}</h3>
          <p className="text-xs text-muted-foreground">
            {data.open > 0 ? t('blocked', { count: data.open }) : t('free')}
          </p>
        </div>
        {!readOnly && !adding && (
          <Button size="sm" variant="outline" onClick={() => setAdding(true)}>
            <Plus aria-hidden="true" />
            {t('add')}
          </Button>
        )}
      </div>
      {adding && (
        <div className="grid gap-2 rounded-md border p-3">
          {staged.data.length > 1 && (
            <Field label={t('kind')}>
              {(control) => (
                <NativeSelect {...control} value={targetType} onValueChange={setTargetType}>
                  {staged.data.map((type) => (
                    <option key={type.recordType} value={type.recordType}>
                      {type.label}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
          )}
          <Field label={t('dependsOn')} description={t('dependsOnHelp')}>
            {(control) => (
              <RecordFieldInput
                {...control}
                autoFocus
                targetRecordType={targetType}
                value={null}
                onChange={(value) => {
                  if (!value) return
                  setError(null)
                  add.mutate(
                    { record_type: targetType, record_id: value },
                    {
                      onSuccess: () => setAdding(false),
                      onError: (failure) => setError(errorText(failure, t)),
                    },
                  )
                }}
              />
            )}
          </Field>
          {error && <p className="text-xs text-destructive">{error}</p>}
          <Button size="sm" variant="ghost" className="justify-self-start" onClick={() => setAdding(false)}>
            {t('cancel')}
          </Button>
        </div>
      )}
      <div className="grid gap-2">
        <h4 className="text-xs font-medium text-muted-foreground">{t('dependsOnTitle')}</h4>
        {data.depends_on.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('noneDependsOn')}</p>
        ) : (
          <ul className="grid gap-1.5">
            {data.depends_on.map((item) => (
              <ItemRow
                key={item.id}
                item={item}
                onRemove={readOnly ? undefined : () => remove.mutate(item.id, { onError: (failure) => notifyError(failure) })}
              />
            ))}
          </ul>
        )}
      </div>
      {data.dependents.length > 0 && (
        <div className="grid gap-2">
          <h4 className="text-xs font-medium text-muted-foreground">{t('blocksTitle')}</h4>
          <ul className="grid gap-1.5">
            {data.dependents.map((item) => (
              <ItemRow key={item.id} item={item} />
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}

export const DependenciesIcon = Link2
