import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Plus, Server, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { isApiError } from '@/api'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/feedback'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { PasswordInput } from '@/components/ui/password-input'
import { Skeleton } from '@/components/ui/skeleton'
import { ToggleField } from '@/components/ui/toggle-field'
import { notifyError, notifySuccess } from '@/components/feedback'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import {
  AI_CAPABILITIES,
  AI_KEY,
  AI_PROTOCOLS,
  aiApi,
  aiKeys,
  useAiProfiles,
  useAiProviderPresets,
  type AiCapability,
  type AiProviderPreset,
  type AiModel,
  type AiProfile,
  type AiProtocol,
} from './api'

type Preset = AiProviderPreset

function priceKeys(capabilities: AiCapability[]): ('input_price' | 'output_price' | 'audio_minute_price')[] {
  const keys: ('input_price' | 'output_price' | 'audio_minute_price')[] = []
  const chat = capabilities.some((capability) => capability !== 'embeddings' && capability !== 'transcription')
  if (chat || capabilities.includes('embeddings')) keys.push('input_price')
  if (chat) keys.push('output_price')
  if (capabilities.includes('transcription')) keys.push('audio_minute_price')
  return keys
}

const PRICE_PATTERN = /^\d{0,6}([.,]\d{0,6})?$/

interface Draft {
  name: string
  protocol: AiProtocol
  base_url: string
  api_key: string
  is_active: boolean
  models: AiModel[]
}

function draftFrom(profile: AiProfile | null, preset?: Preset): Draft {
  if (profile) {
    return {
      name: profile.name,
      protocol: profile.protocol,
      base_url: profile.base_url,
      api_key: '',
      is_active: profile.is_active,
      models: profile.models.map((model) => ({ ...model })),
    }
  }
  return {
    name: preset?.name ?? '',
    protocol: preset?.protocol ?? 'openai_compatible',
    base_url: preset?.base_url ?? '',
    api_key: '',
    is_active: true,
    models: preset?.models.map((model) => ({ ...model, capabilities: [...model.capabilities] })) ?? [
      { model: '', capabilities: ['chat'] },
    ],
  }
}

function protocolLabel(protocol: AiProtocol, t: (key: string, options?: Record<string, unknown>) => string): string {
  if (protocol.startsWith('plugin:')) return t('protocols.plugin', { name: protocol.slice('plugin:'.length) })
  return t(`protocols.${protocol}`)
}

function price(value: string | null | undefined): string | null {
  const trimmed = (value ?? '').trim().replace(',', '.')
  return trimmed === '' ? null : trimmed
}

export function ProvidersPanel() {
  const t = useModuleTranslation(AI_KEY)
  const profiles = useAiProfiles()
  const presets = useAiProviderPresets()
  const { i18n } = useTranslation()
  const locale = i18n.language
  const [editing, setEditing] = useState<{ profile: AiProfile | null; preset?: Preset } | null>(null)
  const [deleting, setDeleting] = useState<AiProfile | null>(null)
  const queryClient = useQueryClient()
  const refresh = () => queryClient.invalidateQueries({ queryKey: aiKeys.all })

  const remove = useMutation({
    mutationFn: (profile: AiProfile) => aiApi.deleteProfile(profile.id),
    onSuccess: () => {
      notifySuccess(t('providers.deleted'))
      setDeleting(null)
      void refresh()
    },
    onError: (error) => notifyError(error),
  })

  return (
    <section className="grid gap-3" aria-label={t('providers.title')}>
      <div className="flex flex-col gap-2 sm:flex-row sm:items-end sm:justify-between">
        <div className="grid gap-0.5">
          <h2 className="text-base font-semibold">{t('providers.title')}</h2>
          <p className="text-sm text-muted-foreground">{t('providers.description')}</p>
        </div>
        <div className="flex flex-wrap gap-2">
          {(presets.data ?? []).map((preset) => (
            <Button key={preset.key} size="sm" variant="outline" onClick={() => setEditing({ profile: null, preset })}>
              <Plus aria-hidden="true" />
              {preset.label[locale] ?? preset.name}
            </Button>
          ))}
          <Button size="sm" onClick={() => setEditing({ profile: null })}>
            <Plus aria-hidden="true" />
            {t('providers.add')}
          </Button>
        </div>
      </div>
      {profiles.isPending ? (
        <Skeleton className="h-24 w-full" />
      ) : profiles.isError ? (
        <ErrorState onRetry={() => void profiles.refetch()} />
      ) : profiles.data.length === 0 ? (
        <EmptyState icon={Server} title={t('providers.emptyTitle')} description={t('providers.emptyDescription')} />
      ) : (
        <ul className="grid gap-3 md:grid-cols-2">
          {profiles.data.map((profile) => (
            <ProfileRow
              key={profile.id}
              profile={profile}
              onEdit={() => setEditing({ profile })}
              onDelete={() => setDeleting(profile)}
            />
          ))}
        </ul>
      )}
      {editing && (
        <ProfileDialog
          profile={editing.profile}
          preset={editing.preset}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null)
            void refresh()
          }}
        />
      )}
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => !open && setDeleting(null)}
        title={t('providers.deleteTitle', { name: deleting?.name ?? '' })}
        description={t('providers.deleteDescription')}
        confirmLabel={t('providers.delete')}
        cancelLabel={t('providers.cancel')}
        variant="destructive"
        pending={remove.isPending}
        onConfirm={() => {
          if (deleting) remove.mutate(deleting)
        }}
      />
    </section>
  )
}

