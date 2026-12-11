import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { Button } from '@/components/ui/button'
import { SetupStep } from '@/components/ui/setup-step'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { KNOWLEDGE_KEY, KNOWLEDGE_PATH, knowledgeApi, knowledgeKeys } from './api'

export function KnowledgeStep() {
  const t = useModuleTranslation(KNOWLEDGE_KEY)
  const articles = useQuery({ queryKey: knowledgeKeys.list(''), queryFn: () => knowledgeApi.list('') })
  if (articles.isPending) return <SetupStep state="loading" title={t('setup.title')} />
  if (articles.isError) return null
  const published = articles.data.filter((article) => article.publication_state === 'published').length
  return (
    <SetupStep
      state={published > 0 ? 'done' : 'todo'}
      title={t('setup.title')}
      detail={published > 0 ? t('setup.ready', { count: published }) : t('setup.missing')}
      action={
        <Button asChild size="sm" variant="outline">
          <Link to={KNOWLEDGE_PATH}>{t(published > 0 ? 'setup.review' : 'setup.configure')}</Link>
        </Button>
      }
    />
  )
}
