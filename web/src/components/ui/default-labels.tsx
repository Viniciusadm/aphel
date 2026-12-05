import type { UiLabels } from './labels-context'

const portugueseLabels: UiLabels = {
  sectionNavigation: 'Selecionar visualização',
  close: 'Fechar',
  retry: 'Tentar novamente',
  emptyTitle: 'Nada por aqui ainda',
  errorTitle: 'Algo deu errado',
  errorDescription: 'Não foi possível carregar as informações. Tente novamente.',
  toastRegion: 'Aviso',
  toastViewport: 'Avisos (F8)',
  confirmCancel: 'Cancelar',
  confirmConfirm: 'Confirmar',
  confirmDelete: 'Excluir',
  confirmPending: 'Aguarde…',
  confirmTypeLabel: 'Nome do item',
  confirmTypePrompt: (name) => (
    <>
      Para confirmar, digite <strong className="font-semibold break-all">{name}</strong> abaixo.
    </>
  ),
  pageLoading: 'Carregando página…',
  paginationPreviousShort: 'Anterior',
  paginationNextShort: 'Próxima',
  displaySettings: 'Exibição',
  paginationPrevious: 'Página anterior',
  paginationNext: 'Próxima página',
  paginationSummary: (from, to, total) => `${from}–${to} de ${total}`,
  paginationPage: (page, pages) => `Página ${page} de ${pages}`,
  paginationPerPage: 'Itens por página',
  back: 'Voltar',
  showPassword: 'Mostrar senha',
  hidePassword: 'Ocultar senha',
  moreActions: 'Mais ações',
  filters: 'Filtros',
  shortcuts: 'Atalhos',
}

const englishLabels: UiLabels = {
  sectionNavigation: 'Select view',
  close: 'Close',
  retry: 'Try again',
  emptyTitle: 'Nothing here yet',
  errorTitle: 'Something went wrong',
  errorDescription: 'The information could not be loaded. Try again.',
  toastRegion: 'Notice',
  toastViewport: 'Notifications (F8)',
  confirmCancel: 'Cancel',
  confirmConfirm: 'Confirm',
  confirmDelete: 'Delete',
  confirmPending: 'Please wait…',
  confirmTypeLabel: 'Item name',
  confirmTypePrompt: (name) => (
    <>
      To confirm, type <strong className="font-semibold break-all">{name}</strong> below.
    </>
  ),
  pageLoading: 'Loading page…',
  paginationPreviousShort: 'Previous',
  paginationNextShort: 'Next',
  displaySettings: 'Display',
  paginationPrevious: 'Previous page',
  paginationNext: 'Next page',
  paginationSummary: (from, to, total) => `${from}–${to} of ${total}`,
  paginationPage: (page, pages) => `Page ${page} of ${pages}`,
  paginationPerPage: 'Items per page',
  back: 'Back',
  showPassword: 'Show password',
  hidePassword: 'Hide password',
  moreActions: 'More actions',
  filters: 'Filters',
  shortcuts: 'Shortcuts',
}

export function defaultUiLabels(): UiLabels {
  const language = typeof document === 'undefined' ? '' : document.documentElement.lang
  return language.toLowerCase().startsWith('en') ? englishLabels : portugueseLabels
}
