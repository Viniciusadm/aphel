import { Check, Copy, FolderInput, KeyRound, PlugZap, Plus, ScrollText, Trash2, X } from 'lucide-react'
import { type ReactNode, useId, useState } from 'react'
import i18n from '@/i18n'
import { fieldViolations, isApiError } from '@/api'
import { ConfirmDialog, notifyError, notifySuccess } from '@/components/feedback'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { FieldError } from '@/components/ui/field-error'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { Skeleton } from '@/components/ui/skeleton'
import { ToggleField } from '@/components/ui/toggle-field'
import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatDateTime, useRecordFormatting } from '@/sdk'
import {
  CONNECTORS_KEY,
  connectorsApi,
  useConnectorFiles,
  useConnectors,
  useIntakes,
  useInvalidateConnectors,
  useSources,
  type Connector,
  type ConnectorWithToken,
  type FolderRequest,
  type Intake,
} from './api'

type Translate = ReturnType<typeof useModuleTranslation>

function status(connector: Connector): 'online' | 'offline' | 'never' {
  if (connector.online) return 'online'
  return connector.last_seen_at ? 'offline' : 'never'
}

const STATUS_TONE = { online: 'success', offline: 'warning', never: 'neutral' } as const

export function ConnectorsPage() {
  const t = useModuleTranslation(CONNECTORS_KEY)
  const connectors = useConnectors()
  const invalidate = useInvalidateConnectors()
  const [creating, setCreating] = useState(false)
  const [revealed, setRevealed] = useState<ConnectorWithToken | null>(null)
  const [editing, setEditing] = useState<Connector | null>(null)
  const [viewing, setViewing] = useState<Connector | null>(null)
  const [rotating, setRotating] = useState<Connector | null>(null)
  const [removing, setRemoving] = useState<Connector | null>(null)

  return (
    <Page>
      <PageHeader
        title={t('page.title')}
        description={t('page.description')}
        actions={
          <Button size="sm" onClick={() => setCreating(true)}>
            <Plus aria-hidden="true" />
            {t('page.new')}
          </Button>
        }
      />
      {connectors.isPending ? (
        <div className="grid gap-2" aria-busy="true">
          <Skeleton className="h-20 w-full" />
          <Skeleton className="h-20 w-full" />
        </div>
      ) : connectors.isError ? (
        <ErrorState onRetry={() => void connectors.refetch()} />
      ) : connectors.data.length === 0 ? (
        <EmptyState icon={PlugZap} title={t('page.emptyTitle')} description={t('page.emptyDescription')} />
      ) : (
        <ul className="grid gap-2" aria-label={t('page.title')}>
          {connectors.data.map((connector) => (
            <ConnectorRow
              key={connector.id}
              connector={connector}
              onEdit={() => setEditing(connector)}
              onFiles={() => setViewing(connector)}
              onRotate={() => setRotating(connector)}
              onRemove={() => setRemoving(connector)}
            />
          ))}
        </ul>
      )}
      <Dialog open={creating || revealed !== null} onOpenChange={(open) => !open && (setCreating(false), setRevealed(null))}>
        <DialogContent>
          {revealed ? (
            <TokenView created={revealed} onClose={() => setRevealed(null)} />
          ) : (
            <CreateForm
              onCancel={() => setCreating(false)}
              onCreated={(created) => {
                setCreating(false)
                setRevealed(created)
                void invalidate()
              }}
            />
          )}
        </DialogContent>
      </Dialog>
      {editing && <EditDialog connector={editing} onClose={() => setEditing(null)} />}
      {viewing && <FilesDialog connector={viewing} onClose={() => setViewing(null)} />}
      <ConfirmDialog
        open={rotating !== null}
        onOpenChange={(open) => !open && setRotating(null)}
        title={t('rotate.title')}
        description={t('rotate.description', { name: rotating?.name ?? '' })}
        confirmLabel={t('rotate.confirm')}
        onConfirm={async () => {
          if (!rotating) return
          setRevealed(await connectorsApi.rotateToken(rotating.id))
          await invalidate()
        }}
      />
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => !open && setRemoving(null)}
        title={t('remove.title')}
        description={t('remove.description', { name: removing?.name ?? '' })}
        confirmLabel={t('remove.confirm')}
        variant="destructive"
        onConfirm={async () => {
          if (!removing) return
          await connectorsApi.remove(removing.id)
          await invalidate()
          notifySuccess(t('remove.done'))
        }}
      />
    </Page>
  )
}

