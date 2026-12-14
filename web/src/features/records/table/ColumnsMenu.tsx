import { Columns3, EyeOff, Plus } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { SortableList } from '@/components/ui/sortable-list'
import { activeFields } from '../fields'
import type { FieldDefinition, FieldSchema } from '../types'
import { moveKey, resolveColumnFields } from './columns'

export interface ColumnsMenuProps {
  schema: FieldSchema
  columns: string[]
  onChange: (columns: string[]) => void
  onReset?: () => void
  titleField?: string
  label?: string
}

export function ColumnsMenu({ schema, columns, onChange, onReset, titleField, label }: ColumnsMenuProps) {
  const { t } = useTranslation('records-table')
  const visible = useMemo(() => resolveColumnFields(schema, columns, titleField), [schema, columns, titleField])
  const hidden = useMemo(
    () => activeFields(schema).filter((field) => !visible.includes(field)),
    [schema, visible],
  )
  const keys = visible.map((field) => field.key)

  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="outline" size="sm">
          <Columns3 aria-hidden />
          {label ?? t('columns.button')}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="grid max-h-[min(32rem,80vh)] w-72 gap-3 overflow-y-auto" aria-label={label ?? t('columns.title')}>
        <div className="flex items-center justify-between gap-2">
          <p className="text-sm font-medium">{label ?? t('columns.title')}</p>
          {onReset && (
            <Button variant="link" size="sm" className="h-auto px-0 text-xs" onClick={onReset}>
              {t('columns.reset')}
            </Button>
          )}
        </div>
        <section className="grid gap-1">
          <p className="text-xs font-medium text-muted-foreground">{t('columns.visible')}</p>
          <SortableColumns
            fields={visible}
            onReorder={(from, to) => onChange(moveKey(keys, from, to))}
            onHide={(key) => onChange(keys.filter((candidate) => candidate !== key))}
          />
        </section>
        <section className="grid gap-1">
          <p className="text-xs font-medium text-muted-foreground">{t('columns.hidden')}</p>
          {hidden.length === 0 ? (
            <p className="text-xs text-muted-foreground">{t('columns.noHidden')}</p>
          ) : (
            <ul className="grid gap-0.5">
              {hidden.map((field) => (
                <li key={field.key}>
                  <Button
                    variant="ghost"
                    size="sm"
                    className="w-full justify-start gap-2 px-2 text-sm font-normal"
                    aria-label={t('columns.show', { label: field.label })}
                    onClick={() => onChange([...keys, field.key])}
                  >
                    <Plus className="size-4 text-muted-foreground" aria-hidden />
                    <span className="truncate">{field.label}</span>
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </section>
      </PopoverContent>
    </Popover>
  )
}

interface SortableColumnsProps {
  fields: FieldDefinition[]
  onReorder: (from: number, to: number) => void
  onHide: (key: string) => void
}

function SortableColumns({ fields, onReorder, onHide }: SortableColumnsProps) {
  const { t } = useTranslation('records-table')
  const canHide = fields.length > 1
  return (
    <SortableList
      items={fields}
      getId={(field) => field.key}
      getLabel={(field) => field.label}
      onReorder={(_, from, to) => onReorder(from, to)}
      label={t('columns.visible')}
      className="gap-0.5"
      itemClassName="flex items-center gap-1 rounded-sm bg-popover pr-1 text-sm"
      draggingClassName="shadow-md"
      handleClassName="size-7 rounded-sm"
      renderItem={(field, handle) => (
        <>
          {handle}
          <span className="min-w-0 flex-1 truncate">{field.label}</span>
          <Button
            variant="ghost"
            size="icon"
            disabled={!canHide}
            className="size-7 text-muted-foreground"
            aria-label={t('columns.hide', { label: field.label })}
            onClick={() => onHide(field.key)}
          >
            <EyeOff className="size-4" aria-hidden />
          </Button>
        </>
      )}
    />
  )
}
