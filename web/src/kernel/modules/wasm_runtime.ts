import type { WebModule } from './define'

export interface PluginMenu {
  flat: boolean
  own_entities?: 'visible' | 'hidden' | null
}

interface WebPluginEntry {
  key: string
  name: string
  ui: boolean
  menu: PluginMenu
  role_homes?: Record<string, string>
  version: string
  entry: string | null
  style: string | null
  slots?: string[]
}

const PLUGINS_URL = '/api/v1/public/wasm-runtime'
const PLATFORM_URL = '/api/v1/public/platform'

let loaded: WebModule[] = []
let loadedUi: string | null = null
let failedNames: string[] = []
let menus: ReadonlyMap<string, PluginMenu> = new Map()
let roleHomes: ReadonlyMap<string, string> = new Map()
let names: ReadonlyMap<string, string> = new Map()
let slots: ReadonlyMap<string, ReadonlySet<string>> = new Map()
const warnedSlots = new Set<string>()
let managementAllowed = true

async function loadPlatformCapabilities(): Promise<void> {
  try {
    const response = await fetch(PLATFORM_URL, { headers: { Accept: 'application/json' } })
    if (!response.ok) return
    const body = (await response.json()) as { data: { plugin_management: boolean } }
    managementAllowed = body.data.plugin_management
  } catch (error) {
    console.error(error)
  }
}

function injectStyle(href: string) {
  const link = document.createElement('link')
  link.rel = 'stylesheet'
  link.href = href
  document.head.append(link)
}

async function importPlugin(plugin: WebPluginEntry): Promise<WebModule | null> {
  if (plugin.style) injectStyle(plugin.style)
  if (!plugin.entry) return null
  const imported = (await import(/* @vite-ignore */ plugin.entry)) as { default?: WebModule }
  if (!imported.default || imported.default.key !== plugin.key) {
    throw new Error(`plugin ${plugin.key} does not export its module as default`)
  }
  return imported.default
}

export async function loadWebPlugins(): Promise<void> {
  await loadPlatformCapabilities()
  try {
    const chosen = readUiChoice()
    const url = chosen ? `${PLUGINS_URL}?ui=${encodeURIComponent(chosen)}` : PLUGINS_URL
    const response = await fetch(url, { headers: { Accept: 'application/json' } })
    if (!response.ok) return
    const body = (await response.json()) as { data: WebPluginEntry[] }
    const results = await Promise.allSettled(body.data.map(importPlugin))
    const loadedMenus = new Map<string, PluginMenu>()
    const loadedHomes = new Map<string, string>()
    const loadedNames = new Map<string, string>()
    const loadedSlots = new Map<string, ReadonlySet<string>>()
    const failures: string[] = []
    loaded = results.flatMap((result, index) => {
      if (result.status === 'fulfilled') {
        loadedMenus.set(body.data[index].key, body.data[index].menu)
        loadedNames.set(body.data[index].key, body.data[index].name)
        loadedSlots.set(body.data[index].key, new Set(body.data[index].slots ?? []))
        for (const [role, path] of Object.entries(body.data[index].role_homes ?? {})) loadedHomes.set(role, path)
        return result.value ? [result.value] : []
      }
      console.error(result.reason)
      failures.push(body.data[index].name)
      return []
    })
    failedNames = failures
    loadedUi = response.headers.get('x-aphel-ui-plugin')
    menus = loadedMenus
    roleHomes = loadedHomes
    names = loadedNames
    slots = loadedSlots
  } catch (error) {
    console.error(error)
  }
}

export const UI_STORAGE_KEY = 'aphel.ui'

export function readUiChoice(): string | null {
  try {
    return window.localStorage.getItem(UI_STORAGE_KEY)
  } catch {
    return null
  }
}

export function writeUiChoice(value: string | null) {
  try {
    if (value) window.localStorage.setItem(UI_STORAGE_KEY, value)
    else window.localStorage.removeItem(UI_STORAGE_KEY)
  } catch {
    return
  }
}

export function loadedUiPlugin(): string | null {
  return loadedUi
}

export function pluginManagementAllowed(): boolean {
  return managementAllowed
}

export function webPlugins(): WebModule[] {
  return loaded
}

export function pluginMenus(): ReadonlyMap<string, PluginMenu> {
  return menus
}

export function failedWebPlugins(): string[] {
  return failedNames
}

export function pluginRoleHome(roleKey: string): string | undefined {
  return roleHomes.get(roleKey)
}

export function warnUndeclaredPluginSlot(name: string, contributor: string) {
  const owner = name.slice(0, name.indexOf('.'))
  const declared = slots.get(owner)
  if (!declared || declared.has(name) || owner === contributor || warnedSlots.has(name)) return
  warnedSlots.add(name)
  console.warn(`plugin ${contributor} contributes to slot ${name}, which plugin ${owner} does not declare in [[slots]]`)
}

export function pluginDisplayName(key: string): string {
  return names.get(key) ?? key
}
