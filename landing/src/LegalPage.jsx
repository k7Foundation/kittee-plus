import { useEffect, useState } from 'react'
import { M3eButton } from '@m3e/react/button'
import { M3eCallout } from '@m3e/react/callout'
import { M3eCard } from '@m3e/react/card'
import { M3eDivider } from '@m3e/react/divider'
import { M3eIcon } from '@m3e/react/icon'

function renderInline(text, keyPrefix = 'i') {
  const nodes = []
  const pattern = /(\*\*[^*]+\*\*|`[^`]+`|\[[^\]]+\]\([^)]+\))/g
  let last = 0
  let match
  let index = 0
  while ((match = pattern.exec(text)) !== null) {
    if (match.index > last) nodes.push(text.slice(last, match.index))
    const token = match[0]
    const key = `${keyPrefix}-${index++}`
    if (token.startsWith('**') && token.endsWith('**')) {
      nodes.push(<strong key={key}>{token.slice(2, -2)}</strong>)
    } else if (token.startsWith('`') && token.endsWith('`')) {
      nodes.push(<code key={key}>{token.slice(1, -1)}</code>)
    } else {
      const link = token.match(/^\[([^\]]+)\]\(([^)]+)\)$/)
      if (link) {
        const [, label, rawUrl] = link
        const url = rawUrl.trim()
        const safe = /^(https?:\/\/|mailto:|\/|#)/i.test(url)
        if (safe) {
          const external = /^https?:\/\//i.test(url)
          nodes.push(
            <a key={key} href={url} {...(external ? { target: '_blank', rel: 'noopener noreferrer' } : {})}>
              {label}
            </a>
          )
        } else {
          nodes.push(label)
        }
      } else {
        nodes.push(token)
      }
    }
    last = match.index + token.length
  }
  if (last < text.length) nodes.push(text.slice(last))
  return nodes
}

function renderMarkdown(markdown) {
  const lines = String(markdown || '').replace(/\r\n?/g, '\n').split('\n')
  const blocks = []
  let i = 0
  let key = 0

  while (i < lines.length) {
    const line = lines[i]

    if (!line.trim()) {
      i++
      continue
    }

    if (line.trim().startsWith('```')) {
      i++
      const code = []
      while (i < lines.length && !lines[i].trim().startsWith('```')) {
        code.push(lines[i])
        i++
      }
      if (i < lines.length) i++
      blocks.push(<pre key={key++} className="legal-code"><code>{code.join('\n')}</code></pre>)
      continue
    }

    const heading = line.match(/^(#{1,6})\s+(.*)$/)
    if (heading) {
      const level = heading[1].length
      const content = renderInline(heading[2], `h${key}`)
      if (level === 1) blocks.push(<h1 key={key++}>{content}</h1>)
      else if (level === 2) blocks.push(<h2 key={key++}>{content}</h2>)
      else if (level === 3) blocks.push(<h3 key={key++}>{content}</h3>)
      else blocks.push(<h4 key={key++}>{content}</h4>)
      i++
      continue
    }

    if (/^\s*(---|\*\*\*|___)\s*$/.test(line)) {
      blocks.push(<M3eDivider key={key++} />)
      i++
      continue
    }

    if (/^\s*>\s?/.test(line)) {
      const quote = []
      while (i < lines.length && /^\s*>\s?/.test(lines[i])) {
        quote.push(lines[i].replace(/^\s*>\s?/, ''))
        i++
      }
      blocks.push(<blockquote key={key++}>{renderInline(quote.join(' '), `q${key}`)}</blockquote>)
      continue
    }

    if (/^\s*[-*+]\s+/.test(line)) {
      const items = []
      while (i < lines.length && /^\s*[-*+]\s+/.test(lines[i])) {
        items.push(lines[i].replace(/^\s*[-*+]\s+/, ''))
        i++
      }
      blocks.push(<ul key={key++}>{items.map((item, n) => <li key={n}>{renderInline(item, `ul${key}-${n}`)}</li>)}</ul>)
      continue
    }

    if (/^\s*\d+[.)]\s+/.test(line)) {
      const items = []
      while (i < lines.length && /^\s*\d+[.)]\s+/.test(lines[i])) {
        items.push(lines[i].replace(/^\s*\d+[.)]\s+/, ''))
        i++
      }
      blocks.push(<ol key={key++}>{items.map((item, n) => <li key={n}>{renderInline(item, `ol${key}-${n}`)}</li>)}</ol>)
      continue
    }

    const paragraph = []
    while (
      i < lines.length && lines[i].trim() &&
      !lines[i].trim().startsWith('```') &&
      !/^#{1,6}\s+/.test(lines[i]) &&
      !/^\s*>\s?/.test(lines[i]) &&
      !/^\s*[-*+]\s+/.test(lines[i]) &&
      !/^\s*\d+[.)]\s+/.test(lines[i]) &&
      !/^\s*(---|\*\*\*|___)\s*$/.test(lines[i])
    ) {
      paragraph.push(lines[i].trim())
      i++
    }
    blocks.push(<p key={key++}>{renderInline(paragraph.join(' '), `p${key}`)}</p>)
  }
  return blocks
}

