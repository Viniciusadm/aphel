import { FieldError as SharedFieldError } from '@/components/ui/field-error'
import { MonitorSmartphone, Plus, RefreshCw } from 'lucide-react'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ConfirmDialog, notifyError, notifySuccess } from '@/components/feedback'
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
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Page } from '@/components/ui/page'
import { PageHeader } from '@/components/ui/page-header'
import { PageShapeSkeleton } from '@/components/feedback'
import { Skeleton } from '@/components/ui/skeleton'
import { formatDateTime, useRecordFormatting } from '@/features/records/formatting'
import { groupScopes, useApiTokenScopes } from '@/features/settings/api-tokens/api'
import { appUrl, devicesApi, useDevices, useInvalidateDevices, type Device, type DevicePairing } from '@/sdk'

const TV_PATH = '/tv'

type DeviceStatus = 'active' | 'pending' | 'revoked' | 'expired'

function statusOf(device: Device, now = new Date()): DeviceStatus {
  if (device.revoked_at) return 'revoked'
  if (device.expires_at && new Date(device.expires_at) <= now) return 'expired'
  if (!device.last_used_at && device.pairing_expires_at) return 'pending'
  return 'active'
}

const STATUS_TONE: Record<DeviceStatus, 'success' | 'warning' | 'neutral'> = {
  active: 'success',
  pending: 'warning',
  revoked: 'neutral',
  expired: 'neutral',
}

export function DevicesPage() {
  const { t } = useTranslation('devices')
  const devices = useDevices()
  const invalidate = useInvalidateDevices()
  const [creating, setCreating] = useState(false)
  const [pairing, setPairing] = useState<DevicePairing | null>(null)
  const [revoking, setRevoking] = useState<Device | null>(null)

  const newCode = async (device: Device) => {
    try {
      setPairing(await devicesApi.pairingCode(device.id))
      await invalidate()
    } catch (error) {
      notifyError(error)
    }
  }

  return (
    <Page>
      <PageHeader
        title={t('title')}
        description={t('description')}
        actions={
          <Button size="sm" onClick={() => setCreating(true)}>
            <Plus aria-hidden="true" />
            {t('new')}
          </Button>
        }
      />
      {devices.isPending ? (
        <PageShapeSkeleton>
          <div className="grid gap-2" aria-busy="true">
            <Skeleton className="h-16 w-full" />
            <Skeleton className="h-16 w-full" />
          </div>
        </PageShapeSkeleton>
      ) : devices.isError ? (
        <ErrorState onRetry={() => void devices.refetch()} />
      ) : devices.data.length === 0 ? (
        <EmptyState icon={MonitorSmartphone} title={t('emptyTitle')} description={t('emptyDescription')} />
      ) : (
        <ul className="grid gap-2" aria-label={t('title')}>
          {devices.data.map((device) => (
            <DeviceRow
              key={device.id}
              device={device}
              onNewCode={() => void newCode(device)}
              onRevoke={() => setRevoking(device)}
            />
          ))}
        </ul>
      )}
      <Dialog
        open={creating || pairing !== null}
        onOpenChange={(open) => {
          if (!open) {
            setCreating(false)
            setPairing(null)
          }
        }}
      >
        <DialogContent>
          {pairing ? (
            <PairingCode pairing={pairing} onClose={() => setPairing(null)} />
          ) : (
            <CreateDeviceForm
              onCancel={() => setCreating(false)}
              onCreated={(created) => {
                setCreating(false)
                setPairing(created)
                void invalidate()
              }}
            />
          )}
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        open={revoking !== null}
        onOpenChange={(open) => !open && setRevoking(null)}
        title={t('revokeTitle')}
        description={t('revokeDescription', { name: revoking?.name ?? '' })}
        confirmLabel={t('revokeConfirm')}
        variant="destructive"
        onConfirm={async () => {
          if (!revoking) return
          await devicesApi.revoke(revoking.id)
          await invalidate()
          notifySuccess(t('revoked'))
        }}
      />
    </Page>
  )
}

