import type { TeamReference } from '@/features/records/api'
import type { PermissionDefinition, RecordScope, Role } from '../api'

export interface TeamOption {
  team: TeamReference
  depth: number
}

export function teamOptions(teams: TeamReference[]): TeamOption[] {
  const known = new Set(teams.map((team) => team.id))
  const children = new Map<string | null, TeamReference[]>()
  for (const team of teams) {
    const parent = team.parent_id && known.has(team.parent_id) ? team.parent_id : null
    children.set(parent, [...(children.get(parent) ?? []), team])
  }
  const options: TeamOption[] = []
  const visit = (parent: string | null, depth: number) => {
    const level = [...(children.get(parent) ?? [])].sort((left, right) => left.name.localeCompare(right.name))
    for (const team of level) {
      options.push({ team, depth })
      visit(team.id, depth + 1)
    }
  }
  visit(null, 0)
  return options
}

export function isAdminRole(role: Role): boolean {
  return role.is_system && role.key === 'admin'
}

const SCOPE_RANK: Record<RecordScope, number> = { own: 1, team: 2, organization: 3 }

export interface AccessReach {
  main: 'admin' | 'none' | RecordScope
  wider: { scope: Exclude<RecordScope, 'own'>; count: number } | null
}

export function accessReach(roles: Role[], catalog: PermissionDefinition[]): AccessReach {
  if (roles.some(isAdminRole)) return { main: 'admin', wider: null }
  const recordScoped = new Set(catalog.filter((definition) => definition.record_scoped).map((definition) => definition.permission))
  const held = new Map<string, RecordScope>()
  for (const role of roles) {
    for (const grant of role.permissions) {
      if (!recordScoped.has(grant.permission)) continue
      const current = held.get(grant.permission)
      if (!current || SCOPE_RANK[grant.scope] > SCOPE_RANK[current]) held.set(grant.permission, grant.scope)
    }
  }
  if (held.size === 0) return { main: 'none', wider: null }
  const counts = new Map<RecordScope, number>()
  for (const scope of held.values()) counts.set(scope, (counts.get(scope) ?? 0) + 1)
  const main = [...counts.entries()].sort(
    ([leftScope, left], [rightScope, right]) => right - left || SCOPE_RANK[rightScope] - SCOPE_RANK[leftScope],
  )[0][0]
  const beyond = [...held.values()].filter((scope) => SCOPE_RANK[scope] > SCOPE_RANK[main])
  if (beyond.length === 0) return { main, wider: null }
  const widest = beyond.some((scope) => scope === 'organization') ? 'organization' : 'team'
  return { main, wider: { scope: widest, count: beyond.length } }
}

export function hasSubteams(teams: TeamReference[], selected: string[]): boolean {
  return teams.some((team) => team.parent_id !== null && selected.includes(team.parent_id))
}
