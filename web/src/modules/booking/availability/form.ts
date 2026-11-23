import { z } from 'zod'
import { sortWeeklyHours, timeZoneSchema, weeklyHoursSchema } from '@/lib/working-hours'
import type { BookingAvailabilityRequest, BookingAvailabilityResponse } from '../types'

export const MAX_NOTICE_MINUTES = 43_200
export const MAX_PER_DAY = 50
export const MAX_BUFFER_MINUTES = 240
export const MAX_HORIZON_DAYS = 365

function integerIn(min: number, max: number, message: string) {
  return z.number({ error: message }).int(message).min(min, message).max(max, message)
}

export const availabilityFormSchema = z
  .object({
    timezone: timeZoneSchema,
    intervals: weeklyHoursSchema,
    minNoticeMinutes: integerIn(0, MAX_NOTICE_MINUTES, 'validation.minNotice'),
    maxPerDay: z
      .string()
      .trim()
      .refine((value) => {
        if (!value) return true
        const parsed = Number(value)
        return Number.isInteger(parsed) && parsed >= 1 && parsed <= MAX_PER_DAY
      }, 'validation.maxPerDay'),
    bufferBeforeMinutes: integerIn(0, MAX_BUFFER_MINUTES, 'validation.buffer'),
    bufferAfterMinutes: integerIn(0, MAX_BUFFER_MINUTES, 'validation.buffer'),
    horizonDays: integerIn(1, MAX_HORIZON_DAYS, 'validation.horizon'),
  })

export type AvailabilityFormValues = z.infer<typeof availabilityFormSchema>
export type IntervalFormValues = AvailabilityFormValues['intervals'][number]

export function defaultValues(availability: BookingAvailabilityResponse): AvailabilityFormValues {
  return {
    timezone: availability.timezone,
    intervals: availability.weekly_hours.map((interval) => ({ ...interval })),
    minNoticeMinutes: availability.min_notice_minutes,
    maxPerDay: availability.max_per_day == null ? '' : String(availability.max_per_day),
    bufferBeforeMinutes: availability.buffer_before_minutes,
    bufferAfterMinutes: availability.buffer_after_minutes,
    horizonDays: availability.horizon_days,
  }
}

export function toRequest(values: AvailabilityFormValues): BookingAvailabilityRequest {
  const intervals = sortWeeklyHours(values.intervals)
  return {
    timezone: values.timezone.trim(),
    weekly_hours: intervals,
    min_notice_minutes: values.minNoticeMinutes,
    max_per_day: values.maxPerDay.trim() ? Number(values.maxPerDay) : null,
    buffer_before_minutes: values.bufferBeforeMinutes,
    buffer_after_minutes: values.bufferAfterMinutes,
    horizon_days: values.horizonDays,
  }
}

export const serverFieldPaths = {
  timezone: 'timezone',
  weekly_hours: 'intervals',
  min_notice_minutes: 'minNoticeMinutes',
  max_per_day: 'maxPerDay',
  buffer_before_minutes: 'bufferBeforeMinutes',
  buffer_after_minutes: 'bufferAfterMinutes',
  horizon_days: 'horizonDays',
} as const satisfies Record<string, keyof AvailabilityFormValues>
