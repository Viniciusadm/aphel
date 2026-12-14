import { ChevronDown } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { cn } from '@/lib/utils'
import type { FieldDefinition } from '../types'

export interface FieldPickerProps {
  fields: FieldDefinition[]
  value: string
  onChange: (field: FieldDefinition) => void
  className?: string
}

function normalize(text: string) {
  return text
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .toLowerCase()
}

export function FieldPicker({ fields, value, onChange, className }: FieldPickerProps) {
  const { t } = useTranslation('records-table')
  const [open, setOpen] = useState(false)
  const [term, setTerm] = useState('')
  const selected = fields.find((field) => field.key === value)
  const visible = useMemo(() => {
    const needle = normalize(term.trim())
    if (!needle) return fields
    return fields.filter((field) => normalize(field.label).includes(needle) || field.key.includes(needle))
  }, [fields, term])

  return (
    <Combobox
      options={visible.map((field) => ({ value: field.key, label: field.label }))}
      selected={value ? [value] : []}
      onSelect={(key) => {
        const field = fields.find((candidate) => candidate.key === key)
        if (field) onChange(field)
      }}
      search={term}
      onSearchChange={setTerm}
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) setTerm('')
      }}
      searchPlaceholder={t('filters.fieldSearch')}
      emptyMessage={t('filters.noFields')}
      listLabel={t('filters.field')}
      contentClassName="w-64"
      trigger={
        <Button
          variant="outline"
          aria-label={selected ? `${t('filters.field')}: ${selected.label}` : t('filters.field')}
          className={cn('w-full justify-between font-normal sm:w-44', !selected && 'text-muted-foreground', className)}
        >
          <span className="truncate">{selected?.label ?? t('filters.fieldPlaceholder')}</span>
          <ChevronDown className="text-muted-foreground" aria-hidden />
        </Button>
      }
    />
  )
}
