import type { CSSProperties } from 'react'
import type { TicketType } from './types'

// TYPE_GLYPH gives each ticket type a shape, so types differ by more than
// color.
export const TYPE_GLYPH: Record<TicketType, string> = {
  epic: '◆',
  story: '■',
  task: '●',
  subtask: '○',
  bug: '✱',
}

// typeStyle sets --type-color for an element showing a ticket's type.
export function typeStyle(type: TicketType): CSSProperties {
  return { '--type-color': `var(--type-${type})` } as CSSProperties
}
