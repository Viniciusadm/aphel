import { useDocumentTypes } from './api'

export function useHasDocumentTypes({ recordType }: { recordType: string }): boolean {
  const types = useDocumentTypes()
  return (types.data ?? []).some((kind) => kind.is_active && kind.record_types.includes(recordType))
}