function DeviceRow({ device, onNewCode, onRevoke }: { device: Device; onNewCode: () => void; onRevoke: () => void }) {
  const { t } = useTranslation('devices')
  const formatting = useRecordFormatting()
  const status = statusOf(device)
  const live = status === 'active' || status === 'pending'
  return (
    <li className="flex flex-wrap items-center gap-3 rounded-md border px-3 py-2">
      <MonitorSmartphone className="size-5 shrink-0 text-muted-foreground" aria-hidden="true" />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <span className="flex min-w-0 items-center gap-2">
          <span className="truncate font-medium">{device.name}</span>
          <Badge tone={STATUS_TONE[status]}>{t(`status.${status}`)}</Badge>
        </span>
        <span className="truncate text-xs text-muted-foreground">
          {t('lastUsed')}: {device.last_used_at ? formatDateTime(device.last_used_at, formatting) : t('neverUsed')}
        </span>
      </div>
      {live && (
        <div className="flex gap-2">
          <Button size="sm" variant="outline" onClick={onNewCode}>
            <RefreshCw aria-hidden="true" />
            {t('newCode')}
          </Button>
          <Button size="sm" variant="ghost" onClick={onRevoke}>
            {t('revoke')}
          </Button>
        </div>
      )}
    </li>
  )
}

function PairingCode({ pairing, onClose }: { pairing: DevicePairing; onClose: () => void }) {
  const { t } = useTranslation('devices')
  return (
    <>
      <DialogHeader>
        <DialogTitle>{t('codeTitle')}</DialogTitle>
        <DialogDescription>{t('codeDescription', { url: appUrl(TV_PATH) })}</DialogDescription>
      </DialogHeader>
      <p className="py-4 text-center font-mono text-4xl font-semibold tracking-widest" aria-live="polite">
        {pairing.pairing_code}
      </p>
      <DialogFooter>
        <Button onClick={onClose}>{t('codeDone')}</Button>
      </DialogFooter>
    </>
  )
}

function CreateDeviceForm({ onCancel, onCreated }: { onCancel: () => void; onCreated: (pairing: DevicePairing) => void }) {
  const { t } = useTranslation('devices')
  const { t: tTokens } = useTranslation('api-tokens')
  const formId = useId()
  const scopes = useApiTokenScopes()
  const [name, setName] = useState('')
  const [selected, setSelected] = useState<string[]>([])
  const [saving, setSaving] = useState(false)
  const [nameError, setNameError] = useState<string | null>(null)
  const [scopesError, setScopesError] = useState<string | null>(null)

  const submit = async () => {
    const trimmed = name.trim()
    setNameError(trimmed ? null : t('nameRequired'))
    setScopesError(selected.length > 0 ? null : t('scopesRequired'))
    if (!trimmed || selected.length === 0) return
    setSaving(true)
    try {
      onCreated(await devicesApi.create({ name: trimmed, scopes: selected, expires_at: null }))
    } catch (error) {
      notifyError(error)
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>{t('new')}</DialogTitle>
        <DialogDescription>{t('description')}</DialogDescription>
      </DialogHeader>
      <form
        id={formId}
        className="grid gap-4"
        noValidate
        onSubmit={(event) => {
          event.preventDefault()
          void submit()
        }}
      >
        <Field label={t('name')}>
          {(control) => (
            <>
              <Input
                {...control}
                value={name}
                maxLength={100}
                autoFocus
                placeholder={t('namePlaceholder')}
                aria-invalid={nameError ? true : undefined}
                onChange={(event) => {
                  setName(event.target.value)
                  setNameError(null)
                }}
              />
              {nameError && <SharedFieldError>{nameError}</SharedFieldError>}
            </>
          )}
        </Field>
        <fieldset className="grid gap-2">
          <legend className="mb-1 text-sm font-medium">{t('access')}</legend>
          <p className="text-xs text-muted-foreground">{t('accessHelp')}</p>
          {scopes.isPending ? (
            <Skeleton className="h-24 w-full" />
          ) : scopes.isError ? (
            <ErrorState onRetry={() => void scopes.refetch()} />
          ) : (
            <div className="grid max-h-64 gap-1 overflow-y-auto rounded-md border p-2">
              {groupScopes(scopes.data)
                .filter((group) => group.read)
                .map((group) => (
                  <label key={group.resource} className="flex items-center gap-2 py-1 text-sm">
                    <Checkbox
                      checked={selected.includes(group.read!.scope)}
                      onCheckedChange={(checked) => {
                        setScopesError(null)
                        setSelected((current) =>
                          checked === true
                            ? [...current, group.read!.scope]
                            : current.filter((scope) => scope !== group.read!.scope),
                        )
                      }}
                    />
                    {tTokens(`resources.${group.resource}`, { defaultValue: group.resource })}
                  </label>
                ))}
            </div>
          )}
          {scopesError && <SharedFieldError>{scopesError}</SharedFieldError>}
        </fieldset>
      </form>
      <DialogFooter>
        <Button variant="outline" onClick={onCancel}>
          {tTokens('form.cancel')}
        </Button>
        <Button type="submit" form={formId} disabled={saving}>
          {t('create')}
        </Button>
      </DialogFooter>
    </>
  )
}
