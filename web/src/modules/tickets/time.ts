import type { useModuleTranslation } from '@/kernel/modules/i18n'

type Translate = ReturnType<typeof useModuleTranslation>

export function duration(minutes: number, t: Translate): string {
  const absolute = Math.abs(minutes)
  if (absolute >= 60 * 24) return t('widgets.days', { count: Math.floor(absolute / 1440) })
  if (absolute >= 60) return t('widgets.hours', { count: Math.floor(absolute / 60) })
  return t('widgets.minutes', { count: absolute })
}

export function remaining(dueAt: string, t: Translate) {
  const minutes = Math.round((Date.parse(dueAt) - Date.now()) / 60000)
  return minutes < 0 ? t('widgets.overdueBy', { time: duration(minutes, t) }) : t('widgets.dueIn', { time: duration(minutes, t) })
}
