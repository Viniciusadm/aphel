import { Skeleton } from '@/components/ui/skeleton'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { ESIGN_KEY, useEsignStatus } from '@/sdk'

export function EsignSettingsPanel() {
  const t = useModuleTranslation(ESIGN_KEY)
  const status = useEsignStatus()

  return (
    <div className="grid gap-3">
      <p className="text-sm text-muted-foreground">{t('legalNotice')}</p>
      {status.isPending ? (
        <Skeleton className="h-9 w-full" />
      ) : status.data ? (
        status.data.providers.length === 0 ? (
          <p className="rounded-md border border-warning/50 bg-warning/10 px-3 py-2 text-sm">{t('settingsPanel.noProvider')}</p>
        ) : (
          <div className="grid gap-1">
            <p className="text-sm font-medium">{t('settingsPanel.providers')}</p>
            <ul className="grid gap-1 text-sm">
              {status.data.providers.map((provider) => (
                <li key={provider.key}>
                  {provider.label}
                  <span className="text-xs text-muted-foreground">
                    {' · '}
                    {t('settingsPanel.maxSize', { size: Math.floor(provider.max_file_bytes / (1024 * 1024)) })}
                    {provider.ordered ? ` · ${t('settingsPanel.ordered')}` : ''}
                  </span>
                </li>
              ))}
            </ul>
            <p className="text-xs text-muted-foreground">{t('settingsPanel.providerSettings')}</p>
          </div>
        )
      ) : (
        <p className="text-xs text-muted-foreground">{t('settingsPanel.enableFirst')}</p>
      )}
    </div>
  )
}
