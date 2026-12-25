import { useEffect, useState } from 'react'
import { M3eAvatar } from '@m3e/react/avatar'
import { M3eButton } from '@m3e/react/button'
import { M3eCallout } from '@m3e/react/callout'
import { M3eCard } from '@m3e/react/card'
import { M3eDivider } from '@m3e/react/divider'
import { M3eIcon } from '@m3e/react/icon'
import { M3eList, M3eListItem } from '@m3e/react/list'
import { M3eTheme } from '@m3e/react/theme'
import AccountManager from './AccountManager.jsx'
import AdminPanel from './AdminPanel.jsx'
import LegalPage from './LegalPage.jsx'
import PublicProfilePage from './PublicProfilePage.jsx'

const GITHUB = 'https://github.com/k7Foundation/kittee-plus'
const ANDROID_REPO = 'https://github.com/k7Foundation/kittee-plus-android'

function formatLocal(iso) {
  if (!iso) return ''
  const d = new Date(iso)
  if (isNaN(d.getTime())) return iso
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(d)
}

function displayName(u) {
  return (u.name || u.displayusername || '').trim() || u.username || '@' + (u.login || '')
}

export default function App() {
  const [stats, setStats] = useState(null)
  const [error, setError] = useState('')
  const [accountOpen, setAccountOpen] = useState(() => {
    if (typeof window === 'undefined') return false
    const params = new URLSearchParams(window.location.search)
    return params.has('token') || window.location.pathname === '/verify'
  })

  useEffect(() => {
    if (!accountOpen) return
    const onKey = (e) => { if (e.key === 'Escape') setAccountOpen(false) }
    window.addEventListener('keydown', onKey)
    const prev = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      window.removeEventListener('keydown', onKey)
      document.body.style.overflow = prev
    }
  }, [accountOpen])

  useEffect(() => {
    let active = true
    fetch('/stats.php', { cache: 'no-store' })
      .then(r => { if (!r.ok) throw new Error('HTTP ' + r.status); return r.json() })
      .then(data => { if (active) setStats(data) })
      .catch(() => { if (active) setError('Статистика временно недоступна') })
    return () => { active = false }
  }, [])

  const s = stats?.stats || {}
  const pathname = (window.location.pathname.replace(/\/+$/, '') || '/')

  const isAdminPath = pathname === '/admin' || pathname.startsWith('/admin/')
  if (isAdminPath) {
    return (
      <M3eTheme color="#7C8CFF" scheme="dark" strong-focus motion="expressive">
        <AdminPanel />
      </M3eTheme>
    )
  }

  const isPublicProfilePath = pathname === '/u' || pathname.startsWith('/u/')
  if (isPublicProfilePath) {
    let initialUsername = ''
    if (pathname !== '/u' && pathname !== '/u/') {
      initialUsername = pathname.slice(3)
      try { initialUsername = decodeURIComponent(initialUsername) } catch { /* keep raw */ }
    }
    return (
      <M3eTheme color="#7C8CFF" scheme="dark" strong-focus motion="expressive">
        <PublicProfilePage initialUsername={initialUsername} />
      </M3eTheme>
    )
  }

  const legalMode = pathname === '/terms' ? 'terms' : pathname === '/privacy' ? 'privacy' : pathname === '/legal' ? 'both' : null

  if (legalMode) {
    return (
      <M3eTheme color="#7C8CFF" scheme="dark" strong-focus motion="expressive">
        <LegalPage mode={legalMode} />
      </M3eTheme>
    )
  }

  return (
    <M3eTheme color="#7C8CFF" scheme="dark" strong-focus motion="expressive">
      <M3eButton
        variant="filled"
        size="medium"
        shape="round"
        className="account-corner-btn"
        aria-label="Менеджер аккаунта"
        title="Менеджер аккаунта"
        onClick={() => setAccountOpen(true)}
      >
        <M3eIcon slot="leading" variant="rounded" name="manage_accounts" />
        Аккаунт
      </M3eButton>

      {accountOpen && (
        <div className="account-overlay" onMouseDown={(e) => { if (e.target === e.currentTarget) setAccountOpen(false) }}>
          <div className="account-drawer" role="dialog" aria-modal="true" aria-label="Менеджер аккаунта">
            <AccountManager onClose={() => setAccountOpen(false)} />
          </div>
        </div>
      )}

      <div className="page">
        <M3eCard variant="filled" className="hero">
          <div slot="content" className="hero-content">
            <div className="brand-row">
              <img className="logo" src="/assets/TextLogo.png" alt="Kittee Plus" />
              <span className="beta-pill">Бета</span>
            </div>
            <p className="lead">
              Kittee Plus — опенсорсная (open source) социальная сеть, где есть всё нужное.
            </p>
            <div className="cta-row">
              <M3eButton variant="filled" size="large" shape="round" href={GITHUB} target="_blank" rel="noopener">
                <M3eIcon slot="leading" variant="rounded" name="code" />
                Код на GitHub
              </M3eButton>
              <M3eButton variant="tonal" size="large" shape="round" href={GITHUB + '/blob/main/CLIENT_GUIDE.md'} target="_blank" rel="noopener">
                <M3eIcon slot="leading" variant="rounded" name="menu_book" />
                Гайд для клиента
              </M3eButton>
            </div>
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
                <M3eIcon variant="rounded" name="auto_graph" />
                <h2>Активнейшие пользователи</h2>
              </div>
              <div className="big-number">{s.top_active ?? '—'}</div>
              <p className="muted">Пользователи, которые оставили публикации, комментарии, сообщения или входили в аккаунт.</p>
            </div>
          </M3eCard>

          <M3eCard variant="outlined" className="panel">
            <div slot="content">
              <div className="panel-head">
                <M3eIcon variant="rounded" name="contact_support" />
                <h2>Контакты админов</h2>
              </div>
              <M3eList className="m3e-list">
                {(stats?.admins || []).map(a => (
                  <M3eListItem key={a.id} className="m3e-row">
                    <M3eAvatar slot="leading" className="avatar">
                      <img
                        src={a.avatar_url || '/assets/noavatar.png'}
                        alt=""
                        onError={(e) => { if (!e.currentTarget.src.includes('/assets/noavatar.png')) e.currentTarget.src = '/assets/noavatar.png' }}
                      />
                    </M3eAvatar>
                    <div>{displayName(a)}</div>
                    <div slot="supporting-text">Администратор</div>
                  </M3eListItem>
                ))}
                <M3eDivider />
                <M3eListItem className="m3e-row">
                  <M3eAvatar slot="leading" className="avatar">GH</M3eAvatar>
                  <div>Исходный код и issues</div>
                  <div slot="supporting-text">GitHub</div>
                  <M3eButton slot="trailing" variant="text" size="small" href={GITHUB} target="_blank" rel="noopener">Открыть</M3eButton>
                </M3eListItem>
                <M3eListItem className="m3e-row">
                  <M3eAvatar slot="leading" className="avatar">A</M3eAvatar>
                  <div>Android-клиент</div>
                  <div slot="supporting-text">GitHub</div>
                  <M3eButton slot="trailing" variant="text" size="small" href={ANDROID_REPO} target="_blank" rel="noopener">Открыть</M3eButton>
                </M3eListItem>
              </M3eList>
            </div>
          </M3eCard>
        </div>

        <footer className="foot">
          <span>Kittee Plus · публичная страница инстанса · мессенджер некоммерческий (без рекламы)</span>
          <nav className="foot-links" aria-label="Правовые документы">
            <a href="/terms">Условия использования</a>
            <a href="/privacy">Политика конфиденциальности</a>
            <a href="/legal">Все документы</a>
          </nav>
          {stats?.updated && <span>Обновлено: {formatLocal(stats.updated)}</span>}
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
