import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { api } from '@/api'
import { useModuleTranslation } from '@/kernel/modules/i18n'

const SERVICE_RECORDS = '/v1/entities/service_catalog.service/records'
const SERVICES_PATH = '/settings/services'

interface ServiceRow {
  id: string
  name?: string | null
  execution_mode?: string | null
  archived?: boolean | null
}

export function AgentServicesNote() {
  const t = useModuleTranslation('tickets')
  const services = useQuery({
    queryKey: ['records', 'service_catalog.service', 'agent-note'],
    queryFn: async () => (await api.get<{ data: ServiceRow[] }>(SERVICE_RECORDS, { query: { per_page: '100' } })).data,
  })
  if (!services.data) return null
  const active = services.data.filter((service) => !service.archived)
  const names = (mode: string) =>
    active
      .filter((service) => (service.execution_mode ?? 'manual') === mode)
      .map((service) => service.name ?? '')
      .filter(Boolean)
      .join(', ')
  const autonomous = names('autonomous')
  const assisted = names('assisted')
  return (
    <div className="grid gap-1 rounded-md border bg-muted/40 p-3 text-sm">
      <p className="font-medium">{t('agentNote.title')}</p>
      <p className="text-muted-foreground">{t('agentNote.autonomous', { names: autonomous || t('agentNote.none') })}</p>
      <p className="text-muted-foreground">{t('agentNote.assisted', { names: assisted || t('agentNote.none') })}</p>
      <p className="text-muted-foreground">
        {t('agentNote.help')}{' '}
        <Link to={SERVICES_PATH} className="text-primary underline-offset-4 hover:underline">
          {t('agentNote.open')}
        </Link>
      </p>
    </div>
  )
}
