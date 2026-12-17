import type { HumanKind } from './types'

const LABELS: Record<HumanKind, string> = {
  decision: 'Needs decision',
  action: 'Needs action',
  review: 'Needs review',
  question: 'Needs answer',
}

// humanLabel names what a needs_human ticket waits on.
export function humanLabel(kind: HumanKind): string {
  return LABELS[kind] ?? 'Needs you'
}
