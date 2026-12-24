import { useEffect, useState } from 'react'
import { M3eAvatar } from '@m3e/react/avatar'
import { M3eBadge } from '@m3e/react/badge'
import { M3eButton } from '@m3e/react/button'
import { M3eCallout } from '@m3e/react/callout'
import { M3eCard } from '@m3e/react/card'
import { M3eChip, M3eChipSet } from '@m3e/react/chips'
import { M3eDivider } from '@m3e/react/divider'
import { M3eIcon } from '@m3e/react/icon'
import { M3eList, M3eListItem } from '@m3e/react/list'
import { M3eLoadingIndicator } from '@m3e/react/loading-indicator'
import { M3eTheme } from '@m3e/react/theme'

const GITHUB = 'https://github.com/k7Foundation/kittee-plus'

function displayName(u) {
  return (u.name || u.displayusername || '').trim() || u.username || '@' + (u.login || '')
}

export default function App() {
  const [stats, setStats] = useState(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let active = true
    fetch('/stats.php', { cache: 'no-store' })
      .then(r => { if (!r.ok) throw new Error('HTTP ' + r.status); return r.json() })
      .then(data => { if (active) setStats(data) })
      .catch(() => { if (active) setError('Статистика временно недоступна') })
    return () => { active = false }
  }, [])

  const s = stats?.stats || {}

  return (
    <M3eTheme color="#7C8CFF" scheme="dark" strong-focus motion="expressive">
      <div className="page">
        <M3eCard variant="filled" className="hero">
          <div slot="content" className="hero-content">
            <div className="brand-row">
              <img className="logo" src="/assets/TextLogo.png" alt="Kittee Plus" />
              <M3eBadge size="small" className="version-badge">API V1 · OPEN SOURCE</M3eBadge>
            </div>
            <h1>Kittee <span>Plus</span></h1>
            <p className="lead">
              Социальная платформа для телефона: лента и умные рекомендации, чаты с серверным
              шифрованием, настройки приватности, уведомления и MCP-сервер для нейросетей.
            </p>
            <div className="cta-row">
              <M3eButton variant="filled" size="large" shape="round" href={GITHUB} target="_blank" rel="noopener">
                <M3eIcon slot="start" variant="rounded" name="code" />
                Код на GitHub
              </M3eButton>
              <M3eButton variant="tonal" size="large" shape="round" href={GITHUB + '/blob/main/CLIENT_GUIDE.md'} target="_blank" rel="noopener">
                <M3eIcon slot="start" variant="rounded" name="menu_book" />
                Гайд для клиента
              </M3eButton>
            </div>
            <M3eChipSet className="feature-chips">
              <M3eChip label="Лента и рекомендации" />
              <M3eChip label="Чаты" />
              <M3eChip label="MCP-токены и боты" />
              <M3eChip label="Приватность" />
              <M3eChip label="WebSocket" />
            </M3eChipSet>
          </div>
        </M3eCard>

        {error && (
          <M3eCallout variant="error" className="error-callout">
            <span slot="label">Ошибка</span>{error}
          </M3eCallout>
        )}

        <div className="stats-grid">
          <StatCard value={s.users} label="Пользователей в Kittee Plus" icon="group" />
          <StatCard value={s.active_90d} label="Активных за 90 дней" icon="auto_graph" />
          <StatCard value={s.posts} label="Публикаций" icon="article" />
          <StatCard value={(s.comments || 0) + (s.likes || 0)} label="Комментариев и лайков" icon="favorite" />
        </div>

        <div className="columns">
          <M3eCard variant="outlined" className="panel">
            <div slot="content">
              <div className="panel-head">
                <M3eIcon variant="rounded" name="leaderboard" />
                <h2>Активнейшие пользователи</h2>
              </div>
              {!stats ? <M3eLoadingIndicator /> : (
                <M3eList className="m3e-list">
                  {(stats.leaders || []).map((u, i) => (
                    <M3eListItem key={u.id} className="m3e-row">
                      <M3eAvatar slot="start" className="avatar">
                        {(u.login || 'K')[0].toUpperCase()}
                      </M3eAvatar>
                      <div slot="headline" className="row-title">
                        {displayName(u)}
                        {u.is_admin && <M3eBadge size="small">ADMIN</M3eBadge>}
                        {u.kv && <M3eBadge size="small">KV</M3eBadge>}
                      </div>
                      <div slot="supporting-text">
                        Посты: {u.posts} · Комменты: {u.comments} · Сообщения: {u.messages} · Входы: {u.logins}
                      </div>
                      <div slot="trailing-supporting-text" className="rank">#{i + 1}</div>
                    </M3eListItem>
                  ))}
                  {!(stats.leaders || []).length && <p className="muted">Пока нет данных об активности.</p>}
                </M3eList>
              )}
            </div>
          </M3eCard>

          <M3eCard variant="outlined" className="panel">
            <div slot="content">
              <div className="panel-head">
                <M3eIcon variant="rounded" name="contact_support" />
                <h2>Контакты админов</h2>
              </div>
              <M3eList className="m3e-list">
                {(stats.admins || []).map(a => (
                  <M3eListItem key={a.id} className="m3e-row">
                    <M3eAvatar slot="start" className="avatar">{(a.name || a.login || 'A')[0].toUpperCase()}</M3eAvatar>
                    <div slot="headline">{displayName(a)}</div>
                    <div slot="supporting-text">Администратор</div>
                    {a.email && (
                      <M3eButton slot="end" variant="text" size="small" href={'mailto:' + a.email}>
                        {a.email}
                      </M3eButton>
                    )}
                  </M3eListItem>
                ))}
                <M3eDivider />
                <M3eListItem className="m3e-row">
                  <M3eAvatar slot="start" className="avatar">GH</M3eAvatar>
                  <div slot="headline">Исходный код и issues</div>
                  <div slot="supporting-text">GitHub</div>
                  <M3eButton slot="end" variant="text" size="small" href={GITHUB} target="_blank" rel="noopener">
                    Открыть
                  </M3eButton>
                </M3eListItem>
                {stats && !(stats.admins || []).length && <p className="muted">Администраторы не указаны.</p>}
              </M3eList>
            </div>
          </M3eCard>
        </div>

        <footer className="foot">
          <span>Kittee Plus · публичная страница инстанса</span>
          {stats?.updated && <span>Обновлено: {stats.updated}</span>}
        </footer>
      </div>
    </M3eTheme>
  )
}

function StatCard({ value, label, icon }) {
  return (
    <M3eCard variant="filled" className="stat-card">
      <div slot="content">
        <M3eIcon variant="rounded" name={icon} className="stat-icon" />
        <div className="stat-value">{value ?? '—'}</div>
        <div className="stat-label">{label}</div>
      </div>
    </M3eCard>
  )
}