function ConnectorRow({
  connector,
  onEdit,
  onFiles,
  onRotate,
  onRemove,
}: {
  connector: Connector
  onEdit: () => void
  onFiles: () => void
  onRotate: () => void
  onRemove: () => void
}) {
  const t = useModuleTranslation(CONNECTORS_KEY)
  const formatting = useRecordFormatting()
  const state = status(connector)
  const details = [
    connector.agent_host,
    connector.agent_version && t('row.version', { version: connector.agent_version }),
    connector.last_seen_at && t('row.lastSeen', { date: formatDateTime(connector.last_seen_at, formatting) }),
  ].filter(Boolean)
  return (
    <li className="grid gap-2 rounded-md border px-3 py-2">
      <div className="flex flex-wrap items-center gap-3">
        <PlugZap className="size-5 shrink-0 text-muted-foreground" aria-hidden="true" />
        <div className="grid min-w-0 flex-1 gap-0.5">
          <span className="flex min-w-0 flex-wrap items-center gap-2">
            <span className="truncate font-medium">{connector.name}</span>
            <Badge tone={STATUS_TONE[state]}>{t(`status.${state}`)}</Badge>
          </span>
          <span className="truncate text-xs text-muted-foreground">
            {details.length > 0 ? details.join(' · ') : t('row.neverConnected')}
          </span>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button size="sm" variant="outline" onClick={onEdit}>
            <FolderInput aria-hidden="true" />
            {t('row.folders', { count: connector.folders.length })}
          </Button>
          <Button size="sm" variant="ghost" onClick={onFiles}>
            <ScrollText aria-hidden="true" />
            {t('row.files')}
          </Button>
          <Button size="sm" variant="ghost" onClick={onRotate}>
            <KeyRound aria-hidden="true" />
            {t('row.rotate')}
          </Button>
          <Button size="icon" variant="ghost" aria-label={t('row.remove', { name: connector.name })} onClick={onRemove}>
            <Trash2 />
          </Button>
        </div>
      </div>
      {connector.sources.length > 0 && (
        <p className="text-xs text-muted-foreground">{t('row.sources', { sources: connector.sources.join(', ') })}</p>
      )}
    </li>
  )
}

function CreateForm({ onCancel, onCreated }: { onCancel: () => void; onCreated: (created: ConnectorWithToken) => void }) {
  const t = useModuleTranslation(CONNECTORS_KEY)
  const formId = useId()
  const [name, setName] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)

  const submit = async () => {
    if (!name.trim()) return setError(t('form.nameRequired'))
    setSaving(true)
    try {
      onCreated(await connectorsApi.create(name.trim()))
    } catch (failure) {
      if (isApiError(failure) && failure.code === 'connector_name_taken') setError(t('form.nameTaken'))
      else notifyError(failure)
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>{t('page.new')}</DialogTitle>
        <DialogDescription>{t('form.description')}</DialogDescription>
      </DialogHeader>
      <form
        id={formId}
        noValidate
        onSubmit={(event) => {
          event.preventDefault()
          void submit()
        }}
      >
        <Field label={t('form.name')}>
          {(control) => (
            <>
              <Input
                {...control}
                autoFocus
                maxLength={120}
                value={name}
                placeholder={t('form.namePlaceholder')}
                aria-invalid={error ? true : undefined}
                onChange={(event) => {
                  setName(event.target.value)
                  setError(null)
                }}
              />
              {error && <FieldError>{error}</FieldError>}
            </>
          )}
        </Field>
      </form>
      <DialogFooter>
        <Button variant="outline" onClick={onCancel}>
          {t('form.cancel')}
        </Button>
        <Button type="submit" form={formId} disabled={saving}>
          {t('form.create')}
        </Button>
      </DialogFooter>
    </>
  )
}

