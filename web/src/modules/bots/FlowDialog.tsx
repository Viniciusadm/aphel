import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { isApiError } from '@/api'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { ToggleField } from '@/components/ui/toggle-field'
import { notifySuccess } from '@/components/feedback'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { useIsModuleActive } from '@/kernel/modules/registry'
import { FilterBuilder, serializeFilter, toDraft, useFieldSchema, type DraftGroup, type FilterNode } from '@/sdk'
import {
  BOTS_KEY,
  botsApi,
  botsKeys,
  type BotAction,
  type BotDefinition,
  type BotFlow,
  type BotMenu,
  type BotMenuOption,
  type BotProfile,
} from './api'

const CONTACT = 'people.person'
const ACTIONS = ['menu', 'message', 'agent', 'handoff'] as const
type ActionType = (typeof ACTIONS)[number]

function slug(text: string, taken: string[]): string {
  const base =
    text
      .normalize('NFD')
      .replace(/[̀-ͯ]/g, '')
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 40) || 'item'
  let key = base
  let index = 2
  while (taken.includes(key)) key = `${base}-${index++}`
  return key
}

function newMenuKey(menus: BotMenu[]): string {
  return slug('menu', menus.map((menu) => menu.key))
}

function emptyDefinition(): BotDefinition {
  return {
    greeting: 'Olá! Sou o assistente virtual.',
    fallback: 'Não entendi. Escolha uma das opções abaixo.',
    handoff_message: 'Vou passar você para alguém da nossa equipe.',
    max_misses: 2,
    idle_minutes: 30,
    handoff_keywords: ['atendente', 'humano', 'pessoa'],
    menus: [{ key: 'menu', text: 'Como posso ajudar?', button: null, options: [{ key: 'pessoa', label: 'Falar com uma pessoa', description: null, action: { type: 'handoff', open_ticket: true } }] }],
    profiles: [{ key: 'todos', name: 'Todos', condition: null, menu: 'menu' }],
  }
}

function defaultAction(type: ActionType, menus: BotMenu[], agentId: string | undefined): BotAction {
  switch (type) {
    case 'menu':
      return { type: 'menu', menu: menus[0]?.key ?? '' }
    case 'message':
      return { type: 'message', text: '', end: false }
    case 'agent':
      return { type: 'agent', agent_id: agentId ?? '', goal: null }
    case 'handoff':
      return { type: 'handoff', open_ticket: true }
  }
}

function menuName(menu: BotMenu, untitled: string): string {
  const line = menu.text.split('\n').find((text) => text.trim())?.trim()
  return line ? (line.length > 48 ? `${line.slice(0, 47)}…` : line) : untitled
}

function ProfileEditor({ profile, menus, untitled, onChange, onRemove }: { profile: BotProfile; menus: BotMenu[]; untitled: string; onChange: (profile: BotProfile) => void; onRemove?: () => void }) {
  const t = useModuleTranslation(BOTS_KEY)
  const schema = useFieldSchema(CONTACT)
  const [draft, setDraft] = useState<DraftGroup>(() => toDraft((profile.condition as FilterNode | null | undefined) ?? null))
  return (
    <div className="grid gap-3 rounded-md border p-3">
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t('editor.profileName')} required>
          {(control) => <Input {...control} maxLength={72} value={profile.name} onChange={(event) => onChange({ ...profile, name: event.target.value })} />}
        </Field>
        <Field label={t('editor.profileMenu')}>
          {(control) => (
            <NativeSelect {...control} value={profile.menu} onValueChange={(menu) => onChange({ ...profile, menu })}>
              {menus.map((menu) => (
                <option key={menu.key} value={menu.key}>
                  {menuName(menu, untitled)}
                </option>
              ))}
            </NativeSelect>
          )}
        </Field>
      </div>
      {schema.data && (
        <fieldset className="grid gap-2">
          <legend className="mb-1 text-sm font-medium">{t('editor.profileCondition')}</legend>
          <FilterBuilder
            schema={schema.data}
            value={draft}
            onChange={(next) => {
              setDraft(next)
              onChange({ ...profile, condition: serializeFilter(next, schema.data) })
            }}
          />
        </fieldset>
      )}
      {onRemove && (
        <Button type="button" size="sm" variant="ghost" className="justify-self-start" onClick={onRemove}>
          <Trash2 aria-hidden="true" />
          {t('editor.removeProfile')}
        </Button>
      )}
    </div>
  )
}

