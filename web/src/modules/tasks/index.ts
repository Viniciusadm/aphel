import { TasksDashboardEventLabel } from './dashboard/EventLabel'
import { CompanyChip } from './components/CompanyChip'
import { TaskPendingSections } from './dashboard/PendingSections'
import type { TaskPendingData } from './dashboard/types'
import { lazyComponent } from '@/lib/lazy-component'
import type { TeamActivityRankingData } from './dashboard/ranking-types'
import { createElement } from 'react'
import { TasksSummary } from './dashboard/Summary'
import { CalendarCreateDialog } from "./CalendarCreateDialog"
import { CalendarCheck, CheckSquare, MapPin } from 'lucide-react'
import { SETTINGS_MANAGE } from '@/sdk'
import { defineModule } from '@/kernel/modules/define'
import { CreateTaskDialog } from './create-action'
import { ActivityQuickForm } from './mobile/ActivityQuickForm'
import { CheckInQuickForm } from './mobile/CheckInQuickForm'
import { withActivitiesTab } from './record-tabs'
import { ACTIVITY_TYPE_REFERENCE_OPTIONS } from './reference-options'
import { ACTIVITY_RECORD_TYPE, type Activity } from '@/sdk'
import { activitiesRoutes, activityTypesSettingsRoute } from './routes'
import {ACTIVITY_TIMELINE_RENDERERS} from '@/sdk'

const TASKS_READ = ['tasks.read']

const TeamActivityRankingWidget = lazyComponent(
  async () => (await import('./dashboard/TeamActivityRankingWidget')).TeamActivityRankingWidget,
)

const activitiesModule = defineModule({
  key: 'tasks',
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.filter('dashboard.eventLabel', (label, { event }) => event.event_type.startsWith('activity.') ? createElement(TasksDashboardEventLabel, { event }) : label)
    app.slot('dashboard.source', { key: 'tasks.summary', render: ({ collection, source, data }) => collection === 'summary' && source === 'tasks.summary' ? createElement(TasksSummary, { data: data as Record<string, unknown> }) : null })
    app.slot('dashboard.source', { key: 'tasks.pending', render: ({ collection, source, data }) => collection === 'pending' && source === 'tasks.pending' ? createElement(TaskPendingSections, { data: data as TaskPendingData }) : null })
    app.widget('team_activity_ranking', {
      render: (data) => createElement(TeamActivityRankingWidget, { data: data as TeamActivityRankingData }),
      isEmpty: (data) => (data as TeamActivityRankingData).rows.length === 0,
      settings: [
        { kind: 'integer', key: 'limit', label: 'tasks:widgetSettings.rankingLimit', min: 1, max: 20 },
        { kind: 'boolean', key: 'by_type', label: 'tasks:widgetSettings.byType' },
      ],
    })
    app.slot('calendar.create', { key: 'tasks', permission: 'tasks.create', render: CalendarCreateDialog })
    app.slot('record.detail.title', { key: 'tasks.company', recordTypes: [ACTIVITY_RECORD_TYPE], render: ({ record }) => { const company = (record as unknown as Activity).company; return company ? createElement(CompanyChip, { company, className: 'text-sm' }) : null } })
    app.routes(activitiesRoutes)
    app.nav({ section: 'work', to: '/tasks', label: 'nav.tasks', icon: CheckSquare, permission: TASKS_READ, order: 80 })
    app.keybinding({ id: 'tasks.go', label: 'nav.tasks', to: '/tasks', keys: ['g t'], permission: TASKS_READ })
    app.keybinding({ id: 'tasks.go_inbox', label: 'nav.tasks', to: '/tasks', keys: ['g i'], permission: TASKS_READ })
    app.createAction({
      id: 'task',
      label: 'createAction.label',
      linkedLabel: 'createAction.linked',
      icon: CheckSquare,
      permission: 'tasks.create',
      recordType: ACTIVITY_RECORD_TYPE,
      targetRecordTypes: ['people.person', 'organizations.organization', 'deals.deal'],
      order: 40,
      render: CreateTaskDialog,
    })
    app.quickAdd({
      key: 'checkin',
      label: 'quickAdd.options.checkin',
      title: 'quickAdd.titles.checkin',
      recordShortcut: 'quickAdd.checkIn.button',
      icon: MapPin,
      permission: 'tasks.create',
      order: 10,
      render: CheckInQuickForm,
    })
    app.quickAdd({
      key: 'activity',
      label: 'quickAdd.options.activity',
      title: 'quickAdd.titles.activity',
      icon: CalendarCheck,
      permission: 'tasks.create',
      order: 20,
      render: ActivityQuickForm,
    })
    app.settings('organization', {
      group: 'records',
      path: 'activity-types',
      label: 'settings:tabs.activityTypes',
      description: 'settings:items.activityTypes.description',
      icon: CalendarCheck,
      permission: SETTINGS_MANAGE,
      routes: [activityTypesSettingsRoute],
    })
    app.filter('records.detailTabs', withActivitiesTab)
    app.referenceOptions('activity_type', ACTIVITY_TYPE_REFERENCE_OPTIONS)
    for (const [kind, renderer] of Object.entries(ACTIVITY_TIMELINE_RENDERERS)) app.timelineRenderer(kind, renderer)
  },
})

export default activitiesModule
