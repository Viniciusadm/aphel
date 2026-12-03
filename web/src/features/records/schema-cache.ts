import { readStorage, writeStorage } from '@/lib/storage'
import type { FieldSchema } from './types'

const PREFIX = 'aphel.list-schema.'

export function readCachedSchema(recordType: string): FieldSchema | null {
  try {
    const stored = JSON.parse(readStorage(PREFIX + recordType) ?? 'null') as FieldSchema | null
    return stored && Array.isArray(stored.fields) && Array.isArray(stored.operators) ? stored : null
  } catch {
    return null
  }
}

export function writeCachedSchema(schema: FieldSchema): void {
  writeStorage(PREFIX + schema.record_type, JSON.stringify(schema))
}

const ROWS_PREFIX = 'aphel.list-rows.'

export function readCachedRowCount(recordType: string): number | null {
  const value = Number(readStorage(ROWS_PREFIX + recordType))
  return readStorage(ROWS_PREFIX + recordType) !== null && Number.isInteger(value) && value >= 0 ? value : null
}

export function writeCachedRowCount(recordType: string, count: number): void {
  writeStorage(ROWS_PREFIX + recordType, String(count))
}

const COLUMNS_PREFIX = 'aphel.list-cells.'

export function readCachedColumnWidths(recordType: string): Record<string, number> {
  try {
    const stored: unknown = JSON.parse(readStorage(COLUMNS_PREFIX + recordType) ?? '{}')
    return stored && typeof stored === 'object' ? (stored as Record<string, number>) : {}
  } catch {
    return {}
  }
}

export function writeCachedColumnWidths(recordType: string, widths: Record<string, number>): void {
  writeStorage(COLUMNS_PREFIX + recordType, JSON.stringify({ ...readCachedColumnWidths(recordType), ...widths }))
}