function OptionEditor({ option, menus, agents, untitled, onChange, onRemove }: { option: BotMenuOption; menus: BotMenu[]; agents: { id: string; name: string }[]; untitled: string; onChange: (option: BotMenuOption) => void; onRemove?: () => void }) {
  const t = useModuleTranslation(BOTS_KEY)
  const action = option.action
  return (
    <div className="grid gap-2 rounded-md border bg-muted/20 p-3">
      <div className="grid gap-2 sm:grid-cols-2">
        <Field label={t('editor.optionLabel')} required>
          {(control) => <Input {...control} maxLength={72} value={option.label} onChange={(event) => onChange({ ...option, label: event.target.value })} />}
        </Field>
        <Field label={t('editor.optionAction')}>
          {(control) => (
            <NativeSelect {...control} value={action.type} onValueChange={(type) => onChange({ ...option, action: defaultAction(type as ActionType, menus, agents[0]?.id) })}>
              {ACTIONS.map((type) => (
                <option key={type} value={type}>
                  {t(`editor.actions.${type}`)}
                </option>
              ))}
            </NativeSelect>
          )}
        </Field>
      </div>
      {action.type === 'menu' && (
        <Field label={t('editor.targetMenu')}>
          {(control) => (
            <NativeSelect {...control} value={action.menu} onValueChange={(menu) => onChange({ ...option, action: { ...action, menu } })}>
              {menus.map((menu) => (
                <option key={menu.key} value={menu.key}>
                  {menuName(menu, untitled)}
                </option>
              ))}
            </NativeSelect>
          )}
        </Field>
      )}
      {action.type === 'message' && (
        <>
          <Field label={t('editor.messageText')} required>
            {(control) => <Textarea {...control} rows={3} maxLength={1000} value={action.text} onChange={(event) => onChange({ ...option, action: { ...action, text: event.target.value } })} />}
          </Field>
          <ToggleField label={t('editor.endAfter')} checked={action.end ?? false} onCheckedChange={(end) => onChange({ ...option, action: { ...action, end } })} />
        </>
      )}
      {action.type === 'agent' &&
        (agents.length === 0 ? (
          <Alert>{t('editor.noAgents')}</Alert>
        ) : (
          <div className="grid gap-2 sm:grid-cols-2">
            <Field label={t('editor.agent')} description={t('editor.agentHelp')}>
              {(control) => (
                <NativeSelect {...control} value={action.agent_id} onValueChange={(agent_id) => onChange({ ...option, action: { ...action, agent_id } })}>
                  {agents.map((agent) => (
                    <option key={agent.id} value={agent.id}>
                      {agent.name}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
            <Field label={t('editor.goal')} description={t('editor.goalHelp')}>
              {(control) => <Textarea {...control} rows={2} maxLength={500} value={action.goal ?? ''} onChange={(event) => onChange({ ...option, action: { ...action, goal: event.target.value || null } })} />}
            </Field>
          </div>
        ))}
      {action.type === 'handoff' && (
        <ToggleField label={t('editor.openTicket')} checked={action.open_ticket ?? true} onCheckedChange={(open_ticket) => onChange({ ...option, action: { ...action, open_ticket } })} />
      )}
      {onRemove && (
        <Button type="button" size="sm" variant="ghost" className="justify-self-start" onClick={onRemove}>
          <Trash2 aria-hidden="true" />
          {t('editor.removeOption')}
        </Button>
      )}
    </div>
  )
}

export function FlowDialog({ flow, onClose }: { flow: BotFlow | null; onClose: () => void }) {
  const t = useModuleTranslation(BOTS_KEY)
  const queryClient = useQueryClient()
  const agentsActive = useIsModuleActive('ai_agents')
  const channels = useQuery({ queryKey: botsKeys.channels(), queryFn: botsApi.channels })
  const agents = useQuery({ queryKey: botsKeys.agents(), queryFn: botsApi.agents, enabled: agentsActive })
  const activeAgents = (agents.data ?? []).filter((agent) => agent.enabled)
  const [name, setName] = useState(flow?.name ?? '')
  const [enabled, setEnabled] = useState(flow?.enabled ?? true)
  const [position, setPosition] = useState(String(flow?.position ?? 0))
  const [channelIds, setChannelIds] = useState<string[]>(flow?.channel_ids ?? [])
  const [definition, setDefinition] = useState<BotDefinition>(() => flow?.definition ?? emptyDefinition())
  const [keywords, setKeywords] = useState((flow?.definition.handoff_keywords ?? emptyDefinition().handoff_keywords ?? []).join(', '))
  const [error, setError] = useState<string | null>(null)
  const untitled = t('editor.untitledMenu')
  const set = <K extends keyof BotDefinition>(key: K, value: BotDefinition[K]) => setDefinition((current) => ({ ...current, [key]: value }))
  const setMenu = (index: number, menu: BotMenu) => set('menus', definition.menus.map((item, position) => (position === index ? menu : item)))
  const setProfile = (index: number, profile: BotProfile) => set('profiles', definition.profiles.map((item, position) => (position === index ? profile : item)))

  const save = useMutation({
    mutationFn: () => {
      const body = {
        name: name.trim(),
        channel_ids: channelIds,
        definition: {
          ...definition,
          handoff_keywords: keywords.split(',').map((word) => word.trim()).filter(Boolean),
          profiles: definition.profiles.map((profile) => ({ ...profile, key: profile.key || slug(profile.name, []) })),
        },
        position: Number.parseInt(position, 10) || 0,
        enabled,
        version: flow?.version ?? null,
      }
      return flow ? botsApi.update(flow.id, body) : botsApi.create(body)
    },
    onSuccess: () => {
      notifySuccess(t('editor.saved'))
      void queryClient.invalidateQueries({ queryKey: botsKeys.all })
      onClose()
    },
    onError: (failure) => {
      if (isApiError(failure) && failure.code === 'bots_flow_changed') setError(t('editor.errors.conflict'))
      else if (isApiError(failure) && failure.code === 'bots_invalid_flow') setError(failure.message)
      else setError(t('editor.errors.generic'))
    },
  })

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent size="xl">
        <DialogForm
          noValidate
          title={t(flow ? 'editor.editTitle' : 'editor.createTitle')}
          description={t('editor.description')}
          cancelLabel={t('flows.cancel')}
          submitLabel={save.isPending ? t('editor.saving') : t('editor.save')}
          onCancel={onClose}
          pending={save.isPending}
          onSubmit={() => {
            setError(null)
            save.mutate()
          }}
        >
          {error && <Alert className="text-destructive">{error}</Alert>}
          <Tabs defaultValue="general">
            <TabsList>
              <TabsTrigger value="general">{t('editor.general')}</TabsTrigger>
              <TabsTrigger value="menus">{t('editor.menus')}</TabsTrigger>
              <TabsTrigger value="profiles">{t('editor.profiles')}</TabsTrigger>
            </TabsList>
            <TabsContent value="general" className="grid gap-3">
              <div className="grid gap-3 sm:grid-cols-[1fr_8rem]">
                <Field label={t('editor.name')} required>
                  {(control) => <Input {...control} autoFocus maxLength={120} value={name} onChange={(event) => setName(event.target.value)} />}
                </Field>
                <Field label={t('editor.position')} description={t('editor.positionHelp')}>
                  {(control) => <Input {...control} inputMode="numeric" value={position} onChange={(event) => setPosition(event.target.value.replace(/[^\d-]/g, ''))} />}
                </Field>
              </div>
              <ToggleField type="switch" label={t('editor.enabled')} checked={enabled} onCheckedChange={setEnabled} />
              <fieldset className="grid gap-1">
                <legend className="mb-1 text-sm font-medium">{t('editor.channels')}</legend>
                <p className="text-xs text-muted-foreground">{t('editor.channelsHelp')}</p>
                <div className="flex flex-wrap gap-x-4 gap-y-1">
                  {(channels.data ?? []).map((channel) => (
                    <label key={channel.id} className="flex items-center gap-2 text-sm">
                      <Checkbox
                        checked={channelIds.includes(channel.id)}
                        onCheckedChange={(checked) => setChannelIds(checked === true ? [...channelIds, channel.id] : channelIds.filter((id) => id !== channel.id))}
                      />
                      {channel.name}
                    </label>
                  ))}
                </div>
              </fieldset>
              <Field label={t('editor.greeting')} description={t('editor.greetingHelp')}>
                {(control) => <Textarea {...control} rows={2} maxLength={1000} value={definition.greeting ?? ''} onChange={(event) => set('greeting', event.target.value || null)} />}
              </Field>
              <div className="grid gap-3 sm:grid-cols-2">
                <Field label={t('editor.fallback')} required>
                  {(control) => <Textarea {...control} rows={2} maxLength={1000} value={definition.fallback} onChange={(event) => set('fallback', event.target.value)} />}
                </Field>
                <Field label={t('editor.handoffMessage')} required>
                  {(control) => <Textarea {...control} rows={2} maxLength={1000} value={definition.handoff_message} onChange={(event) => set('handoff_message', event.target.value)} />}
                </Field>
                <Field label={t('editor.maxMisses')}>
                  {(control) => <Input {...control} inputMode="numeric" value={String(definition.max_misses ?? 2)} onChange={(event) => set('max_misses', Number.parseInt(event.target.value.replace(/\D/g, ''), 10) || 0)} />}
                </Field>
                <Field label={t('editor.idleMinutes')}>
                  {(control) => <Input {...control} inputMode="numeric" value={String(definition.idle_minutes ?? 30)} onChange={(event) => set('idle_minutes', Number.parseInt(event.target.value.replace(/\D/g, ''), 10) || 0)} />}
                </Field>
              </div>
              <Field label={t('editor.keywords')} description={t('editor.keywordsHelp')}>
                {(control) => <Input {...control} value={keywords} onChange={(event) => setKeywords(event.target.value)} />}
              </Field>
            </TabsContent>
            <TabsContent value="menus" className="grid gap-4">
              {definition.menus.map((menu, index) => (
                <section key={menu.key} className="grid gap-3 rounded-md border p-3" aria-label={menuName(menu, untitled)}>
                  <Field label={t('editor.menuText')} required>
                    {(control) => <Textarea {...control} rows={2} maxLength={1000} value={menu.text} onChange={(event) => setMenu(index, { ...menu, text: event.target.value })} />}
                  </Field>
                  <Field label={t('editor.menuButton')} description={t('editor.menuButtonHelp')}>
                    {(control) => <Input {...control} maxLength={20} value={menu.button ?? ''} onChange={(event) => setMenu(index, { ...menu, button: event.target.value || null })} />}
                  </Field>
                  {menu.options.map((option, position) => (
                    <OptionEditor
                      key={option.key}
                      option={option}
                      menus={definition.menus}
                      agents={activeAgents}
                      untitled={untitled}
                      onChange={(next) =>
                        setMenu(index, {
                          ...menu,
                          options: menu.options.map((item, place) =>
                            place === position ? next : item,
                          ),
                        })
                      }
                      onRemove={menu.options.length > 1 ? () => setMenu(index, { ...menu, options: menu.options.filter((_, place) => place !== position) }) : undefined}
                    />
                  ))}
                  <div className="flex flex-wrap gap-2">
                    {menu.options.length < 10 && (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() =>
                          setMenu(index, {
                            ...menu,
                            options: [...menu.options, { key: slug(`opcao-${menu.options.length + 1}`, menu.options.map((option) => option.key)), label: '', description: null, action: { type: 'handoff', open_ticket: true } }],
                          })
                        }
                      >
                        <Plus aria-hidden="true" />
                        {t('editor.addOption')}
                      </Button>
                    )}
                    {definition.menus.length > 1 && (
                      <Button type="button" size="sm" variant="ghost" onClick={() => set('menus', definition.menus.filter((_, place) => place !== index))}>
                        <Trash2 aria-hidden="true" />
                        {t('editor.removeMenu')}
                      </Button>
                    )}
                  </div>
                </section>
              ))}
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="justify-self-start"
                onClick={() =>
                  set('menus', [
                    ...definition.menus,
                    { key: newMenuKey(definition.menus), text: '', button: null, options: [{ key: 'pessoa', label: '', description: null, action: { type: 'handoff', open_ticket: true } }] },
                  ])
                }
              >
                <Plus aria-hidden="true" />
                {t('editor.addMenu')}
              </Button>
            </TabsContent>
            <TabsContent value="profiles" className="grid gap-4">
              <p className="text-sm text-muted-foreground">{t('editor.profileConditionHelp')}</p>
              {definition.profiles.map((profile, index) => (
                <ProfileEditor
                  key={profile.key || index}
                  profile={profile}
                  menus={definition.menus}
                  untitled={untitled}
                  onChange={(next) => setProfile(index, next)}
                  onRemove={definition.profiles.length > 1 ? () => set('profiles', definition.profiles.filter((_, place) => place !== index)) : undefined}
                />
              ))}
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="justify-self-start"
                onClick={() =>
                  set('profiles', [
                    ...definition.profiles,
                    { key: slug(`perfil-${definition.profiles.length + 1}`, definition.profiles.map((profile) => profile.key)), name: '', condition: null, menu: definition.menus[0]?.key ?? '' },
                  ])
                }
              >
                <Plus aria-hidden="true" />
                {t('editor.addProfile')}
              </Button>
            </TabsContent>
          </Tabs>
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}
