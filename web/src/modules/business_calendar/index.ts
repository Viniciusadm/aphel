import { CalendarClock } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import { SETTINGS_MANAGE } from '@/sdk'
import { businessCalendarsRoute } from './ui/routes'

const module = defineModule({
  key: 'business_calendar',
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.settings('organization', {
      group: 'organization',
      path: 'business-calendars',
      label: 'settings.label',
      description: 'settings.description',
      icon: CalendarClock,
      permission: SETTINGS_MANAGE,
      routes: [businessCalendarsRoute],
    })
  },
})

export default module
