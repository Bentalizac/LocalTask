import { createContext, useContext } from 'react'
import type { NeedsHumanItem } from '../types'

export interface Attention {
  // Tickets waiting on the human across all projects, oldest first; null
  // until the first load.
  items: NeedsHumanItem[] | null
  alertsOn: boolean
  toggleAlerts: () => void
}

export const AttentionContext = createContext<Attention>({
  items: null,
  alertsOn: false,
  toggleAlerts: () => {},
})

export function useAttention(): Attention {
  return useContext(AttentionContext)
}
