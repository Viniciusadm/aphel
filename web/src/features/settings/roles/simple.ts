import type { PermissionDefinition, PermissionLevel, RecordScope } from '../api'
import { hasAdministrativeLabel } from '../lib/permissions'
import type { MatrixGroup, MatrixValue } from './matrix'

export type AreaLevel = 'none' | PermissionLevel | 'custom'

const LEVEL_RANK: Record<PermissionLevel, number> = { view: 1, edit: 2, manage: 3 }
const SCOPE_RANK: Record<RecordScope, number> = { own: 1, team: 2, organization: 3 }
const LEVELS: PermissionLevel[] = ['view', 'edit', 'manage']

export interface Area extends MatrixGroup {
  levels: PermissionLevel[]
}

function isStandalone(definition: PermissionDefinition): boolean {
  return !definition.record_scoped && hasAdministrativeLabel(definition.permission)
}

export function accessAreas(catalog: PermissionDefinition[]): Area[] {
  const areas: Area[] = []
  for (const definition of catalog) {
    if (isStandalone(definition)) continue
    const module = definition.module ?? definition.permission.split('.')[0] ?? definition.permission
    let area = areas.find((item) => item.module === module)
    if (!area) {
      area = { module, definitions: [], levels: [] }
      areas.push(area)
    }
    area.definitions.push(definition)
  }
  for (const area of areas) {
    area.levels = LEVELS.filter((level) => area.definitions.some((definition) => definition.level === level))
  }
  return areas
}

export function administrativeDefinitions(catalog: PermissionDefinition[]): PermissionDefinition[] {
  return catalog.filter(isStandalone)
}

function includedUpTo(definition: PermissionDefinition, level: 'none' | PermissionLevel): boolean {
  return level !== 'none' && LEVEL_RANK[definition.level] <= LEVEL_RANK[level]
}

export function areaLevel(area: Area, value: MatrixValue): AreaLevel {
  const granted = (definition: PermissionDefinition) => Boolean(value[definition.permission])
  for (const level of ['none', ...area.levels] as const) {
    if (area.definitions.every((definition) => granted(definition) === includedUpTo(definition, level))) return level
  }
  return 'custom'
}

export function applyAreaLevel(area: Area, value: MatrixValue, level: 'none' | PermissionLevel, scope: RecordScope): MatrixValue {
  const next = { ...value }
  for (const definition of area.definitions) {
    const granted = definition.record_scoped ? scope : 'organization'
    next[definition.permission] = includedUpTo(definition, level) ? (value[definition.permission] ?? granted) : null
  }
  return next
}

function recordGrants(value: MatrixValue, catalog: PermissionDefinition[]): RecordScope[] {
  return catalog
    .filter((definition) => definition.record_scoped)
    .flatMap((definition) => {
      const scope = value[definition.permission]
      return scope ? [scope] : []
    })
}

export function dominantScope(value: MatrixValue, catalog: PermissionDefinition[]): RecordScope {
  const counts = new Map<RecordScope, number>()
  for (const scope of recordGrants(value, catalog)) counts.set(scope, (counts.get(scope) ?? 0) + 1)
  const ranked = [...counts.entries()].sort(
    ([leftScope, left], [rightScope, right]) => right - left || SCOPE_RANK[rightScope] - SCOPE_RANK[leftScope],
  )
  return ranked[0]?.[0] ?? 'own'
}

export function scopeExceptions(value: MatrixValue, catalog: PermissionDefinition[], scope: RecordScope): number {
  return recordGrants(value, catalog).filter((granted) => granted !== scope).length
}

export function applyScope(
  value: MatrixValue,
  catalog: PermissionDefinition[],
  from: RecordScope,
  to: RecordScope,
): MatrixValue {
  const next = { ...value }
  for (const definition of catalog) {
    if (definition.record_scoped && next[definition.permission] === from) next[definition.permission] = to
  }
  return next
}
