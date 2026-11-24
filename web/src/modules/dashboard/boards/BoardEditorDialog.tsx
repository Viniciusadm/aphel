import { FieldError as SharedFieldError } from '@/components/ui/field-error'
import { Loader2, Plus, Trash2, X } from 'lucide-react'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { notifyError } from '@/components/feedback'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { useSession } from '@/app/session/session-context'
import { fieldViolations, isApiError } from '@/api'
import { PERIOD_PRESETS, deviceActive, useDashboardSubjects, useDevices, useWidgetCatalog, type PeriodPreset, type WidgetSize } from '@/sdk'
import { boardsApi, newId, type Board, type BoardPage, type BoardRequest } from './api'

const SIZES: WidgetSize[] = ['small', 'medium', 'large']
const SETTINGS_MANAGE = 'settings.manage'

function emptyBoard(): BoardRequest {
  return {
    name: '',
    team_id: null,
    period: { preset: 'today', from: null, to: null },
    pages: [{ id: newId('p'), title: '', widgets: [] }],
    rotation_seconds: 30,
    refresh_seconds: 60,
    devices: [],
  }
}

function requestOf(board: Board): BoardRequest {
  return {
    name: board.name,
    team_id: board.team_id ?? null,
    period: board.period,
    pages: board.pages,
    rotation_seconds: board.rotation_seconds,
    refresh_seconds: board.refresh_seconds,
    devices: board.devices,
  }
}

interface BoardEditorDialogProps {
  board: Board | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onSaved: (board: Board) => void
}

export function BoardEditorDialog({ board, open, onOpenChange, onSaved }: BoardEditorDialogProps) {
  const { t } = useTranslation('dashboard')
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{board ? t('boards.editTitle') : t('boards.newTitle')}</DialogTitle>
          <DialogDescription>{t('boards.editorHelp')}</DialogDescription>
        </DialogHeader>
        {open && <BoardForm board={board} onCancel={() => onOpenChange(false)} onSaved={onSaved} />}
      </DialogContent>
    </Dialog>
  )
}

