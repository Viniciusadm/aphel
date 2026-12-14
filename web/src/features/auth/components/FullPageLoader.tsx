import { useTranslation } from 'react-i18next'
import { Spinner } from '@/components/ui/spinner'

export function FullPageLoader({ label }: { label?: string }) {
  const { t } = useTranslation('auth')
  return (
    <div role="status" className="flex min-h-screen items-center justify-center gap-2 bg-background text-sm text-muted-foreground">
      <Spinner className="size-5" />
      <span>{label ?? t('session.loading')}</span>
    </div>
  )
}