function TokenView({ created, onClose }: { created: ConnectorWithToken; onClose: () => void }) {
  const t = useModuleTranslation(CONNECTORS_KEY)
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(created.token)
      setCopied(true)
    } catch {
      notifyError(new Error(t('token.copyFailed')))
    }
  }
  return (
    <>
      <DialogHeader>
        <DialogTitle>{t('token.title', { name: created.connector.name })}</DialogTitle>
        <DialogDescription>{t('token.description')}</DialogDescription>
      </DialogHeader>
      <div className="grid gap-2">
        <code className="block rounded-md bg-muted p-3 text-xs break-all">{created.token}</code>
        <Button type="button" variant="outline" size="sm" className="self-start" onClick={() => void copy()}>
          {copied ? <Check aria-hidden="true" /> : <Copy aria-hidden="true" />}
          {copied ? t('token.copied') : t('token.copy')}
        </Button>
        <p className="text-sm text-muted-foreground">{t('token.address', { url: window.location.origin })}</p>
      </div>
      <DialogFooter>
        <Button onClick={onClose}>{t('token.done')}</Button>
      </DialogFooter>
    </>
  )
}

function intakeLabel(intake: Intake): string {
  const key = `${intake.key}:connectors.intake`
  return i18n.exists(key) ? String(i18n.t(key as never)) : intake.label
}

function emptyFolder(intake: string): FolderRequest {
  return { name: '', path: '', intake, include_subfolders: false, enabled: true }
}

