import { useEffect, useSyncExternalStore } from 'react'

const listeners = new Set<() => void>()
let requests: { query: string }[] = []

function notify() {
  listeners.forEach((listener) => listener())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  const media = requests.map((request) => window.matchMedia(request.query))
  media.forEach((item) => item.addEventListener('change', listener))
  window.addEventListener('resize', listener)
  return () => {
    listeners.delete(listener)
    media.forEach((item) => item.removeEventListener('change', listener))
    window.removeEventListener('resize', listener)
  }
}

export function useCompactNavigation(query: string) {
  useEffect(() => {
    const request = { query }
    requests = [...requests, request]
    notify()
    return () => {
      requests = requests.filter((item) => item !== request)
      notify()
    }
  }, [query])
}

export function useNavigationCompacted(): boolean {
  return useSyncExternalStore(
    subscribe,
    () => requests.some((request) => window.matchMedia(request.query).matches),
    () => false,
  )
}
