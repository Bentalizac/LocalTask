import { Marked } from 'marked'
import { useMemo } from 'react'

function escapeHtml(s: string): string {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')
}

const SAFE_HREF = /^(https?:|mailto:|\/|#)/i

// Agents write ticket text, so raw HTML shows as text and only safe link targets survive.
const blockMarked = new Marked({
  gfm: true,
  breaks: true,
  renderer: {
    html({ text }) {
      return escapeHtml(text)
    },
    link({ href, tokens }) {
      const label = this.parser.parseInline(tokens)
      if (!SAFE_HREF.test(href)) return label
      return `<a href="${escapeHtml(href)}" target="_blank" rel="noreferrer">${label}</a>`
    },
  },
})

// Inline text sits inside other links (dashboard rows), so links render as plain text.
const inlineMarked = new Marked({
  gfm: true,
  renderer: {
    html({ text }) {
      return escapeHtml(text)
    },
    link({ tokens }) {
      return this.parser.parseInline(tokens)
    },
  },
})

type Props = {
  text: string
  /** One line of inline markup (code, bold, italics), no paragraphs or lists. */
  inline?: boolean
  className?: string
}

export function Markdown({ text, inline = false, className }: Props) {
  const html = useMemo(
    () =>
      inline
        ? inlineMarked.parseInline(text, { async: false })
        : blockMarked.parse(text, { async: false }),
    [text, inline],
  )
  const cls = `${inline ? 'md-inline' : 'md'}${className ? ` ${className}` : ''}`
  return inline ? (
    <span className={cls} dangerouslySetInnerHTML={{ __html: html }} />
  ) : (
    <div className={cls} dangerouslySetInnerHTML={{ __html: html }} />
  )
}
