import type { RouteObject } from 'react-router'
import { Overridable } from '@/kernel/modules/Overridable'
import './resource'

export const ticketsRoutes: RouteObject[] = [
  {
    path: 'tickets',
    children: [
      {
        index: true,
        lazy: async () => {
          const { TicketsPage } = await import('./TicketsPage')
          return { element: <Overridable id="tickets.ListPage" component={TicketsPage} /> }
        },
      },
      {
        path: 'triage',
        lazy: async () => {
          const { TriagePage } = await import('./TriagePage')
          return { element: <Overridable id="tickets.TriagePage" component={TriagePage} /> }
        },
      },
      {
        path: ':id',
        lazy: async () => {
          const { TicketDetailPage } = await import('./TicketDetailPage')
          return { element: <Overridable id="tickets.DetailPage" component={TicketDetailPage} /> }
        },
      },
    ],
  },
]
