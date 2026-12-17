import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, ChevronDown, Route, X } from 'lucide-react'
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
import { cn } from '@/lib/utils'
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
  short: string
  capabilities: AiCapability[]
}

function modelOptions(profiles: AiProfile[]): ModelOption[] {
  return profiles.flatMap((profile) =>
    profile.models
      .filter((model) => model.id)
      .map((model) => ({
        id: model.id as string,
        label: `${profile.name} · ${model.label || model.model}${profile.is_active ? '' : ' (—)'}`,
        short: model.label || model.model,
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
        <ul className="grid gap-3 md:grid-cols-2 2xl:grid-cols-3">
          {routing.tiers.map((tier) => {
            const name = tier.target.replace('tier:', '') as AiTier
            return (
              <li key={tier.target} className="grid min-w-0 content-start gap-3 rounded-lg border bg-card p-4">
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
        <ul className="grid items-start gap-2 md:grid-cols-2 2xl:grid-cols-3">
          {routing.tasks.map((task) => {
            const target = `task:${task.key}`
            return (
              <TaskCard
                key={task.key}
                label={task.labels[locale] ?? task.labels['pt-BR'] ?? task.key}
                tier={task.tier}
                route={routes[target]}
                tierModels={routes[`tier:${task.tier}`]?.model_ids ?? []}
                options={options.filter((option) => option.capabilities.includes(TIER_CAPABILITY[task.tier]))}
                onChange={(patch) => update(target, patch)}
              />
            )
          })}
        </ul>
      </section>
      {error && <Alert className="text-destructive">{error}</Alert>}
      {dirty && (
        <div className="sticky bottom-[calc(4.5rem+env(safe-area-inset-bottom))] z-10 flex flex-wrap items-center justify-end gap-2 rounded-lg border bg-popover p-3 shadow-lg md:bottom-4">
          <span className="mr-auto text-sm font-medium" role="status">
            {t('routing.unsaved')}
          </span>
          <Button variant="outline" disabled={save.isPending} onClick={() => setRoutes(routesFrom(routing))}>
            {t('routing.discard')}
          </Button>
          <Button disabled={save.isPending} onClick={() => save.mutate()}>
            {save.isPending ? t('routing.saving') : t('routing.save')}
          </Button>
        </div>
      )}
    </div>
  )
}

function TaskCard({
  label,
  tier,
  route,
  tierModels,
  options,
  onChange,
}: {
  label: string
  tier: AiTier
  route: AiRoute | undefined
  tierModels: string[]
  options: ModelOption[]
  onChange: (patch: Partial<AiRoute>) => void
}) {
  const t = useModuleTranslation(AI_KEY)
  const [editing, setEditing] = useState(false)
  const enabled = route?.enabled !== false
  const own = route?.model_ids ?? []
  const first = (own.length > 0 ? own : tierModels)[0]
  const model = options.find((option) => option.id === first)?.short ?? t('routing.noModelShort')
  const open = editing && enabled
  return (
    <li className="grid min-w-0 gap-3 rounded-lg border bg-card px-4 py-3">
      <div className="flex min-w-0 items-center gap-3">
        <Switch checked={enabled} onCheckedChange={(next) => onChange({ enabled: next })} aria-label={t('routing.taskEnabled', { task: label })} />
        <span className="grid min-w-0 flex-1">
          <span className={cn('truncate text-sm font-medium', !enabled && 'text-muted-foreground')} title={label}>
            {label}
          </span>
          <span className={cn('truncate text-xs', enabled && !first ? 'text-destructive' : 'text-muted-foreground')}>
            {enabled ? [own.length > 0 ? t('routing.own') : t(`tiers.${tier}.label`), model].join(' · ') : t('routing.off')}
          </span>
        </span>
        {enabled && (
          <Button
            size="icon"
            variant="ghost"
            className="size-8 shrink-0"
            aria-expanded={open}
            aria-label={t('routing.customize', { task: label })}
            title={t('routing.customize', { task: label })}
            onClick={() => setEditing((current) => !current)}
          >
            <ChevronDown aria-hidden="true" className={cn('transition-transform', open && 'rotate-180')} />
          </Button>
        )}
      </div>
      {open && (
        <div className="border-t pt-3">
          <ModelChain value={own} options={options} emptyLabel={t('routing.followTier')} onChange={(model_ids) => onChange({ model_ids })} />
        </div>
      )}
    </li>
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
    <div className="grid gap-2">
      {value.length === 0 ? (
        <p className="text-xs text-muted-foreground">{emptyLabel}</p>
      ) : (
        <ol className="grid gap-1">
          {value.map((id, index) => (
            <li key={id} className="flex min-w-0 items-center gap-1 rounded-md bg-muted/50 py-1 pr-1 pl-2 text-sm">
              {value.length > 1 && <span className="w-4 shrink-0 text-xs text-muted-foreground tabular-nums">{index + 1}.</span>}
              <span className="min-w-0 flex-1 truncate" title={labelOf(id)}>
                {labelOf(id)}
              </span>
              {value.length > 1 && (
                <>
                  {index === 0 && <Badge variant="secondary">{t('routing.primary')}</Badge>}
                  <Button size="icon" variant="ghost" className="size-7" disabled={index === 0} onClick={() => move(index, -1)} aria-label={t('routing.moveUp')}>
                    <ArrowUp aria-hidden="true" />
                  </Button>
                  <Button
                    size="icon"
                    variant="ghost"
                    className="size-7"
                    disabled={index === value.length - 1}
                    onClick={() => move(index, 1)}
                    aria-label={t('routing.moveDown')}
                  >
                    <ArrowDown aria-hidden="true" />
                  </Button>
                </>
              )}
              <Button
                size="icon"
                variant="ghost"
                className="size-7"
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
          className="w-full"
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
