import { useModuleTranslation } from '@/kernel/modules/i18n'
import { formatDate, useRecordFormatting } from '@/sdk'
import { DOCUMENT_LIBRARY_KEY, type DocumentType, type LibraryDocument } from './api'

export function monthLabel(value: string | null | undefined): string {
  if (!value) return ''
  const [year, month] = value.split('-')
  return `${month}/${year}`
}

export function useDocumentFacts(): (document: LibraryDocument) => string {
  const t = useModuleTranslation(DOCUMENT_LIBRARY_KEY)
  const formatting = useRecordFormatting()
  return (document) =>
    [
      document.period && t('facts.period', { month: monthLabel(document.period) }),
      document.identifier && t('facts.identifier', { number: document.identifier }),
      document.issued_on && t('facts.issued', { date: formatDate(document.issued_on, formatting) }),
      document.expires_on && t('facts.expires', { date: formatDate(document.expires_on, formatting) }),
    ]
      .filter(Boolean)
      .join(' · ')
}

export function groupTypes(types: DocumentType[]): [string, DocumentType[]][] {
  const groups = new Map<string, DocumentType[]>()
  for (const kind of [...types].sort((left, right) => left.position - right.position || left.name.localeCompare(right.name))) {
    groups.set(kind.group_name, [...(groups.get(kind.group_name) ?? []), kind])
  }
  return [...groups.entries()]
}
