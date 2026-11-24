import type { ParseKeys } from 'i18next'
import { useCallback } from 'react'
import { useRecordTypeName } from '@/sdk/entities'
import type { DuplicateTypeInfo } from '../api'

const RULE_KEYS: Record<string, ParseKeys<'duplicates'>> = {
  email: 'rules.email',
  phone: 'rules.phone',
  name_company: 'rules.name_company',
  domain: 'rules.domain',
  name: 'rules.name',
  identifier: 'rules.identifier',
}

export function useDuplicateTypeLabel(): (info: Pick<DuplicateTypeInfo, 'record_type'>) => string {
  const typeName = useRecordTypeName()
  return useCallback((info: Pick<DuplicateTypeInfo, 'record_type'>) => typeName(info.record_type, { plural: true }), [typeName])
}

export function ruleLabelKey(rule: string): ParseKeys<'duplicates'> | undefined {
  return RULE_KEYS[rule]
}

export type DuplicatePermissions = DuplicateTypeInfo['permissions']
