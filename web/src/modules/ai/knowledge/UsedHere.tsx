import { Link } from 'react-router'
import { useSession } from '@/app/session/session-context'
import { ItemList, ItemRow } from '@/components/ui/item-list'
import { Badge } from '@/components/ui/badge'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { AI_KNOWLEDGE_KEY, KINDS, TEACH_PERMISSION, useRecordUses } from './api'
import { TeachAiButton } from './TeachDialog'

export function UsedHere({ recordType, recordId }: { recordType: string; recordId: string }) {
  const t = useModuleTranslation(AI_KNOWLEDGE_KEY)
  const { hasPermission } = useSession()
  const uses = useRecordUses(recordType, recordId, hasPermission(TEACH_PERMISSION))
  if (!hasPermission(TEACH_PERMISSION) || !uses.data) return null
  const known = uses.data.filter((use) => (KINDS as readonly string[]).includes(use.kind))
  return (
    <section className="grid gap-3 rounded-md border bg-card p-4" aria-label={t('used.title')}>
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="grid gap-0.5">
          <h2 className="text-base font-semibold">{t('used.title')}</h2>
          <p className="text-sm text-muted-foreground">{t('used.description')}</p>
        </div>
        <TeachAiButton source={{ recordType, recordId }} />
      </div>
      {known.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('used.empty')}</p>
      ) : (
        <ItemList>
          {known.map((use) => (
            <ItemRow key={`${use.kind}:${use.id}`} className="flex flex-wrap items-center gap-2 py-2 text-sm">
              <Badge tone="neutral">{t(`kinds.${use.kind as (typeof KINDS)[number]}`)}</Badge>
              <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                {use.title}
                {use.task && <span className="text-muted-foreground"> · {use.task}</span>}
              </span>
              {use.path && (
                <Link className="text-primary underline-offset-4 hover:underline" to={use.path}>
                  {t('used.fix')}
                </Link>
              )}
            </ItemRow>
          ))}
        </ItemList>
      )}
    </section>
  )
}
