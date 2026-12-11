import { Navigate, type RouteObject } from 'react-router'
import { Overridable } from '@/kernel/modules/Overridable'
import './resource'
import { TRIAGE_PATH } from './triage-api'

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
      { path: 'triage', element: <Navigate to={TRIAGE_PATH} replace /> },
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
