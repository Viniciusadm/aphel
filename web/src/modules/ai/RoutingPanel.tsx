import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Route, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { isApiError } from '@/api'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { notifySuccess } from '@/components/feedback'
import { activeLocale } from '@/lib/locale'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import {
  AI_KEY,
  aiApi,
  aiKeys,
  useAiProfiles,
  useAiRouting,
  type AiCapability,
  type AiProfile,
  type AiRoute,
  type AiRouting,
  type AiTier,
} from './api'

const TIER_CAPABILITY: Record<AiTier, AiCapability> = {
  fast: 'chat',
  strong: 'chat',
  long_context: 'chat',
  embedding: 'embeddings',
  transcription: 'transcription',
}

interface ModelOption {
  id: string
  label: string
  capabilities: AiCapability[]
}

function modelOptions(profiles: AiProfile[]): ModelOption[] {
  return profiles.flatMap((profile) =>
    profile.models
      .filter((model) => model.id)
      .map((model) => ({
        id: model.id as string,
        label: `${profile.name} · ${model.label || model.model}${profile.is_active ? '' : ' (—)'}`,
        capabilities: model.capabilities,
      })),
  )
}

function routesFrom(routing: AiRouting): Record<string, AiRoute> {
  const routes: Record<string, AiRoute> = {}
  for (const tier of routing.tiers) routes[tier.target] = { ...tier, model_ids: [...tier.model_ids] }
  for (const task of routing.tasks) {
    routes[`task:${task.key}`] = { target: `task:${task.key}`, model_ids: [...task.model_ids], enabled: task.enabled }
  }
  return routes
}

export function RoutingPanel() {
  const t = useModuleTranslation(AI_KEY)
  const routing = useAiRouting()
  const profiles = useAiProfiles()
  if (routing.isPending || profiles.isPending) return <Skeleton className="h-60 w-full" />
  if (routing.isError || profiles.isError) {
    return (
      <ErrorState
        onRetry={() => {
          void routing.refetch()
          void profiles.refetch()
        }}
      />
    )
  }
  const options = modelOptions(profiles.data)
  if (options.length === 0) {
    return <EmptyState icon={Route} title={t('routing.emptyTitle')} description={t('routing.emptyDescription')} />
  }
  return <RoutingEditor key={JSON.stringify(routing.data)} routing={routing.data} options={options} />
}

function RoutingEditor({ routing, options }: { routing: AiRouting; options: ModelOption[] }) {
  const t = useModuleTranslation(AI_KEY)
  const queryClient = useQueryClient()
  const [routes, setRoutes] = useState(() => routesFrom(routing))
  const [error, setError] = useState<string | null>(null)
  const initial = useMemo(() => JSON.stringify(routesFrom(routing)), [routing])
  const dirty = JSON.stringify(routes) !== initial
  const locale = activeLocale()
  const update = (target: string, patch: Partial<AiRoute>) =>
    setRoutes((current) => ({ ...current, [target]: { ...current[target], ...patch } }))

  const save = useMutation({
    mutationFn: () => aiApi.saveRouting(Object.values(routes)),
    onSuccess: () => {
      notifySuccess(t('routing.saved'))
      setError(null)
      void queryClient.invalidateQueries({ queryKey: aiKeys.all })
    },
    onError: (failure) =>
      setError(isApiError(failure) && failure.code === 'validation_error' ? failure.message : t('routing.error')),
  })

  return (
    <div className="grid gap-6">
      <section className="grid gap-3" aria-label={t('routing.tiersTitle')}>
        <div className="grid gap-0.5">
          <h2 className="text-base font-semibold">{t('routing.tiersTitle')}</h2>
          <p className="text-sm text-muted-foreground">{t('routing.tiersDescription')}</p>
        </div>
        <ul className="grid gap-2">
          {routing.tiers.map((tier) => {
            const name = tier.target.replace('tier:', '') as AiTier
            return (
              <li key={tier.target} className="grid gap-2 rounded-md border bg-card px-3 py-2">
                <div className="grid gap-0.5">
                  <span className="text-sm font-medium">{t(`tiers.${name}.label`)}</span>
                  <span className="text-xs text-muted-foreground">{t(`tiers.${name}.help`)}</span>
                </div>
                <ModelChain
                  value={routes[tier.target]?.model_ids ?? []}
                  options={options.filter((option) => option.capabilities.includes(TIER_CAPABILITY[name]))}
                  emptyLabel={t('routing.noModel')}
                  onChange={(model_ids) => update(tier.target, { model_ids })}
                />
              </li>
            )
          })}
        </ul>
      </section>
      <section className="grid gap-3" aria-label={t('routing.tasksTitle')}>
        <div className="grid gap-0.5">
          <h2 className="text-base font-semibold">{t('routing.tasksTitle')}</h2>
          <p className="text-sm text-muted-foreground">{t('routing.tasksDescription')}</p>
        </div>
        <ul className="grid gap-2">
          {routing.tasks.map((task) => {
            const target = `task:${task.key}`
            const route = routes[target]
            const label = task.labels[locale] ?? task.labels['pt-BR'] ?? task.key
            return (
              <li key={task.key} className="grid gap-2 rounded-md border bg-card px-3 py-2">
                <div className="flex flex-wrap items-center gap-2">
                  <Switch
                    checked={route?.enabled ?? true}
                    onCheckedChange={(enabled) => update(target, { enabled })}
                    aria-label={t('routing.taskEnabled', { task: label })}
                  />
                  <span className="text-sm font-medium">{label}</span>
                  <Badge variant="secondary">{t(`tiers.${task.tier}.label`)}</Badge>
                </div>
                {route?.enabled !== false && (
                  <ModelChain
                    value={route?.model_ids ?? []}
                    options={options.filter((option) => option.capabilities.includes(TIER_CAPABILITY[task.tier]))}
                    emptyLabel={t('routing.followTier')}
                    onChange={(model_ids) => update(target, { model_ids })}
                  />
                )}
              </li>
            )
          })}
        </ul>
      </section>
      {error && <Alert className="text-destructive">{error}</Alert>}
      <div className="flex justify-end gap-2">
        <Button variant="outline" disabled={!dirty || save.isPending} onClick={() => setRoutes(routesFrom(routing))}>
          {t('routing.discard')}
        </Button>
        <Button disabled={!dirty || save.isPending} onClick={() => save.mutate()}>
          {save.isPending ? t('routing.saving') : t('routing.save')}
        </Button>
      </div>
    </div>
  )
}

