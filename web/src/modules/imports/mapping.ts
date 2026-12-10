import { localizeViolationMessage } from '@/api/violations'
import type {DuplicateKey, ImportJob, ImportOptions, ImportTarget} from '@/sdk'

type DeclaredJob = ImportJob & { duplicate_keys?: DuplicateKey[] }
type DeclaredTarget = ImportTarget & { multiple?: boolean; satisfied_by?: string | null }

export function duplicateKeysFor(job: DeclaredJob): DuplicateKey[] {
  return job.duplicate_keys?.length ? job.duplicate_keys : ['none']
}

export function acceptsMultiple(target: DeclaredTarget): boolean {
  return target.multiple === true
}

export function supportsReferenceCreation(targets: ImportTarget[]): boolean {
  return targets.some((target) => target.can_create_reference)
}

export function updatesExisting(options: ImportOptions): boolean {
  return options.duplicate_key !== 'none' && options.duplicate_strategy === 'update'
}

export function missingRequired(targets: DeclaredTarget[], mapping: (string | null)[], options: ImportOptions): ImportTarget[] {
  if (updatesExisting(options)) return []
  const mapped = new Set(mapping.filter((key): key is string => Boolean(key)))
  return targets.filter((target) => {
    if (!target.required || mapped.has(target.key)) return false
    return !(target.satisfied_by && mapped.has(target.satisfied_by))
  })
}

export function delimiterLabel(delimiter: string): string {
  return delimiter === '\\t' ? 'TAB' : delimiter
}


export interface ImportRowError {
  field?: string | null
  column?: string | null
  message: string
}

export interface ImportRowReport {
  row_index: number
  errors: ImportRowError[]
}

export function describeError(error: ImportRowError): string {
  const where = error.column ?? error.field
  const message = localizeViolationMessage(error.message)
  return where ? `${where}: ${message}` : message
}

export function processedRows(job: ImportJob): number {
  const { imported, updated, skipped, failed } = job.totals
  return imported + updated + skipped + failed
}
