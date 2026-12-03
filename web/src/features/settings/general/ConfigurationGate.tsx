import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ShapeScope, ShapeSkeleton } from '@/components/feedback'
import { ErrorState } from '@/components/ui/error-state'
import { useOrganizationConfiguration, type OrganizationConfiguration } from './api'

interface ConfigurationGateProps {
  children: (configuration: OrganizationConfiguration) => ReactNode
  fallback?: (content: ReactNode) => ReactNode
  shape: string
}

export function ConfigurationGate({ children, fallback = (content) => content, shape }: ConfigurationGateProps) {
  const { t } = useTranslation('settings')
  const query = useOrganizationConfiguration()
  if (query.isPending) return <>{fallback(<ShapeSkeleton shape={shape} />)}</>
  if (query.isError) {
    return <>{fallback(<ErrorState title={t('configuration.loadError')} onRetry={() => void query.refetch()} />)}</>
  }
  return <ShapeScope shape={shape}>{children(query.data)}</ShapeScope>
}
