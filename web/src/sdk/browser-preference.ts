import { useCallback, useState } from 'react'
import { useSession } from '@/app/session/session-context'
import { readStorage, writeStorage } from '@/lib/storage'

const PREFIX = 'aphel.pref.'

function storageKey(userId: string, key: string): string {
  return `${PREFIX}${userId}.${key}`
}

function allowedValue<T extends string>(raw: string | null, fallback: T, allowed: readonly T[]): T {
  return raw !== null && (allowed as readonly string[]).includes(raw) ? (raw as T) : fallback
}

export function useBrowserPreference<T extends string>(key: string, fallback: T, allowed: readonly T[]): [T, (next: T) => void] {
  const { me } = useSession()
  const scoped = storageKey(me.user.id, key)
  const [value, setValue] = useState<T>(() => allowedValue(readStorage(scoped), fallback, allowed))
  const update = useCallback(
    (next: T) => {
      if (!(allowed as readonly string[]).includes(next)) return
      setValue(next)
      writeStorage(scoped, next)
    },
    [allowed, scoped],
  )
  return [value, update]
}
