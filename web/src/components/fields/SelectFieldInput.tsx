import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Combobox } from '@/components/ui/combobox'
import type { FieldOption } from '@/features/records/types'
import { OptionLabel } from './OptionLabel'
import type { FieldInputBaseProps } from './types'

const EMPTY_VALUE = '__aphel_empty__'

export interface SelectFieldInputProps extends FieldInputBaseProps<string> {
  options: FieldOption[]
  clearable?: boolean
}

function matches(option: FieldOption, search: string) {
  return option.label.toLocaleLowerCase().includes(search.trim().toLocaleLowerCase())
}

export function SelectFieldInput({ options, clearable = true, ...props }: SelectFieldInputProps) {
  const { t } = useTranslation('records-form')
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const current = options.find((option) => option.value === props.value)
  const none = { value: EMPTY_VALUE, label: t('input.none'), content: <span className="text-muted-foreground">{t('input.none')}</span> }
  const visible = options
    .filter((option) => matches(option, search))
    .map((option) => ({ value: option.value, label: option.label, content: <OptionLabel option={option} /> }))

  return (
    <Combobox
      id={props.id}
      open={open}
      onOpenChange={setOpen}
      search={search}
      onSearchChange={setSearch}
      selected={props.value ? [props.value] : []}
      onSelect={(next) => props.onChange(next === EMPTY_VALUE ? null : next)}
      options={clearable && props.value && !search ? [none, ...visible] : visible}
      disabled={props.disabled}
      invalid={props.invalid}
      autoFocus={props.autoFocus}
      className={props.className}
      onBlur={props.onBlur}
      aria-describedby={props['aria-describedby']}
      aria-labelledby={props['aria-labelledby']}
      aria-label={props['aria-label']}
    >
      {current ? (
        <OptionLabel option={current} />
      ) : props.value ? (
        props.value
      ) : (
        <span className="text-muted-foreground">{t('input.placeholder')}</span>
      )}
    </Combobox>
  )
}