function BoardForm({ board, onCancel, onSaved }: { board: Board | null; onCancel: () => void; onSaved: (board: Board) => void }) {
  const { t } = useTranslation('dashboard')
  const formId = useId()
  const { hasPermission } = useSession()
  const catalog = useWidgetCatalog()
  const subjects = useDashboardSubjects()
  const devices = useDevices(hasPermission(SETTINGS_MANAGE))
  const [value, setValue] = useState<BoardRequest>(() => (board ? requestOf(board) : emptyBoard()))
  const [saving, setSaving] = useState(false)
  const [errors, setErrors] = useState<Record<string, string>>({})

  const update = (patch: Partial<BoardRequest>) => setValue((current) => ({ ...current, ...patch }))
  const updatePage = (pageId: string, patch: Partial<BoardPage>) =>
    update({ pages: value.pages.map((page) => (page.id === pageId ? { ...page, ...patch } : page)) })
  const descriptor = (key: string) => catalog.data?.find((item) => item.key === key)

  const save = async () => {
    setSaving(true)
    setErrors({})
    try {
      const saved = board ? await boardsApi.update(board.id, value) : await boardsApi.create(value)
      onSaved(saved)
    } catch (error) {
      const violations = isApiError(error) ? fieldViolations(error.details) : []
      if (violations.length > 0) {
        setErrors(Object.fromEntries(violations.map((violation) => [violation.field, violation.message])))
      } else {
        notifyError(error)
      }
    } finally {
      setSaving(false)
    }
  }

  const error = (key: string) => errors[key] && <SharedFieldError>{errors[key]}</SharedFieldError>
  const pageErrors = Object.entries(errors).filter(([key]) => key.startsWith('pages'))

  return (
    <form
      id={formId}
      className="grid gap-4"
      noValidate
      onSubmit={(event) => {
        event.preventDefault()
        void save()
      }}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('boards.name')}>
          {(control) => (
            <>
              <Input {...control} value={value.name} maxLength={120} autoFocus placeholder={t('boards.namePlaceholder')} onChange={(event) => update({ name: event.target.value })} />
              {error('name')}
            </>
          )}
        </Field>
        <Field label={t('boards.team')} description={t('boards.teamHelp')}>
          {(control) => (
            <>
              <NativeSelect {...control} value={value.team_id ?? ''} onValueChange={(team) => update({ team_id: team || null })}>
                <option value="">{t('boards.allTeams')}</option>
                {subjects.data?.teams.map((team) => (
                  <option key={team.id} value={team.id}>
                    {team.name}
                  </option>
                ))}
              </NativeSelect>
              {error('team_id')}
            </>
          )}
        </Field>
        <Field label={t('boards.period')}>
          {(control) => (
            <NativeSelect
              {...control}
              value={value.period.preset}
              onValueChange={(preset) => update({ period: { preset: preset as PeriodPreset, from: null, to: null } })}
            >
              {PERIOD_PRESETS.filter((preset) => preset !== 'custom').map((preset) => (
                <option key={preset} value={preset}>
                  {t(`period.presets.${preset}`)}
                </option>
              ))}
            </NativeSelect>
          )}
        </Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label={t('boards.rotation')}>
            {(control) => (
              <>
                <Input {...control} type="number" inputMode="numeric" min={5} max={3600} value={value.rotation_seconds} onChange={(event) => update({ rotation_seconds: Number(event.target.value) })} />
                {error('rotation_seconds')}
              </>
            )}
          </Field>
          <Field label={t('boards.refresh')}>
            {(control) => (
              <>
                <Input {...control} type="number" inputMode="numeric" min={10} max={3600} value={value.refresh_seconds} onChange={(event) => update({ refresh_seconds: Number(event.target.value) })} />
                {error('refresh_seconds')}
              </>
            )}
          </Field>
        </div>
      </div>

      <fieldset className="grid gap-3">
        <legend className="mb-1 text-sm font-medium">{t('boards.pages')}</legend>
        {value.pages.map((page, pageIndex) => (
          <div key={page.id} className="grid gap-2 rounded-md border p-3">
            <div className="flex items-end gap-2">
              <Field label={t('boards.pageTitle', { number: pageIndex + 1 })} className="flex-1">
                {(control) => (
                  <Input {...control} value={page.title ?? ''} maxLength={80} placeholder={t('boards.pageTitlePlaceholder')} onChange={(event) => updatePage(page.id, { title: event.target.value })} />
                )}
              </Field>
              {value.pages.length > 1 && (
                <Button type="button" size="icon" variant="ghost" aria-label={t('boards.removePage')} onClick={() => update({ pages: value.pages.filter((item) => item.id !== page.id) })}>
                  <Trash2 />
                </Button>
              )}
            </div>
            <ul className="grid gap-1.5">
              {page.widgets.map((widget) => {
                const info = descriptor(widget.key)
                return (
                  <li key={widget.id} className="flex flex-wrap items-center gap-2 rounded-md bg-muted/40 px-2 py-1.5">
                    <span className="min-w-0 flex-1 truncate text-sm">{info?.title ?? widget.key}</span>
                    {info?.display_safe && <Badge tone="success">{t('boards.safe')}</Badge>}
                    <NativeSelect
                      aria-label={t('boards.size')}
                      className="w-32"
                      value={widget.size}
                      onValueChange={(size) =>
                        updatePage(page.id, {
                          widgets: page.widgets.map((item) => (item.id === widget.id ? { ...item, size: size as WidgetSize } : item)),
                        })
                      }
                    >
                      {SIZES.map((size) => (
                        <option key={size} value={size}>
                          {t(`sizes.${size}`)}
                        </option>
                      ))}
                    </NativeSelect>
                    <Button type="button" size="icon" variant="ghost" aria-label={t('boards.removeWidget')} onClick={() => updatePage(page.id, { widgets: page.widgets.filter((item) => item.id !== widget.id) })}>
                      <X />
                    </Button>
                  </li>
                )
              })}
            </ul>
            <NativeSelect
              aria-label={t('boards.addWidget')}
              value=""
              onValueChange={(key) => {
                const info = descriptor(key)
                if (!info) return
                updatePage(page.id, {
                  widgets: [...page.widgets, { id: newId('w'), key, size: info.default_size, settings: info.default_settings }],
                })
              }}
            >
              <option value="">{t('boards.addWidget')}</option>
              {catalog.data?.map((item) => (
                <option key={item.key} value={item.key}>
                  {item.display_safe ? `${item.title} · ${t('boards.safe')}` : item.title}
                </option>
              ))}
            </NativeSelect>
          </div>
        ))}
        {pageErrors.length > 0 && <SharedFieldError>{pageErrors[0][1]}</SharedFieldError>}
        <Button type="button" variant="outline" size="sm" className="justify-self-start" onClick={() => update({ pages: [...value.pages, { id: newId('p'), title: '', widgets: [] }] })}>
          <Plus aria-hidden="true" />
          {t('boards.addPage')}
        </Button>
      </fieldset>

      {hasPermission(SETTINGS_MANAGE) && (
        <fieldset className="grid gap-2">
          <legend className="mb-1 text-sm font-medium">{t('boards.devices')}</legend>
          <p className="text-xs text-muted-foreground">{t('boards.devicesHelp')}</p>
          {(devices.data ?? []).filter((device) => deviceActive(device)).length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('boards.noDevices')}</p>
          ) : (
            (devices.data ?? [])
              .filter((device) => deviceActive(device))
              .map((device) => (
                <label key={device.id} className="flex items-center gap-2 text-sm">
                  <Checkbox
                    checked={value.devices?.includes(device.id) ?? false}
                    onCheckedChange={(checked) =>
                      update({
                        devices: checked === true ? [...(value.devices ?? []), device.id] : (value.devices ?? []).filter((id) => id !== device.id),
                      })
                    }
                  />
                  {device.name}
                </label>
              ))
          )}
          {error('devices')}
        </fieldset>
      )}

      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          {t('actions.cancel')}
        </Button>
        <Button type="submit" disabled={saving}>
          {saving && <Loader2 className="animate-spin" aria-hidden="true" />}
          {t('actions.save')}
        </Button>
      </DialogFooter>
    </form>
  )
}
