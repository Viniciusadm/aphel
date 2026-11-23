import type { RouteObject } from 'react-router'

export const BUSINESS_CALENDARS_PATH = '/settings/business-calendars'

export const businessCalendarsRoute: RouteObject = {
  path: 'business-calendars',
  children: [
    {
      index: true,
      lazy: async () => ({ Component: (await import('./CalendarsPage')).CalendarsPage }),
    },
    {
      path: ':calendarId',
      lazy: async () => ({ Component: (await import('./CalendarPage')).CalendarPage }),
    },
  ],
}
