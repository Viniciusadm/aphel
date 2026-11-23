import { useTranslation } from 'react-i18next'
import { sortWeeklyHours, type WeeklyHoursEntry } from '@/lib/working-hours'

export function useWeekSummary() {
  const { t } = useTranslation('business_calendar')
  return (intervals: readonly WeeklyHoursEntry[]) => {
    if (intervals.length === 0) return t('summary.closed')
    const days = new Map<number, string>()
    for (const interval of sortWeeklyHours(intervals)) {
      const text = `${interval.start}–${interval.end}`
      days.set(interval.weekday, days.has(interval.weekday) ? `${days.get(interval.weekday)}, ${text}` : text)
    }
    const groups: { from: number; to: number; hours: string }[] = []
    for (const [weekday, hours] of days) {
      const last = groups.at(-1)
      if (last && last.hours === hours && last.to === weekday - 1) last.to = weekday
      else groups.push({ from: weekday, to: weekday, hours })
    }
    return groups
      .map(({ from, to, hours }) => {
        const day = (weekday: number) => t(`summary.day.${weekday}` as 'summary.day.1')
        const label = from === to ? day(from) : `${day(from)}–${day(to)}`
        return `${label} ${hours}`
      })
      .join(' · ')
  }
}