function ProfileRow({ profile, onEdit, onDelete }: { profile: AiProfile; onEdit: () => void; onDelete: () => void }) {
  const t = useModuleTranslation(AI_KEY)
  const [result, setResult] = useState<{ ok: boolean; message: string } | null>(null)
  const test = useMutation({
    mutationFn: () => aiApi.testProfile(profile.id),
    onSuccess: (data) => setResult({ ok: data.ok, message: data.ok ? t('providers.testOk') : data.message }),
    onError: (error) => notifyError(error),
  })
  return (
    <li className="grid min-w-0 content-start gap-3 rounded-lg border bg-card p-4">
      <div className="flex min-w-0 items-start gap-3">
        <span className="flex size-9 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">
          <Server className="size-4" aria-hidden="true" />
        </span>
        <div className="grid min-w-0 flex-1 gap-0.5">
          <span className="flex min-w-0 flex-wrap items-center gap-2">
            <span className="text-sm font-medium">{profile.name}</span>
            {!profile.is_active && <Badge variant="warning">{t('providers.inactive')}</Badge>}
            {!profile.api_key_configured && <Badge variant="warning">{t('providers.noKey')}</Badge>}
          </span>
          <span className="truncate text-xs text-muted-foreground" title={profile.base_url}>
            {protocolLabel(profile.protocol, t)} · {profile.base_url.replace(/^https?:\/\//, '')}
          </span>
        </div>
        <Button size="icon" variant="ghost" className="size-8 shrink-0" onClick={onDelete} aria-label={t('providers.delete')} title={t('providers.delete')}>
          <Trash2 aria-hidden="true" />
        </Button>
      </div>
      <ul className="flex flex-wrap gap-1.5">
        {profile.models.map((model) => (
          <li key={model.id ?? model.model}>
            <Badge variant="outline">{model.label || model.model}</Badge>
          </li>
        ))}
      </ul>
      {result && (
        <p className={result.ok ? 'text-xs text-success' : 'text-xs text-destructive'} role="status">
          {result.message}
        </p>
      )}
      <div className="flex flex-wrap gap-2 border-t pt-3">
        <Button size="sm" variant="outline" onClick={onEdit}>
          {t('providers.edit')}
        </Button>
        <Button size="sm" variant="outline" disabled={test.isPending} onClick={() => test.mutate()}>
          {test.isPending ? t('providers.testing') : t('providers.test')}
        </Button>
      </div>
    </li>
  )
}

function serverMessage(error: unknown, t: ReturnType<typeof useModuleTranslation>): string {
  if (isApiError(error)) {
    if (error.code === 'ai_profile_name_taken') return t('providers.errors.nameTaken')
    if (error.code === 'too_many_ai_profiles') return t('providers.errors.tooMany')
    if (error.code === 'version_conflict') return t('providers.errors.conflict')
    if (error.code === 'validation_error') return error.message
  }
  return t('providers.errors.generic')
}

function ProfileDialog({
  profile,
  preset,
  onClose,
  onSaved,
}: {
  profile: AiProfile | null
  preset?: Preset
  onClose: () => void
  onSaved: () => void
}) {
  const t = useModuleTranslation(AI_KEY)
  const [draft, setDraft] = useState<Draft>(() => draftFrom(profile, preset))
  const [error, setError] = useState<string | null>(null)
  const set = <K extends keyof Draft>(key: K, value: Draft[K]) => setDraft((current) => ({ ...current, [key]: value }))
  const setModel = (index: number, patch: Partial<AiModel>) =>
    set(
      'models',
      draft.models.map((model, position) => (position === index ? { ...model, ...patch } : model)),
    )

  const save = useMutation({
    mutationFn: () => {
      const models = draft.models
        .filter((model) => model.model.trim() !== '')
        .map((model) => ({
          model: model.model.trim(),
          label: model.label?.trim() || null,
          capabilities: model.capabilities,
          input_price: price(model.input_price),
          output_price: price(model.output_price),
          audio_minute_price: price(model.audio_minute_price),
        }))
      const body = {
        name: draft.name.trim(),
        protocol: draft.protocol,
        base_url: draft.base_url.trim(),
        is_active: draft.is_active,
        models,
        ...(draft.api_key.trim() ? { api_key: draft.api_key.trim() } : {}),
      }
      return profile ? aiApi.updateProfile(profile.id, body, profile.updated_at) : aiApi.createProfile(body)
    },
    onSuccess: () => {
      notifySuccess(t('providers.saved'))
      onSaved()
    },
    onError: (failure) => setError(serverMessage(failure, t)),
  })

  const invalidPrice = draft.models.some((model) =>
    [model.input_price, model.output_price, model.audio_minute_price].some(
      (value) => value && !PRICE_PATTERN.test(value.trim()),
    ),
  )

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent size="xl">
        <DialogForm
          noValidate
          onSubmit={(event) => {
            event.preventDefault()
            setError(null)
            if (!draft.name.trim()) {
              setError(t('providers.errors.nameRequired'))
              return
            }
            if (invalidPrice) {
              setError(t('providers.errors.price'))
              return
            }
            save.mutate()
          }}
          title={t(profile ? 'providers.editTitle' : 'providers.createTitle')}
          description={t('providers.formDescription')}
          cancelLabel={t('providers.cancel')}
          submitLabel={save.isPending ? t('providers.saving') : t('providers.save')}
          onCancel={onClose}
          pending={save.isPending}
          submitDisabled={save.isPending}
        >
          {error && <Alert className="text-destructive">{error}</Alert>}
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label={t('providers.name')} required>
              {(control) => (
                <Input {...control} autoFocus maxLength={80} value={draft.name} onChange={(event) => set('name', event.target.value)} />
              )}
            </Field>
            <Field label={t('providers.protocol')} description={t('providers.protocolHelp')}>
              {(control) => (
                <NativeSelect {...control} value={draft.protocol} onValueChange={(value) => set('protocol', value as AiProtocol)}>
                  {[...AI_PROTOCOLS, ...(draft.protocol.startsWith('plugin:') ? [draft.protocol] : [])].map((protocol) => (
                    <option key={protocol} value={protocol}>
                      {protocolLabel(protocol, t)}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
            <Field label={t('providers.baseUrl')} description={t('providers.baseUrlHelp')}>
              {(control) => (
                <Input
                  {...control}
                  type="url"
                  inputMode="url"
                  maxLength={500}
                  value={draft.base_url}
                  onChange={(event) => set('base_url', event.target.value)}
                />
              )}
            </Field>
            <Field
              label={t('providers.apiKey')}
              description={profile?.api_key_configured ? t('providers.apiKeyKeep') : t('providers.apiKeyHelp')}
            >
              {(control) => (
                <PasswordInput
                  {...control}
                  autoComplete="off"
                  value={draft.api_key}
                  onChange={(event) => set('api_key', event.target.value)}
                />
              )}
            </Field>
          </div>
          <ToggleField
            type="switch"
            label={t('providers.active')}
            description={t('providers.activeHelp')}
            checked={draft.is_active}
            onCheckedChange={(checked) => set('is_active', checked)}
          />
          <fieldset className="grid gap-2">
            <legend className="mb-1 text-sm font-medium">{t('providers.models')}</legend>
            <p className="text-xs text-muted-foreground">{t('providers.modelsHelp')}</p>
            {draft.models.map((model, index) => (
              <div key={index} className="grid gap-2 rounded-md border p-3">
                <div className="grid gap-2 sm:grid-cols-[2fr_2fr_auto] sm:items-end">
                  <Field label={t('providers.model')}>
                    {(control) => (
                      <Input
                        {...control}
                        maxLength={120}
                        value={model.model}
                        onChange={(event) => setModel(index, { model: event.target.value })}
                      />
                    )}
                  </Field>
                  <Field label={t('providers.modelLabel')}>
                    {(control) => (
                      <Input
                        {...control}
                        maxLength={120}
                        value={model.label ?? ''}
                        onChange={(event) => setModel(index, { label: event.target.value })}
                      />
                    )}
                  </Field>
                  <Button
                    type="button"
                    variant="ghost"
                    aria-label={t('providers.removeModel')}
                    onClick={() => set('models', draft.models.filter((_, position) => position !== index))}
                  >
                    <Trash2 aria-hidden="true" />
                  </Button>
                </div>
                <div className="flex flex-wrap gap-x-4 gap-y-1" role="group" aria-label={t('providers.capabilities')}>
                  {AI_CAPABILITIES.map((capability) => (
                    <ToggleField
                      key={capability}
                      className="flex gap-2 text-sm"
                      label={<>{t(`capabilities.${capability}`)}</>}
                      checked={model.capabilities.includes(capability)}
                      onCheckedChange={(checked) =>
                          setModel(index, {
                            capabilities:
                              checked === true
                                ? [...model.capabilities.filter((item) => item !== capability), capability]
                                : model.capabilities.filter((item: AiCapability) => item !== capability),
                          })
                        }
                    />
                  ))}
                </div>
                <div className="grid gap-2 sm:grid-cols-3">
                  {priceKeys(model.capabilities).map((key) => (
                    <Field key={key} label={t(`providers.prices.${key}`)}>
                      {(control) => (
                        <Input
                          {...control}
                          inputMode="decimal"
                          placeholder="0.00"
                          value={model[key] ?? ''}
                          onChange={(event) => setModel(index, { [key]: event.target.value })}
                        />
                      )}
                    </Field>
                  ))}
                </div>
              </div>
            ))}
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="justify-self-start"
              onClick={() => set('models', [...draft.models, { model: '', capabilities: ['chat'] }])}
            >
              <Plus aria-hidden="true" />
              {t('providers.addModel')}
            </Button>
          </fieldset>
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}
