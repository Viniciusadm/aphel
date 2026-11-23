import { Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { FieldError } from '@/components/ui/field-error'
import { MaskedInput } from '@/components/ui/masked-input'
import { MAX_WEEKLY_INTERVALS, WEEKDAYS, type WeeklyHoursEntry } from '@/lib/working-hours'

export interface WeeklyHoursIssues {
  root?: string
  items?: ReadonlyArray<{ start?: string; end?: string } | undefined>
}

export interface WeeklyHoursInputProps {
  label: string
  hint?: string
  value: readonly WeeklyHoursEntry[]
  onChange: (value: WeeklyHoursEntry[]) => void
  onBlur?: () => void
  issues?: WeeklyHoursIssues
  emptyDayLabel?: string
  disabled?: boolean
}

const DEFAULT_START = '09:00'
const DEFAULT_END = '18:00'

export function WeeklyHoursInput({
  label,
  hint,
  value,
  onChange,
  onBlur,
  issues,
  emptyDayLabel,
  disabled,
}: WeeklyHoursInputProps) {
  const { t } = useTranslation('working-hours')
  const full = value.length >= MAX_WEEKLY_INTERVALS
  const message = (key?: string) => (key ? t(key as never) : undefined)

  const change = (index: number, patch: Partial<WeeklyHoursEntry>) =>
    onChange(value.map((interval, position) => (position === index ? { ...interval, ...patch } : interval)))

  return (
    <fieldset className="grid gap-3" disabled={disabled}>
      <legend className="text-sm font-medium">{label}</legend>
      {hint && <p className="text-sm text-muted-foreground">{hint}</p>}
      {issues?.root && <FieldError>{message(issues.root)}</FieldError>}
      <ul className="grid divide-y rounded-lg border">
        {WEEKDAYS.map((weekday) => {
          const entries = value
            .map((interval, index) => ({ interval, index }))
            .filter(({ interval }) => interval.weekday === weekday)
          return (
            <li key={weekday} className="grid gap-2 p-3 sm:grid-cols-[8rem_1fr]">
              <span className="pt-2 text-sm font-medium">{t(`weekdays.${weekday}`)}</span>
              <div className="grid gap-2">
                {entries.length === 0 && (
                  <p className="pt-2 text-sm text-muted-foreground">{emptyDayLabel ?? t('closed')}</p>
                )}
                {entries.map(({ interval, index }) => {
                  const itemIssues = issues?.items?.[index]
                  const itemMessage = message(itemIssues?.start ?? itemIssues?.end)
                  return (
                    <div key={`${weekday}-${index}`} className="grid gap-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <MaskedInput
                          mask="time"
                          className="w-24"
                          aria-label={t('start')}
                          aria-invalid={itemIssues?.start ? true : undefined}
                          value={interval.start}
                          onBlur={onBlur}
                          onValueChange={(start) => change(index, { start })}
                        />
                        <span className="text-sm text-muted-foreground">{t('until')}</span>
                        <MaskedInput
                          mask="time"
                          className="w-24"
                          aria-label={t('end')}
                          aria-invalid={itemIssues?.end ? true : undefined}
                          value={interval.end}
                          onBlur={onBlur}
                          onValueChange={(end) => change(index, { end })}
                        />
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon"
                          aria-label={t('removeInterval')}
                          onClick={() => onChange(value.filter((_, position) => position !== index))}
                        >
                          <Trash2 />
                        </Button>
                      </div>
                      {itemMessage && <FieldError>{itemMessage}</FieldError>}
                    </div>
                  )
                })}
                <div>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={full}
                    onClick={() => onChange([...value, { weekday, start: DEFAULT_START, end: DEFAULT_END }])}
                  >
                    <Plus />
                    {t('addInterval')}
                  </Button>
                </div>
              </div>
            </li>
          )
        })}
      </ul>
    </fieldset>
  )
}
