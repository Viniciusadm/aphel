import { z } from 'zod'

export const WEEKDAYS = [1, 2, 3, 4, 5, 6, 7] as const
export const MAX_WEEKLY_INTERVALS = 28
export const TIME_PATTERN = /^([01]\d|2[0-3]):[0-5]\d$|^24:00$/

export interface WeeklyHoursEntry {
  weekday: number
  start: string
  end: string
}

export function timeToMinutes(value: string): number {
  const [hours, minutes] = value.split(':').map(Number)
  return hours * 60 + minutes
}

export function availableTimeZones(): string[] {
  const intl = Intl as typeof Intl & { supportedValuesOf?: (key: string) => string[] }
  try {
    return intl.supportedValuesOf ? intl.supportedValuesOf('timeZone') : []
  } catch {
    return []
  }
}

export function isValidTimeZone(timeZone: string): boolean {
  try {
    new Intl.DateTimeFormat('en-US', { timeZone })
    return true
  } catch {
    return false
  }
}

export function browserTimeZone(): string {
  return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
}

export const timeZoneSchema = z
  .string()
  .trim()
  .min(1, 'working-hours:validation.timezone')
  .refine(isValidTimeZone, 'working-hours:validation.timezone')

const intervalSchema = z
  .object({
    weekday: z.number().int().min(1).max(7),
    start: z.string().regex(TIME_PATTERN, 'working-hours:validation.time'),
    end: z.string().regex(TIME_PATTERN, 'working-hours:validation.time'),
  })
  .refine(
    (interval) =>
      !TIME_PATTERN.test(interval.start) ||
      !TIME_PATTERN.test(interval.end) ||
      timeToMinutes(interval.end) > timeToMinutes(interval.start),
    { message: 'working-hours:validation.intervalOrder', path: ['end'] },
  )

export const weeklyHoursSchema = z
  .array(intervalSchema)
  .max(MAX_WEEKLY_INTERVALS, 'working-hours:validation.tooManyIntervals')
  .superRefine((intervals, context) => {
    intervals.forEach((interval, index) => {
      if (!TIME_PATTERN.test(interval.start) || !TIME_PATTERN.test(interval.end)) return
      const start = timeToMinutes(interval.start)
      const end = timeToMinutes(interval.end)
      const overlaps = intervals.some((other, otherIndex) => {
        if (otherIndex >= index || other.weekday !== interval.weekday) return false
        if (!TIME_PATTERN.test(other.start) || !TIME_PATTERN.test(other.end)) return false
        return start < timeToMinutes(other.end) && timeToMinutes(other.start) < end
      })
      if (overlaps) {
        context.addIssue({ code: 'custom', message: 'working-hours:validation.overlap', path: [index, 'start'] })
      }
    })
  })

export function sortWeeklyHours(intervals: readonly WeeklyHoursEntry[]): WeeklyHoursEntry[] {
  return [...intervals].sort(
    (left, right) => left.weekday - right.weekday || timeToMinutes(left.start) - timeToMinutes(right.start),
  )
}
