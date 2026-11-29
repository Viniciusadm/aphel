import { FileSignature, ListChecks } from 'lucide-react'
import { type TimelineRenderer } from '@/sdk'
import { defineModule } from '@/kernel/modules/define'
import { lazyComponent } from '@/lib/lazy-component'
import {ESIGN_KEY, SEND_PERMISSION, VIEW_PERMISSION} from '@/sdk'
import { EsignEventContent } from './EventContent'
import { EsignSettingsPanel } from './SettingsPanel'

const RecordSignaturesTab = lazyComponent(async () => (await import('./SignaturesTab')).RecordSignaturesTab)

const eventRenderer: TimelineRenderer = {
  icon: FileSignature,
  render: (item) => <EsignEventContent item={item} />,
}

const EVENTS = ['queued', 'cancel_queued', 'failed', 'sent', 'signed', 'refused', 'cancelled', 'completed', 'expired', 'signed_file_attached', 'signed_file_emailed']

const esignModule = defineModule({
  key: ESIGN_KEY,
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  settingsPanel: EsignSettingsPanel,
  register(app) {
    app.routes([
      {
        path: 'signatures',
        lazy: async () => ({ Component: (await import('./QueuePage')).QueuePage }),
      },
    ])
    app.nav({
      to: '/signatures',
      label: 'nav.queue',
      icon: ListChecks,
      permission: [VIEW_PERMISSION, SEND_PERMISSION],
      order: 196,
    })
    app.recordSection('*', {
      key: `${ESIGN_KEY}.signatures`,
      label: 'tab',
      icon: FileSignature,
      permission: [VIEW_PERMISSION, SEND_PERMISSION],
      render: RecordSignaturesTab,
    })
    for (const event of EVENTS) app.eventRenderer(`esign.${event}`, eventRenderer)
  },
})

export default esignModule
