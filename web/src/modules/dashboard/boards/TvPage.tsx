import { FieldError as SharedFieldError } from '@/components/ui/field-error'
import { MonitorSmartphone } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { isApiError } from '@/api'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { ErrorState } from '@/components/ui/error-state'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { devicesApi } from '@/sdk'
import { PublicModulesSync } from '@/kernel/modules/ModulesSync'
import { useBoards } from './api'
import { BoardDisplay } from './BoardDisplay'
import { Spinner } from '@/components/ui/spinner'

const SAVED_BOARD = 'aphel.tv.board'
const REFRESH_LIST_MS = 5 * 60 * 1000

function normalizeCode(value: string) {
  const letters = value.toUpperCase().replace(/[^A-Z0-9]/g, '').slice(0, 8)
  return letters.length > 4 ? `${letters.slice(0, 4)}-${letters.slice(4)}` : letters
}

function PairForm({ onPaired }: { onPaired: () => void }) {
  const { t } = useTranslation('dashboard')
  const [code, setCode] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [pairing, setPairing] = useState(false)
  const submit = async () => {
    setPairing(true)
    setError(null)
    try {
      await devicesApi.pair(code)
      onPaired()
    } catch (caught) {
      setError(isApiError(caught) && caught.status < 500 ? t('tv.invalidCode') : t('tv.failed'))
    } finally {
      setPairing(false)
    }
  }
  return (
    <main className="grid min-h-dvh place-items-center bg-background p-6">
      <form
        className="grid w-full max-w-sm gap-4 rounded-xl border bg-card p-6 shadow-xs"
        onSubmit={(event) => {
          event.preventDefault()
          void submit()
        }}
      >
        <div className="grid gap-1 text-center">
          <MonitorSmartphone className="mx-auto size-8 text-primary" aria-hidden="true" />
          <h1 className="text-xl font-semibold">{t('tv.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('tv.help')}</p>
        </div>
        <Field label={t('tv.code')}>
          {(control) => (
            <>
              <Input
                {...control}
                value={code}
                autoFocus
                autoComplete="off"
                inputMode="text"
                placeholder="XXXX-XXXX"
                className="text-center font-mono text-2xl tracking-widest"
                onChange={(event) => setCode(normalizeCode(event.target.value))}
              />
              {error && <SharedFieldError>{error}</SharedFieldError>}
            </>
          )}
        </Field>
        <Button type="submit" disabled={pairing || code.replace('-', '').length < 8}>
          {pairing && <Spinner />}
          {t('tv.pair')}
        </Button>
      </form>
    </main>
  )
}

export function TvPage() {
  return (
    <>
      <PublicModulesSync />
      <TvScreen />
    </>
  )
}

function TvScreen() {
  const { t } = useTranslation('dashboard')
  const boards = useBoards({ refreshMs: REFRESH_LIST_MS })
  const [chosen, setChosen] = useState<string | null>(() => localStorage.getItem(SAVED_BOARD))

  if (boards.isPending) return <main className="grid min-h-dvh place-items-center"><Spinner className="size-8" aria-label={t('tv.loading')} aria-hidden={false} role="status" /></main>
  if (boards.isError) {
    if (isApiError(boards.error) && boards.error.status === 401) return <PairForm onPaired={() => void boards.refetch()} />
    return <ErrorState onRetry={() => void boards.refetch()} />
  }
  const list = boards.data
  if (list.length === 0) {
    return (
      <main className="grid min-h-dvh place-items-center p-6">
        <div className="grid gap-4 text-center">
          <EmptyState icon={MonitorSmartphone} title={t('tv.noBoards')} description={t('tv.noBoardsHelp')} />
          <Button variant="outline" onClick={() => void devicesApi.forget().then(() => boards.refetch())}>
            {t('tv.forget')}
          </Button>
        </div>
      </main>
    )
  }
  const board = list.find((item) => item.id === chosen) ?? list[0]
  return (
    <>
      <BoardDisplay board={board} />
      {list.length > 1 && (
        <div className="fixed right-4 bottom-4 opacity-40 transition-opacity hover:opacity-100 focus-within:opacity-100">
          <NativeSelect
            aria-label={t('tv.chooseBoard')}
            value={board.id}
            onValueChange={(id) => {
              localStorage.setItem(SAVED_BOARD, id)
              setChosen(id)
            }}
          >
            {list.map((item) => (
              <option key={item.id} value={item.id}>
                {item.name}
              </option>
            ))}
          </NativeSelect>
        </div>
      )}
    </>
  )
}