function EditDialog({ connector, onClose }: { connector: Connector; onClose: () => void }) {
  const t = useModuleTranslation(CONNECTORS_KEY)
  const formId = useId()
  const intakes = useIntakes()
  const sources = useSources()
  const invalidate = useInvalidateConnectors()
  const [name, setName] = useState(connector.name)
  const [folders, setFolders] = useState<FolderRequest[]>(() =>
    connector.folders.map((folder) => ({
      id: folder.id,
      name: folder.name,
      path: folder.path,
      intake: folder.intake,
      include_subfolders: folder.include_subfolders,
      filing: folder.filing ?? null,
      enabled: folder.enabled,
    })),
  )
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [saving, setSaving] = useState(false)
  const firstIntake = intakes.data?.[0]?.key ?? ''
  const update = (index: number, patch: Partial<FolderRequest>) =>
    setFolders((current) => current.map((folder, position) => (position === index ? { ...folder, ...patch } : folder)))

  const save = async () => {
    const missing: Record<string, string> = {}
    if (!name.trim()) missing.name = t('form.nameRequired')
    folders.forEach((folder, index) => {
      if (!folder.name.trim()) missing[`folders.${index}.name`] = t('edit.folderNameRequired')
      if (!folder.path.trim()) missing[`folders.${index}.path`] = t('edit.pathRequired')
    })
    setErrors(missing)
    if (Object.keys(missing).length > 0) return
    setSaving(true)
    try {
      if (name.trim() !== connector.name) await connectorsApi.rename(connector.id, name.trim())
      await connectorsApi.saveFolders(connector.id, folders)
      await invalidate()
      notifySuccess(t('edit.saved'))
      onClose()
    } catch (failure) {
      const violations = isApiError(failure) ? fieldViolations(failure.details) : []
      if (violations.length > 0) setErrors(Object.fromEntries(violations.map((violation) => [violation.field, violation.message])))
      else if (isApiError(failure) && failure.code === 'connector_name_taken') setErrors({ name: t('form.nameTaken') })
      else notifyError(failure)
    } finally {
      setSaving(false)
    }
  }

  const error = (key: string) => errors[key] && <FieldError>{errors[key]}</FieldError>

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{t('edit.title', { name: connector.name })}</DialogTitle>
          <DialogDescription>{t('edit.description')}</DialogDescription>
        </DialogHeader>
        <form
          id={formId}
          className="grid gap-4"
          noValidate
          onSubmit={(event) => {
            event.preventDefault()
            void save()
          }}
        >
          <Field label={t('form.name')}>
            {(control) => (
              <>
                <Input {...control} maxLength={120} value={name} onChange={(event) => setName(event.target.value)} />
                {error('name')}
              </>
            )}
          </Field>
          <fieldset className="grid gap-3">
            <legend className="mb-1 text-sm font-medium">{t('edit.folders')}</legend>
            {(intakes.data?.length ?? 0) === 0 ? (
              <p className="text-sm text-muted-foreground">{t('edit.noIntakes')}</p>
            ) : (
              <>
                {folders.length === 0 && <p className="text-sm text-muted-foreground">{t('edit.noFolders')}</p>}
                {folders.map((folder, index) => (
                  <div key={folder.id ?? `new-${index}`} className="grid gap-3 rounded-md border p-3">
                    <div className="grid gap-3 sm:grid-cols-2">
                      <Field label={t('edit.folderName')}>
                        {(control) => (
                          <>
                            <Input {...control} maxLength={120} value={folder.name} placeholder={t('edit.folderNamePlaceholder')} onChange={(event) => update(index, { name: event.target.value })} />
                            {error(`folders.${index}.name`)}
                          </>
                        )}
                      </Field>
                      <Field label={t('edit.path')} description={t('edit.pathHelp')}>
                        {(control) => (
                          <>
                            <Input {...control} maxLength={500} value={folder.path} placeholder="D:\Documentos" spellCheck={false} onChange={(event) => update(index, { path: event.target.value })} />
                            {error(`folders.${index}.path`)}
                          </>
                        )}
                      </Field>
                      <Field label={t('edit.intake')}>
                        {(control) => (
                          <>
                            <NativeSelect {...control} value={folder.intake} onValueChange={(intake) => update(index, { intake })}>
                              {intakes.data?.map((intake) => (
                                <option key={intake.key} value={intake.key}>
                                  {intake.extensions.length > 0 ? `${intakeLabel(intake)} (${intake.extensions.join(', ')})` : intakeLabel(intake)}
                                </option>
                              ))}
                            </NativeSelect>
                            {error(`folders.${index}.intake`)}
                          </>
                        )}
                      </Field>
                      <div className="grid content-end gap-2">
                        <ToggleField type="switch" label={t('edit.subfolders')} checked={folder.include_subfolders ?? false} onCheckedChange={(include_subfolders) => update(index, { include_subfolders })} />
                        <ToggleField type="switch" label={t('edit.enabled')} checked={folder.enabled ?? true} onCheckedChange={(enabled) => update(index, { enabled })} />
                      </div>
                    </div>
                    <FilingFields t={t} filing={folder.filing ?? null} error={(key) => error(`folders.${index}.filing.${key}`)} onChange={(filing) => update(index, { filing })} />
                    <Button type="button" variant="ghost" size="sm" className="justify-self-start" onClick={() => setFolders((current) => current.filter((_, position) => position !== index))}>
                      <X aria-hidden="true" />
                      {t('edit.removeFolder')}
                    </Button>
                  </div>
                ))}
                {error('folders')}
                <Button type="button" variant="outline" size="sm" className="justify-self-start" onClick={() => setFolders((current) => [...current, emptyFolder(firstIntake)])}>
                  <Plus aria-hidden="true" />
                  {t('edit.addFolder')}
                </Button>
              </>
            )}
          </fieldset>
          <SourcesNote t={t} declared={sources.data?.map((source) => source.label) ?? []} configured={connector.sources} />
        </form>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t('form.cancel')}
          </Button>
          <Button type="submit" form={formId} disabled={saving}>
            {t('edit.save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

type Filing = NonNullable<FolderRequest['filing']>

function FilingFields({
  t,
  filing,
  error,
  onChange,
}: {
  t: Translate
  filing: Filing | null
  error: (key: string) => ReactNode
  onChange: (filing: Filing | null) => void
}) {
  const patch = (changes: Partial<Filing>) => filing && onChange({ ...filing, ...changes })
  return (
    <div className="grid gap-3">
      <ToggleField
        type="switch"
        label={t('edit.filing')}
        description={t('edit.filingHelp')}
        checked={filing !== null}
        onCheckedChange={(on) => onChange(on ? { root: '', accepted: '', unaccepted: null } : null)}
      />
      {filing && (
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label={t('edit.filingRoot')} description={t('edit.filingRootHelp')}>
            {(control) => (
              <>
                <Input {...control} maxLength={500} value={filing.root} placeholder="D:\Clientes" spellCheck={false} onChange={(event) => patch({ root: event.target.value })} />
                {error('root')}
              </>
            )}
          </Field>
          <Field label={t('edit.filingAccepted')} description={t('edit.filingAcceptedHelp')}>
            {(control) => (
              <>
                <Input {...control} maxLength={500} value={filing.accepted ?? ''} placeholder="{owner.tax_id|digits}\{name}" spellCheck={false} onChange={(event) => patch({ accepted: event.target.value || null })} />
                {error('accepted')}
              </>
            )}
          </Field>
          <Field label={t('edit.filingUnaccepted')} description={t('edit.filingUnacceptedHelp')}>
            {(control) => (
              <>
                <Input {...control} maxLength={500} value={filing.unaccepted ?? ''} placeholder="{year}-{month}\{original}" spellCheck={false} onChange={(event) => patch({ unaccepted: event.target.value || null })} />
                {error('unaccepted')}
              </>
            )}
          </Field>
          <p className="text-xs text-muted-foreground sm:col-span-2">{t('edit.filingPlaceholders')}</p>
        </div>
      )}
    </div>
  )
}

function SourcesNote({ t, declared, configured }: { t: Translate; declared: string[]; configured: string[] }) {
  if (declared.length === 0) return null
  return (
    <section className="grid gap-1 rounded-md bg-muted/40 p-3 text-sm">
      <h3 className="font-medium">{t('edit.sources')}</h3>
      <p className="text-muted-foreground">{t('edit.sourcesHelp', { sources: declared.join(', ') })}</p>
      <p className="text-muted-foreground">
        {configured.length > 0 ? t('edit.sourcesConfigured', { sources: configured.join(', ') }) : t('edit.sourcesNone')}
      </p>
    </section>
  )
}

const FILE_TONE = { accepted: 'success', pending: 'warning', rejected: 'neutral', error: 'destructive' } as const

function FilesDialog({ connector, onClose }: { connector: Connector; onClose: () => void }) {
  const t = useModuleTranslation(CONNECTORS_KEY)
  const formatting = useRecordFormatting()
  const files = useConnectorFiles(connector.id)
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{t('files.title', { name: connector.name })}</DialogTitle>
          <DialogDescription>{t('files.description')}</DialogDescription>
        </DialogHeader>
        {files.isPending ? (
          <Skeleton className="h-32 w-full" />
        ) : files.isError ? (
          <ErrorState onRetry={() => void files.refetch()} />
        ) : files.data.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('files.empty')}</p>
        ) : (
          <ul className="grid gap-1.5">
            {files.data.map((file) => (
              <li key={file.id} className="grid gap-0.5 rounded-md border px-3 py-2">
                <span className="flex min-w-0 items-center gap-2">
                  <span className="truncate text-sm font-medium">{file.relative_path}</span>
                  <Badge tone={FILE_TONE[file.status as keyof typeof FILE_TONE] ?? 'neutral'}>
                    {t(`files.status.${file.status}`, { defaultValue: file.status })}
                  </Badge>
                </span>
                <span className="truncate text-xs text-muted-foreground">
                  {[formatDateTime(file.received_at, formatting), file.message].filter(Boolean).join(' · ')}
                </span>
                {file.filing_status && (
                  <span className={`truncate text-xs ${file.filing_status === 'failed' || file.filing_status === 'skipped' ? 'text-destructive' : 'text-muted-foreground'}`}>
                    {t(`files.filing.${file.filing_status}`, { defaultValue: file.filing_status, path: file.filing_path ?? '', reason: file.filing_message ?? '' })}
                  </span>
                )}
              </li>
            ))}
          </ul>
        )}
        <DialogFooter>
          <Button onClick={onClose}>{t('files.close')}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
