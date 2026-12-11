import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { isApiError } from '@/api'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { DialogForm } from '@/components/ui/dialog-form'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'
import { ToggleField } from '@/components/ui/toggle-field'
import { notifySuccess } from '@/components/feedback'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { Slot } from '@/kernel/modules/Slot'
import { FilterBuilder, entityLabel, serializeFilter, toDraft, useEntities, useFieldSchema, type DraftGroup, type FilterNode } from '@/sdk'
import { AI_AGENTS_KEY, TIERS, agentsApi, agentsKeys, useAgentTools, type Agent } from './api'
import { AGENT_ACTION_MOMENT, type AgentApproverSave } from './slots'

type Approval = 'none' | 'external' | 'writes'

const APPROVALS: Approval[] = ['external', 'writes', 'none']

function approvalOf(agent: Agent | null): Approval {
  if (agent && !agent.requires_approval) return 'none'
  return agent?.approval_scope === 'external' ? 'external' : 'writes'
}

interface Draft {
  name: string
  recordType: string
  instructions: string
  tier: string
  position: string
  enabled: boolean
  tools: string[]
  approval: Approval
  maxSteps: string
}

export function AgentDialog({ agent, onClose }: { agent: Agent | null; onClose: () => void }) {
  const t = useModuleTranslation(AI_AGENTS_KEY)
  const { i18n } = useTranslation()
  const queryClient = useQueryClient()
  const entities = useEntities()
  const tools = useAgentTools()
  const recordTypes = (entities.data ?? [])
    .filter((entity) => entity.title_field && entity.access.read)
    .map((entity) => ({ recordType: entity.record_type, label: entityLabel(entity, i18n.language, entity.record_type) }))
    .sort((left, right) => left.label.localeCompare(right.label))
  const [draft, setDraft] = useState<Draft>(() => ({
    name: agent?.name ?? '',
    recordType: agent?.record_type ?? '',
    instructions: agent?.instructions ?? '',
    tier: agent?.tier ?? 'strong',
    position: String(agent?.position ?? 0),
    enabled: agent?.enabled ?? true,
    tools: agent?.tools ?? [],
    approval: approvalOf(agent),
    maxSteps: String(agent?.max_steps ?? 6),
  }))
  const recordType = draft.recordType || recordTypes[0]?.recordType || ''
  const schema = useFieldSchema(recordType, recordType !== '')
  const [conditions, setConditions] = useState<DraftGroup>(() => toDraft((agent?.conditions as FilterNode | null | undefined) ?? null))
  const [success, setSuccess] = useState<DraftGroup>(() => toDraft((agent?.success_conditions as FilterNode | null | undefined) ?? null))
  const [error, setError] = useState<string | null>(null)
  const approverSave = useRef<AgentApproverSave['current']>(null)
  const set = <K extends keyof Draft>(key: K, value: Draft[K]) => setDraft((current) => ({ ...current, [key]: value }))

  const save = useMutation({
    mutationFn: async () => {
      if (draft.approval !== 'none') await approverSave.current?.()
      const body = {
        name: draft.name.trim(),
        record_type: recordType,
        instructions: draft.instructions.trim() || null,
        conditions: schema.data ? serializeFilter(conditions, schema.data) : null,
        tools: draft.tools,
        success_conditions: schema.data ? serializeFilter(success, schema.data) : null,
        requires_approval: draft.approval !== 'none',
        approval_scope: draft.approval === 'external' ? 'external' : 'writes',
        max_steps: Number.parseInt(draft.maxSteps, 10) || 6,
        tier: draft.tier,
        position: Number.parseInt(draft.position, 10) || 0,
        enabled: draft.enabled,
        version: agent?.version ?? null,
      }
      return agent ? agentsApi.update(agent.id, body) : agentsApi.create(body)
    },
    onSuccess: () => {
      notifySuccess(t('agents.saved'))
      void queryClient.invalidateQueries({ queryKey: agentsKeys.all })
      onClose()
    },
    onError: (failure) => {
      if (isApiError(failure) && failure.code === 'ai_agents_agent_changed') setError(t('agents.errors.conflict'))
      else if (isApiError(failure) && failure.code === 'ai_agents_invalid_agent') setError(failure.message)
      else if (!isApiError(failure) && failure instanceof Error && failure.message) setError(failure.message)
      else setError(t('agents.errors.generic'))
    },
  })

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent size="xl">
        <DialogForm
          noValidate
          title={t(agent ? 'agents.editTitle' : 'agents.createTitle')}
          description={t('agents.formDescription')}
          cancelLabel={t('agents.cancel')}
          submitLabel={save.isPending ? t('agents.saving') : t('agents.save')}
          onCancel={onClose}
          pending={save.isPending}
          onSubmit={() => {
            setError(null)
            if (!draft.name.trim()) return setError(t('agents.errors.name'))
            save.mutate()
          }}
        >
          {error && <Alert className="text-destructive">{error}</Alert>}
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label={t('agents.name')} required>
              {(control) => <Input {...control} autoFocus maxLength={120} value={draft.name} onChange={(event) => set('name', event.target.value)} />}
            </Field>
            <Field label={t('agents.recordType')}>
              {(control) => (
                <NativeSelect
                  {...control}
                  value={recordType}
                  onValueChange={(value) => {
                    set('recordType', value)
                    setConditions(toDraft(null))
                    setSuccess(toDraft(null))
                  }}
                >
                  {recordTypes.map((type) => (
                    <option key={type.recordType} value={type.recordType}>
                      {type.label}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
            <Field label={t('agents.tier')}>
              {(control) => (
                <NativeSelect {...control} value={draft.tier} onValueChange={(value) => set('tier', value)}>
                  {TIERS.map((tier) => (
                    <option key={tier} value={tier}>
                      {t(`agents.tiers.${tier}`)}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
            <Field label={t('agents.position')}>
              {(control) => (
                <Input {...control} inputMode="numeric" value={draft.position} onChange={(event) => set('position', event.target.value.replace(/[^\d-]/g, ''))} />
              )}
            </Field>
          </div>
          {recordType && <Slot name="ai.agent.context" props={{ recordType }} />}
          <ToggleField type="switch" label={t('agents.enabled')} checked={draft.enabled} onCheckedChange={(checked) => set('enabled', checked)} />
          <Field label={t('agents.instructions')} description={t('agents.instructionsHelp')}>
            {(control) => (
              <Textarea {...control} rows={5} maxLength={4000} value={draft.instructions} onChange={(event) => set('instructions', event.target.value)} />
            )}
          </Field>
          <fieldset className="grid gap-2">
            <legend className="mb-1 text-sm font-medium">{t('agents.tools')}</legend>
            <p className="text-xs text-muted-foreground">{t('agents.toolsHelp')}</p>
            {(tools.data ?? []).map((tool) => (
              <label key={tool.key} className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={draft.tools.includes(tool.key)}
                  onCheckedChange={(checked) =>
                    set('tools', checked === true ? [...draft.tools.filter((key) => key !== tool.key), tool.key] : draft.tools.filter((key) => key !== tool.key))
                  }
                />
                <span className="flex flex-wrap items-center gap-2 font-medium">
                  {tool.label}
                  {tool.for_customers ? (
                    <Badge variant="outline">{t('agents.customerTool')}</Badge>
                  ) : (
                    !tool.runs_in_assisted_mode && <Badge variant="secondary">{t('agents.writeTool')}</Badge>
                  )}
                </span>
              </label>
            ))}
          </fieldset>
          {schema.data && (
            <fieldset className="grid gap-2">
              <legend className="mb-1 text-sm font-medium">{t('agents.conditions')}</legend>
              <p className="text-xs text-muted-foreground">{t('agents.conditionsHelp')}</p>
              <FilterBuilder schema={schema.data} value={conditions} onChange={setConditions} />
            </fieldset>
          )}
          <fieldset className="grid gap-3 rounded-md border p-3">
            <legend className="px-1 text-sm font-medium">{t('agents.autonomous.title')}</legend>
            <p className="text-xs text-muted-foreground">{t('agents.autonomous.help')}</p>
            <Field label={t('agents.autonomous.approval')} description={t('agents.autonomous.requiresApprovalHelp')}>
              {(control) => (
                <NativeSelect {...control} value={draft.approval} onValueChange={(value) => set('approval', value as Approval)}>
                  {APPROVALS.map((approval) => (
                    <option key={approval} value={approval}>
                      {t(`agents.autonomous.approvals.${approval}`)}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
            {recordType && (
              <Slot
                name="ai.agent.approver"
                props={{ recordType, moment: AGENT_ACTION_MOMENT, required: draft.approval !== 'none', saveRef: approverSave }}
              />
            )}
            <Field label={t('agents.autonomous.maxSteps')} description={t('agents.autonomous.maxStepsHelp')} className="sm:max-w-xs">
              {(control) => (
                <Input {...control} inputMode="numeric" min={1} max={20} value={draft.maxSteps} onChange={(event) => set('maxSteps', event.target.value.replace(/\D/g, ''))} />
              )}
            </Field>
            {schema.data && (
              <div className="grid gap-2">
                <p className="text-sm font-medium">{t('agents.autonomous.success')}</p>
                <p className="text-xs text-muted-foreground">{t('agents.autonomous.successHelp')}</p>
                <FilterBuilder schema={schema.data} value={success} onChange={setSuccess} />
              </div>
            )}
          </fieldset>
        </DialogForm>
      </DialogContent>
    </Dialog>
  )
}
