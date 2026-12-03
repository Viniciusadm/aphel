import { useEffect } from 'react'
import { isApiError } from '@/api'
import { useOfflineFieldSchema, useOfflineRecord } from '@/pwa/offline/records'
import type { FieldSchema, RecordItem } from '../types'
import { writeCachedSchema } from '../schema-cache'
import { useRecordAccess } from './api'

export type RecordDetailData =
  | { status: 'loading' }
  | { status: 'not-found' }
  | { status: 'forbidden' }
  | { status: 'error'; retry: () => void }
  | { status: 'ready'; record: RecordItem; schema: FieldSchema }

export function useRecordDetailData(recordType: string, recordId: string): RecordDetailData {
  const schema = useOfflineFieldSchema(recordType)
  const record = useOfflineRecord(recordType, recordId)
  useEffect(() => {
    if (schema.data) writeCachedSchema(schema.data)
  }, [schema.data])

  const missing = record.isError && isApiError(record.error) && record.error.status === 404
  const access = useRecordAccess(recordType, recordId, missing)

  if (missing) {
    if (access.isPending) return { status: 'loading' }
    return access.data?.exists && !access.data.readable ? { status: 'forbidden' } : { status: 'not-found' }
  }

  if (record.isError || schema.isError) {
    return {
      status: 'error',
      retry: () => {
        if (record.isError) void record.refetch()
        if (schema.isError) void schema.refetch()
      },
    }
  }

  if (!record.data || !schema.data) return { status: 'loading' }

  return { status: 'ready', record: record.data, schema: schema.data }
}
