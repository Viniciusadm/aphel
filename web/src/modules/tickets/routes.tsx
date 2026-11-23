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
        path: ':id',
        lazy: async () => {
          const { TicketDetailPage } = await import('./TicketDetailPage')
          return { element: <Overridable id="tickets.DetailPage" component={TicketDetailPage} /> }
        },
      },
    ],
  },
]
