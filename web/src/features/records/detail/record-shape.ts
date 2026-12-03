import { useEffect, type RefObject } from 'react'
import { readStorage, writeStorage } from '@/lib/storage'

const PREFIX = 'aphel.record-shape.'

export interface RecordShapeField {
  height: number
  wide: boolean
}

export interface RecordShape {
  buttons: number[]
  tabs: number[]
  tabsHeight?: number
  subtitleHeight?: number
  sidebar: RecordShapeField[] | null
  sections: number[]
  fields: RecordShapeField[]
  columns: 1 | 2
}

function isShape(value: unknown): value is RecordShape {
  const shape = value as RecordShape | null
  return Boolean(shape && Array.isArray(shape.buttons) && Array.isArray(shape.tabs) && Array.isArray(shape.sections) && Array.isArray(shape.fields))
}

export function readRecordShape(recordType: string): RecordShape | null {
  try {
    const stored: unknown = JSON.parse(readStorage(PREFIX + recordType) ?? 'null')
    return isShape(stored) ? stored : null
  } catch {
    return null
  }
}

function round(value: number): number {
  return Math.round(value)
}

function measureFields(root: Element | null): RecordShapeField[] {
  if (!root) return []
  return [...root.querySelectorAll(':scope dl > div')].map((item) => ({
    height: round(item.getBoundingClientRect().height),
    wide: item.className.includes('col-span-2'),
  }))
}

function measure(root: HTMLElement): RecordShape | null {
  const header = root.querySelector('header[data-slot="page-header"]')
  const nav = root.querySelector('nav')
  const panel = nav?.nextElementSibling
  if (!header || !nav || !panel) return null
  const actions = header.lastElementChild?.lastElementChild
  const aside = root.querySelector('aside')
  const sections = [...panel.querySelectorAll(':scope > div > div > section')]
  const fieldsPanel = panel.querySelector('section[aria-label] dl')
  return {
    buttons: actions && actions !== header.lastElementChild?.firstElementChild ? [...actions.children].map((item) => round(item.getBoundingClientRect().width)) : [],
    tabs: [...nav.children].map((item) => round(item.getBoundingClientRect().width)),
    tabsHeight: round(nav.getBoundingClientRect().height),
    subtitleHeight: round(header.querySelector('.grid.min-w-0.gap-1 > :nth-child(2)')?.getBoundingClientRect().height ?? 0),
    sidebar: aside ? measureFields(aside) : null,
    sections: sections.map((item) => round(item.getBoundingClientRect().height)),
    fields: sections.length > 0 ? [] : measureFields(fieldsPanel?.closest('section') ?? null),
    columns: fieldsPanel?.className.includes('md:grid-cols-2') ? 2 : 1,
  }
}

export function useRecordShapeRecorder(recordType: string, ref: RefObject<HTMLElement | null>, enabled: boolean) {
  useEffect(() => {
    const root = ref.current
    if (!enabled || !root) return
    let timer = 0
    const record = () => {
      window.clearTimeout(timer)
      timer = window.setTimeout(() => {
        const shape = measure(root)
        if (shape) writeStorage(PREFIX + recordType, JSON.stringify(shape))
      }, 400)
    }
    const observer = new MutationObserver(record)
    observer.observe(root, { childList: true, subtree: true })
    record()
    return () => {
      observer.disconnect()
      window.clearTimeout(timer)
    }
  }, [recordType, ref, enabled])
}
