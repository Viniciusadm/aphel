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
  searchPlaceholder: 'Buscar…',
  searchOptions: 'Buscar opções',
  loading: 'Carregando…',
  noResults: 'Nenhum resultado encontrado.',
  reorderHandle: (label) => `Reordenar: ${label}`,
  reorderInstructions:
    'Para reordenar, pressione espaço ou Enter para pegar o item, use as setas para movê-lo e pressione espaço ou Enter de novo para soltar. Esc cancela.',
  reorderPicked: (label) => `${label} selecionado.`,
  reorderOver: (label, position, total) => `${label} movido para a posição ${position} de ${total}.`,
  reorderDropped: (label, position, total) => `${label} solto na posição ${position} de ${total}.`,
  reorderCancelled: (label) => `Reordenação cancelada. ${label} voltou à posição original.`,
  boardInstructions:
    'Para mover um cartão, pressione espaço ou Enter, use as setas para escolher a coluna e pressione espaço ou Enter de novo. Esc cancela.',
  boardPicked: (item) => `${item} selecionado.`,
  boardOver: (item, column) => `${item} sobre a coluna ${column}.`,
  boardDropped: (item, column) => `${item} solto na coluna ${column}.`,
  boardCancelled: (item) => `Movimento cancelado. ${item} voltou à coluna original.`,
  fileDropPrompt: 'Arraste os arquivos para cá ou',
  fileDropChoose: 'escolha no computador',
  fileDropTooLarge: (name, limit) => `${name} passa do limite de ${limit}.`,
  fileDropWrongType: (name) => `${name} não é de um tipo aceito aqui.`,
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
  searchPlaceholder: 'Search…',
  searchOptions: 'Search options',
  loading: 'Loading…',
  noResults: 'No results found.',
  reorderHandle: (label) => `Reorder: ${label}`,
  reorderInstructions:
    'To reorder, press space or Enter to pick up the item, use the arrow keys to move it and press space or Enter again to drop it. Escape cancels.',
  reorderPicked: (label) => `Picked up ${label}.`,
  reorderOver: (label, position, total) => `${label} moved to position ${position} of ${total}.`,
  reorderDropped: (label, position, total) => `${label} dropped at position ${position} of ${total}.`,
  reorderCancelled: (label) => `Reordering cancelled. ${label} returned to its original position.`,
  boardInstructions:
    'To move a card, press space or Enter, use the arrow keys to choose the column and press space or Enter again. Escape cancels.',
  boardPicked: (item) => `Picked up ${item}.`,
  boardOver: (item, column) => `${item} is over the ${column} column.`,
  boardDropped: (item, column) => `${item} dropped in the ${column} column.`,
  boardCancelled: (item) => `Move cancelled. ${item} returned to its original column.`,
  fileDropPrompt: 'Drag files here or',
  fileDropChoose: 'choose from your computer',
  fileDropTooLarge: (name, limit) => `${name} is over the ${limit} limit.`,
  fileDropWrongType: (name) => `${name} is not a type accepted here.`,
}

export function defaultUiLabels(): UiLabels {
  const language = typeof document === 'undefined' ? '' : document.documentElement.lang
  return language.toLowerCase().startsWith('en') ? englishLabels : portugueseLabels
}
