export const SLOT_EVENT = 'aphel:slot'

export type PortalSlots = Record<string, string[]>

export function hasSlot(slots: PortalSlots | undefined, name: string): boolean {
  return (slots?.[name] ?? []).length > 0
}

export function emitSlot<T>(element: HTMLElement, detail: T) {
  element.dispatchEvent(new CustomEvent<T>(SLOT_EVENT, { detail, bubbles: true }))
}