const DOCS = {
  privacy: { id: 'privacy', label: 'Политика конфиденциальности' },
  terms: { id: 'terms', label: 'Условия использования' },
}

export default function LegalPage({ mode = 'terms' }) {
  const ids = mode === 'both' ? ['terms', 'privacy'] : [mode === 'privacy' ? 'privacy' : 'terms']
  const [docs, setDocs] = useState({})
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  useEffect(() => {
    let active = true
    setLoading(true)
    setError('')
    Promise.all(ids.map((id) => fetch(`/api/v1/legal/${id}`, { cache: 'no-store' }).then((r) => {
      if (!r.ok) throw new Error('HTTP ' + r.status)
      return r.json()
    })))
      .then((list) => {
        if (!active) return
        const next = {}
        for (const doc of list) next[doc.id] = doc
        setDocs(next)
        const first = list[0]
        document.title = `${first?.title || 'Документы'} · Kittee Plus`
      })
      .catch(() => { if (active) setError('Не удалось загрузить документ') })
      .finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [mode])

  return (
    <div className="legal-page">
      <header className="legal-head">
        <a className="legal-brand" href="/" aria-label="Kittee Plus — на главную">
          <img className="logo" src="/assets/TextLogo.png" alt="Kittee Plus" />
        </a>
        <nav className="legal-nav" aria-label="Правовые документы">
          <a href="/privacy" className={mode === 'privacy' ? 'active' : ''}>Конфиденциальность</a>
          <a href="/terms" className={mode === 'terms' ? 'active' : ''}>Условия</a>
          <a href="/legal" className={mode === 'both' ? 'active' : ''}>Все документы</a>
        </nav>
      </header>

      {error && (
        <M3eCallout variant="error" className="legal-error">
          <span slot="label">Ошибка</span>{error}
        </M3eCallout>
      )}

      {loading && <p className="muted legal-loading">Загрузка документа…</p>}

      {!loading && !error && ids.map((id, index) => {
        const doc = docs[id]
        if (!doc) return null
        return (
          <div key={id}>
            {index > 0 && <M3eDivider className="legal-sep" />}
            <M3eCard variant="filled" className="legal-card">
              <div slot="content" className="legal-content">
                {renderMarkdown(doc.content)}
                {doc.updated_at && <p className="muted legal-updated">Обновлено: {doc.updated_at}</p>}
              </div>
            </M3eCard>
          </div>
        )
      })}

      <footer className="legal-foot">
        <M3eButton variant="tonal" size="small" shape="round" href="/">
          <M3eIcon slot="leading" variant="rounded" name="arrow_back" />
          На главную
        </M3eButton>
        <nav className="legal-nav">
          {mode !== 'privacy' && <a href="/privacy">Политика конфиденциальности</a>}
          {mode !== 'terms' && <a href="/terms">Условия использования</a>}
          {mode !== 'both' && <a href="/legal">Оба документа</a>}
        </nav>
      </footer>
    </div>
  )
}
