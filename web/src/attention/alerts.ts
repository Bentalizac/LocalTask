// Browser-side alerts for tickets that need the human: a badge on the tab,
// a short chime, and a desktop notification.

const BASE_TITLE = 'LocalTask'

// setTabCount puts the count in the tab's title and on its icon.
export function setTabCount(count: number) {
  document.title = count > 0 ? `(${count}) ${BASE_TITLE}` : BASE_TITLE
  void setFaviconBadge(count)
}

let baseIcon: Promise<HTMLImageElement> | null = null

function loadBaseIcon(): Promise<HTMLImageElement> {
  baseIcon ??= new Promise((resolve, reject) => {
    const img = new Image()
    img.onload = () => resolve(img)
    img.onerror = reject
    img.src = '/favicon.svg'
  })
  return baseIcon
}

function iconLink(): HTMLLinkElement {
  let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
  if (!link) {
    link = document.createElement('link')
    link.rel = 'icon'
    document.head.appendChild(link)
  }
  return link
}

async function setFaviconBadge(count: number) {
  const link = iconLink()
  if (count === 0) {
    link.type = 'image/svg+xml'
    link.href = '/favicon.svg'
    return
  }
  const size = 64
  const canvas = document.createElement('canvas')
  canvas.width = size
  canvas.height = size
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  try {
    const img = await loadBaseIcon()
    ctx.drawImage(img, 0, 2, 52, 50)
  } catch {
    // No base icon: the badge alone still says something needs attention.
  }
  const r = 20
  ctx.beginPath()
  ctx.arc(size - r, r, r, 0, Math.PI * 2)
  ctx.fillStyle = '#d9480f'
  ctx.fill()
  ctx.fillStyle = '#fff'
  ctx.font = `bold ${count > 9 ? 22 : 28}px system-ui, sans-serif`
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.fillText(count > 9 ? '9+' : String(count), size - r, r + 1)
  link.type = 'image/png'
  link.href = canvas.toDataURL('image/png')
}

let audio: AudioContext | null = null

// unlockAudio creates or resumes the audio context. Browsers allow that
// only in response to a click or key press, so call it from one.
export function unlockAudio() {
  audio ??= new AudioContext()
  if (audio.state === 'suspended') void audio.resume()
}

// chime plays two short rising tones. It's silent until unlockAudio has
// run once since the page loaded.
export function chime() {
  if (!audio || audio.state !== 'running') return
  const start = audio.currentTime
  for (const [i, freq] of [660, 990].entries()) {
    const osc = audio.createOscillator()
    const gain = audio.createGain()
    osc.type = 'sine'
    osc.frequency.value = freq
    const t = start + i * 0.16
    gain.gain.setValueAtTime(0.0001, t)
    gain.gain.exponentialRampToValueAtTime(0.25, t + 0.02)
    gain.gain.exponentialRampToValueAtTime(0.0001, t + 0.3)
    osc.connect(gain).connect(audio.destination)
    osc.start(t)
    osc.stop(t + 0.32)
  }
}

export function notificationsSupported(): boolean {
  return 'Notification' in window
}
