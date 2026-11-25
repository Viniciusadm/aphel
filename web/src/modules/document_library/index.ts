import { FileStack, FolderOpen, Inbox } from 'lucide-react'
import { defineModule } from '@/kernel/modules/define'
import { DOCUMENT_LIBRARY_KEY, INBOX_PATH, MANAGE_PERMISSION, READ_PERMISSION } from './api'
import { DocumentsTab } from './DocumentsTab'
import { useHasDocumentTypes } from './visibility'
import { InboxNavBadge } from './InboxPage'

const documentLibraryModule = defineModule({
  key: DOCUMENT_LIBRARY_KEY,
  translations: { 'pt-BR': () => import('./i18n/pt-BR.json'), en: () => import('./i18n/en.json') },
  register(app) {
    app.routes([
      {
        path: INBOX_PATH.slice(1),
        lazy: async () => ({ Component: (await import('./InboxPage')).InboxPage }),
      },
    ])
    app.nav({
      to: INBOX_PATH,
      label: 'nav.inbox',
      icon: Inbox,
      badge: InboxNavBadge,
      permission: MANAGE_PERMISSION,
      order: 195,
    })
    app.settings('organization', {
      group: 'records',
      path: 'document-types',
      label: 'settings.label',
      description: 'settings.description',
      icon: FileStack,
      permission: MANAGE_PERMISSION,
      lazy: async () => ({ Component: (await import('./TypesPage')).TypesPage }),
    })
    app.recordTab(() => true, {
      key: 'document_library.documents',
      label: 'tab.label',
      icon: FolderOpen,
      permission: READ_PERMISSION,
      order: 60,
      useVisible: useHasDocumentTypes,
      render: DocumentsTab,
    })
  },
})

export default documentLibraryModule
