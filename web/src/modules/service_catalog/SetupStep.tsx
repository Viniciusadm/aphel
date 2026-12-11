import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { api } from '@/api'
import { Button } from '@/components/ui/button'
import { SetupStep } from '@/components/ui/setup-step'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { SERVICES_PATH, SERVICE_RECORD_TYPE } from './resource'

interface ServiceRow {
  id: string
  execution_mode?: string | null
  archived?: boolean | null
}

const MODES = ['manual', 'assisted', 'autonomous'] as const

export function ServicesStep() {
  const t = useModuleTranslation('service_catalog')
  const services = useQuery({
    queryKey: ['records', SERVICE_RECORD_TYPE, 'setup'],
    queryFn: async () =>
      (await api.get<{ data: ServiceRow[] }>(`/v1/entities/${SERVICE_RECORD_TYPE}/records`, { query: { per_page: '100' } })).data,
  })
  if (services.isPending) return <SetupStep state="loading" title={t('setup.title')} />
  if (services.isError) return null
  const active = services.data.filter((service) => !service.archived)
  const counts = Object.fromEntries(MODES.map((mode) => [mode, active.filter((service) => (service.execution_mode ?? 'manual') === mode).length]))
  const withAi = counts.assisted + counts.autonomous
  return (
    <SetupStep
      state={withAi > 0 ? 'done' : 'todo'}
      title={t('setup.title')}
      detail={
        active.length === 0
          ? t('setup.empty')
          : t('setup.counts', { manual: counts.manual, assisted: counts.assisted, autonomous: counts.autonomous })
      }
      action={
        <Button asChild size="sm" variant="outline">
          <Link to={SERVICES_PATH}>{t(withAi > 0 ? 'setup.review' : 'setup.configure')}</Link>
        </Button>
      }
    />
  )
}
