import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/api'
import type { components } from '@/api/schema'

type Schemas = components['schemas']

export type BusinessCalendar = Schemas['BusinessCalendarResponse']
export type BusinessCalendarClosure = Schemas['BusinessCalendarClosure']
export type SaveBusinessCalendarBody = Schemas['SaveBusinessCalendarRequest']

export const businessCalendarsKeys = {
  all: ['business-calendars'] as const,
}

function calendarPath(id: string) {
  return `/v1/business-calendars/${encodeURIComponent(id)}`
}

export const businessCalendarsApi = {
  list: () => api.get<BusinessCalendar[]>('/v1/business-calendars'),
  create: (body: SaveBusinessCalendarBody) => api.post<BusinessCalendar>('/v1/business-calendars', body),
  update: (id: string, body: SaveBusinessCalendarBody, version: string) =>
    api.patch<BusinessCalendar>(calendarPath(id), body, { headers: { 'If-Match': version } }),
  remove: (id: string) => api.delete<void>(calendarPath(id)),
}

export function useBusinessCalendars() {
  return useQuery({ queryKey: businessCalendarsKeys.all, queryFn: businessCalendarsApi.list })
}

export function useInvalidateBusinessCalendars() {
  const queryClient = useQueryClient()
  return () => queryClient.invalidateQueries({ queryKey: businessCalendarsKeys.all })
}
