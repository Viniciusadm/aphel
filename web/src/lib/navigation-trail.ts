import { useEffect, useRef, useSyncExternalStore, type RefObject } from 'react'
import { useLocation } from 'react-router'

interface TrailEntry {
  path: string
  pathname: string
  prev?: string
}

const STORAGE_KEY = 'aphel.navigation-trail'
const MAX_ENTRIES = 200
const INITIAL_KEY = 'default'

interface TrailState {
  entries: Record<string, TrailEntry>
  titles: Record<string, string>
  order: string[]
  current?: string
}

function load(): TrailState {
  try {
    const stored = JSON.parse(window.sessionStorage.getItem(STORAGE_KEY) ?? 'null') as TrailState | null
    if (stored && typeof stored === 'object' && stored.entries && stored.titles && Array.isArray(stored.order)) return stored
  } catch {
    return { entries: {}, titles: {}, order: [] }
  }
  return { entries: {}, titles: {}, order: [] }
}

let state: TrailState | null = null
let version = 0
const listeners = new Set<() => void>()

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

function snapshot() {
  return version
}

function changed() {
  version += 1
  for (const listener of listeners) listener()
}

function trail(): TrailState {
  state ??= load()
  return state
}

function persist() {
  const current = trail()
  while (current.order.length > MAX_ENTRIES) {
    const dropped = current.order.shift()
    if (dropped) {
      delete current.entries[dropped]
      delete current.titles[dropped]
    }
  }
  try {
    window.sessionStorage.setItem(STORAGE_KEY, JSON.stringify(current))
  } catch {
    return
  }
}

export function recordLocation(key: string, pathname: string, search: string) {
  const current = trail()
  const path = `${pathname}${search}`
  const known = current.entries[key]
  if (known && known.pathname !== pathname) {
    delete current.entries[key]
    delete current.titles[key]
  }
  if (key === INITIAL_KEY && !current.entries[key]) {
    current.entries[key] = { path, pathname }
    current.order.push(key)
  } else if (!current.entries[key]) {
    let ancestor = current.current
    let steps = 0
    while (ancestor && current.entries[ancestor] && current.entries[ancestor].pathname !== pathname && steps < MAX_ENTRIES) {
      ancestor = current.entries[ancestor].prev
      steps += 1
    }
    const returning = ancestor ? current.entries[ancestor] : undefined
    current.entries[key] = {
      path,
      pathname,
      prev: returning ? returning.prev : current.current,
    }
    if (returning && ancestor && current.titles[ancestor]) current.titles[key] = current.titles[ancestor]
    current.order.push(key)
  }
  current.current = key
  persist()
  changed()
}

export function recordTitle(key: string, title: string) {
  const current = trail()
  if (current.titles[key] === title) return
  current.titles[key] = title
  persist()
  changed()
}

export interface PreviousPage {
  path: string
  pathname: string
  title?: string
}

export function previousPage(key: string): PreviousPage | undefined {
  const current = trail()
  const prev = current.entries[key]?.prev
  const entry = prev ? current.entries[prev] : undefined
  if (!prev || !entry) return undefined
  return { path: entry.path, pathname: entry.pathname, title: current.titles[prev] }
}

export function useNavigationTrail() {
  const location = useLocation()
  useEffect(() => {
    recordLocation(location.key, location.pathname, location.search)
  }, [location.key, location.pathname, location.search])
}

export function usePageTitle(heading: RefObject<HTMLElement | null>, enabled: boolean) {
  const location = useLocation()
  const recorded = useRef('')
  useEffect(() => {
    const element = heading.current?.querySelector('h1, h2') ?? heading.current
    const text = element?.textContent?.replace(/\s+/g, ' ').trim()
    const title = `${location.key} ${text}`
    if (!enabled || !text || recorded.current === title) return
    recorded.current = title
    recordTitle(location.key, text)
  })
}

export function useReturnLink<T extends { to: string; label?: string }>(back: T | undefined, backTo: (page: string) => string): T | undefined {
  const location = useLocation()
  useSyncExternalStore(subscribe, snapshot, snapshot)
  if (!back) return back
  const previous = previousPage(location.key)
  if (!previous || previous.pathname === location.pathname) return back
  const fallbackPath = back.to.split(/[?#]/)[0]
  if (previous.pathname === fallbackPath || !previous.title) return { ...back, to: previous.pathname === fallbackPath ? previous.path : back.to }
  return { ...back, to: previous.path, label: backTo(previous.title) }
}