function ModelChain({
  value,
  options,
  emptyLabel,
  onChange,
}: {
  value: string[]
  options: ModelOption[]
  emptyLabel: string
  onChange: (value: string[]) => void
}) {
  const t = useModuleTranslation(AI_KEY)
  const labelOf = (id: string) => options.find((option) => option.id === id)?.label ?? t('routing.missingModel')
  const move = (index: number, offset: number) => {
    const next = [...value]
    const [item] = next.splice(index, 1)
    next.splice(index + offset, 0, item)
    onChange(next)
  }
  const available = options.filter((option) => !value.includes(option.id))
  return (
    <div className="grid gap-1.5">
      {value.length === 0 ? (
        <p className="text-xs text-muted-foreground">{emptyLabel}</p>
      ) : (
        <ol className="grid gap-1">
          {value.map((id, index) => (
            <li key={id} className="flex items-center gap-2 text-sm">
              <span className="w-5 text-right text-xs text-muted-foreground tabular-nums">{index + 1}.</span>
              <span className="min-w-0 flex-1 truncate">{labelOf(id)}</span>
              {index === 0 ? (
                <Badge variant="secondary">{t('routing.primary')}</Badge>
              ) : (
                <Badge variant="outline">{t('routing.fallback')}</Badge>
              )}
              <Button size="icon" variant="ghost" disabled={index === 0} onClick={() => move(index, -1)} aria-label={t('routing.moveUp')}>
                <ArrowUp aria-hidden="true" />
              </Button>
              <Button
                size="icon"
                variant="ghost"
                disabled={index === value.length - 1}
                onClick={() => move(index, 1)}
                aria-label={t('routing.moveDown')}
              >
                <ArrowDown aria-hidden="true" />
              </Button>
              <Button
                size="icon"
                variant="ghost"
                onClick={() => onChange(value.filter((item) => item !== id))}
                aria-label={t('routing.remove')}
              >
                <X aria-hidden="true" />
              </Button>
            </li>
          ))}
        </ol>
      )}
      {available.length > 0 && value.length < 5 && (
        <NativeSelect
          value=""
          onValueChange={(id) => id && onChange([...value, id])}
          className="w-full sm:w-80"
          aria-label={t('routing.add')}
        >
          <option value="">{t('routing.add')}</option>
          {available.map((option) => (
            <option key={option.id} value={option.id}>
              {option.label}
            </option>
          ))}
        </NativeSelect>
      )}
    </div>
  )
}
