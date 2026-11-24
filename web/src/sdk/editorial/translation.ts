import { useModuleTranslation } from '@/kernel/modules/i18n'
import { useContext } from 'react'

import { DocumentKindContext, type VersionsSubject } from './document'

export type EditorialTranslate = (key: string, options?: Record<string, unknown>) => string

export function useEditorialTranslation(subject?: Pick<VersionsSubject, 'texts'>): EditorialTranslate {
  const base = useModuleTranslation('editorial') as unknown as EditorialTranslate
  const context = useContext(DocumentKindContext)
  const kind = subject ?? context
  const own = useModuleTranslation(kind?.texts?.namespace ?? 'editorial') as unknown as EditorialTranslate
  return (key, options) => {
    if (kind?.texts) {
      const scoped = `${kind.texts.scope}.${key}`
      const text = own(scoped, options)
      if (text !== scoped) return text
    }
    return base(key, options)
  }
}
