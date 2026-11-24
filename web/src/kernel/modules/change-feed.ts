import { useEffect, useRef } from 'react'
import { API_BASE_URL } from '@/api'

export interface RecordChange {
  seq: number
  event_type: string
  record_type: string | null
  record_id: string | null
  fields: string[]
  occurred_at: string
}

export type PluginChange = RecordChange

export interface ChangeFeedOptions {
  enabled?: boolean
  since?: number
  onReset?: () => void
}

function useChangeStream(
  url: string,
  onChange: (change: RecordChange) => void,
  enabled: boolean,
  onReset?: () => void,
) {
  const handlers = useRef({ onChange, onReset })
  useEffect(() => {
    handlers.current = { onChange, onReset }
  })
  useEffect(() => {
    if (!enabled || typeof EventSource === 'undefined') return
    const source = new EventSource(url, { withCredentials: true })
    const handleChange = (event: MessageEvent<string>) => {
      try {
        handlers.current.onChange(JSON.parse(event.data) as RecordChange)
      } catch {
        handlers.current.onReset?.()
      }
    }
    const handleReset = () => handlers.current.onReset?.()
    source.addEventListener('change', handleChange)
    source.addEventListener('reset', handleReset)
    return () => {
      source.removeEventListener('change', handleChange)
      source.removeEventListener('reset', handleReset)
      source.close()
    }
  }, [url, enabled])
}

export function useChangeFeed(
  pluginKey: string,
  onChange: (change: PluginChange) => void,
  { enabled = true, since = 0, onReset }: ChangeFeedOptions = {},
) {
  useChangeStream(
    `${API_BASE_URL}/v1/wasm-runtime/${encodeURIComponent(pluginKey)}/changes/stream?since=${since}`,
    onChange,
    enabled,
    onReset,
  )
}

export const ALL_EVENTS = 'all'

export function useEventChanges(
  eventPrefixes: readonly string[] | typeof ALL_EVENTS,
  onChange: (change: RecordChange) => void,
  { enabled = true, onReset }: Omit<ChangeFeedOptions, 'since'> = {},
) {
  const all = eventPrefixes === ALL_EVENTS
  const prefixes = all ? '' : [...eventPrefixes].sort().join(',')
  useChangeStream(
    all ? `${API_BASE_URL}/v1/changes/stream` : `${API_BASE_URL}/v1/changes/stream?events=${encodeURIComponent(prefixes)}`,
    onChange,
    enabled && (all || prefixes !== ''),
    onReset,
  )
}

export function useLiveInvalidation(
  eventPrefixes: readonly string[] | typeof ALL_EVENTS,
  invalidate: () => void,
  { enabled = true, delayMs = 400 }: { enabled?: boolean; delayMs?: number } = {},
) {
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const latest = useRef(invalidate)
  useEffect(() => {
    latest.current = invalidate
  })
  useEffect(
    () => () => {
      if (timer.current) clearTimeout(timer.current)
    },
    [],
  )
  const schedule = () => {
    if (timer.current) clearTimeout(timer.current)
    timer.current = setTimeout(() => latest.current(), delayMs)
  }
  useEventChanges(eventPrefixes, schedule, { enabled, onReset: schedule })
}

export function useRecordChanges(
  recordTypes: readonly string[],
  onChange: (change: RecordChange) => void,
  { enabled = true, onReset }: Omit<ChangeFeedOptions, 'since'> = {},
) {
  const types = [...recordTypes].sort().join(',')
  useChangeStream(
    `${API_BASE_URL}/v1/changes/stream?record_types=${encodeURIComponent(types)}`,
    onChange,
    enabled && types !== '',
    onReset,
  )
}
