import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { listNeedsHuman } from '../api'
import { humanLabel } from '../human'
import { POLL_INTERVAL_MS } from '../hooks/usePolling'
import type { NeedsHumanItem } from '../types'
import { AttentionContext } from './AttentionContext'
import { chime, notificationsSupported, setTabCount, unlockAudio } from './alerts'

const STORAGE_KEY = 'localtask.alerts'

function itemKey(item: NeedsHumanItem): string {
  return `${item.project}/${item.ticket.id}/${item.ticket.needs_human?.requested_at ?? ''}`
}

function ticketPath(item: NeedsHumanItem): string {
  return `/projects/${encodeURIComponent(item.project)}/tickets/${encodeURIComponent(item.ticket.id)}`
}

// AttentionProvider watches every project for tickets waiting on the
// human. It keeps the count on the tab, and when alerts are on, chimes and
// shows a desktop notification for each new request. Unlike page polling
// it keeps going while the tab is hidden, since that's when alerts matter.
// Browsers slow timers in background tabs, so a hidden tab may alert up
// to a minute late.
export function AttentionProvider({ children }: { children: ReactNode }) {
  const navigate = useNavigate()
  const [items, setItems] = useState<NeedsHumanItem[] | null>(null)
  const [alertsOn, setAlertsOn] = useState(() => localStorage.getItem(STORAGE_KEY) === 'on')
  const seen = useRef<Set<string> | null>(null)
  const alertsRef = useRef(alertsOn)
  useEffect(() => {
    alertsRef.current = alertsOn
  }, [alertsOn])

  const notify = useCallback(
    (item: NeedsHumanItem) => {
      if (!notificationsSupported() || Notification.permission !== 'granted') return
      const req = item.ticket.needs_human
      const n = new Notification(`${humanLabel(req?.kind ?? 'question')}: ${item.ticket.id}`, {
        body: `${item.ticket.title}\n${req?.request ?? ''}`,
        tag: itemKey(item),
      })
      n.onclick = () => {
        window.focus()
        navigate(ticketPath(item))
        n.close()
      }
    },
    [navigate],
  )

  useEffect(() => {
    let cancelled = false
    const poll = () => {
      listNeedsHuman()
        .then((next) => {
          if (cancelled) return
          const keys = new Set(next.map(itemKey))
          const prev = seen.current
          seen.current = keys
          setItems((cur) => (cur && JSON.stringify(cur) === JSON.stringify(next) ? cur : next))
          setTabCount(next.length)
          // The first load only records what's already waiting.
          if (!prev || !alertsRef.current) return
          const fresh = next.filter((item) => !prev.has(itemKey(item)))
          if (fresh.length === 0) return
          chime()
          fresh.forEach(notify)
        })
        .catch(() => {
          // Transient: the next tick retries.
        })
    }
    poll()
    const id = window.setInterval(poll, POLL_INTERVAL_MS)
    return () => {
      cancelled = true
      window.clearInterval(id)
    }
  }, [notify])

  // Browsers keep audio muted after a reload until the page gets a click
  // or key press, so unlock it on the first one.
  useEffect(() => {
    if (!alertsOn) return
    const unlock = () => unlockAudio()
    window.addEventListener('pointerdown', unlock, { once: true })
    window.addEventListener('keydown', unlock, { once: true })
    return () => {
      window.removeEventListener('pointerdown', unlock)
      window.removeEventListener('keydown', unlock)
    }
  }, [alertsOn])

  const toggleAlerts = useCallback(() => {
    const next = !alertsOn
    setAlertsOn(next)
    localStorage.setItem(STORAGE_KEY, next ? 'on' : 'off')
    if (!next) return
    unlockAudio()
    chime()
    if (notificationsSupported() && Notification.permission === 'default') {
      void Notification.requestPermission()
    }
  }, [alertsOn])

  return (
    <AttentionContext.Provider value={{ items, alertsOn, toggleAlerts }}>{children}</AttentionContext.Provider>
  )
}
