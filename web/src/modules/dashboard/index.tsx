import { Activity, House, MonitorPlay } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import { PeriodSelector } from './PeriodSelector'
import { CompareToggle } from './SubjectSelector'
import { DASHBOARD_WIDGETS } from './widgets/registry'

const dashboardModule = defineModule({
  key: 'dashboard',
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.routes([
      {
        index: true,
        lazy: async () => ({ Component: (await import('./DashboardPage')).DashboardPage }),
      },
      {
        path: 'activity',
        lazy: async () => ({ Component: (await import('./ActivityPage')).ActivityPage }),
      },
      {
        path: 'boards',
        lazy: async () => ({ Component: (await import('./boards/BoardsPage')).BoardsPage }),
      },
    ])
    app.routes(
      [
        {
          path: 'boards/:boardId',
          lazy: async () => ({ Component: (await import('./boards/BoardViewPage')).BoardViewPage }),
        },
      ],
      { layout: 'bare' },
    )
    app.publicRoutes([{ path: 'tv', lazy: async () => ({ Component: (await import('./boards/TvPage')).TvPage }) }])
    app.provideComponent('dashboard.PeriodSelector', PeriodSelector)
    app.provideComponent('dashboard.CompareToggle', CompareToggle)
    app.nav({ section: 'work', to: '/', label: 'nav.home', icon: House, end: true, order: 10 })
    app.nav({ section: 'work', to: '/activity', label: 'nav.activity', icon: Activity, order: 105 })
    app.nav({ section: 'analysis', to: '/boards', label: 'nav.boards', icon: MonitorPlay, order: 150 })
    for (const [key, renderer] of Object.entries(DASHBOARD_WIDGETS)) app.widget(key, renderer)
  },
})

export default dashboardModule
