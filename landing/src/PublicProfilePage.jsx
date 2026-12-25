import { useCallback, useEffect, useState } from 'react'
import { M3eAvatar } from '@m3e/react/avatar'
import { M3eButton } from '@m3e/react/button'
import { M3eCallout } from '@m3e/react/callout'
import { M3eCard } from '@m3e/react/card'
import { M3eIcon } from '@m3e/react/icon'

const API = '/api/v1'
const DEFAULT_AVATAR = '/assets/noavatar.png'
const DEFAULT_BANNER = '/assets/standartbanner.png'

const ERROR_TEXT = {
  not_found: 'Пользователь не найден',
  profile_private: 'Профиль закрыт — пользователь ограничил доступ к нему',
  invalid_username: 'Некорректный username',
}

function cleanUsername(value) {
  return String(value || '').trim().replace(/^@+/, '')
}

function formatDate(iso) {
  if (!iso) return ''
  const d = new Date(iso)
  if (isNaN(d.getTime())) return ''
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'long' }).format(d)
}

function displayName(p) {
  return (p?.display_name || p?.login || '').trim()
}

async function fetchPublicProfile(username) {
  let response
  try {
    response = await fetch(`${API}/public/users/${encodeURIComponent(username)}`, { cache: 'no-store' })
  } catch {
    const err = new Error('Не удалось связаться с сервером')
    throw err
  }
  let data = {}
  try { data = await response.json() } catch { /* empty body */ }
  if (!response.ok) {
    const err = new Error(ERROR_TEXT[data.code] || data.error || `Ошибка ${response.status}`)
    err.code = data.code
    err.status = response.status
    throw err
  }
  return data
}

function PublicAvatar({ url, size = 96 }) {
  return (
    <M3eAvatar className="avatar pub-avatar" style={{ '--m3e-avatar-size': `${size}px` }}>
      <img
        src={url || DEFAULT_AVATAR}
        alt=""
        onError={(e) => { if (!e.currentTarget.src.includes(DEFAULT_AVATAR)) e.currentTarget.src = DEFAULT_AVATAR }}
      />
    </M3eAvatar>
  )
}

export default function PublicProfilePage({ initialUsername = '' }) {
  const [query, setQuery] = useState(initialUsername)
  const [profile, setProfile] = useState(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [searched, setSearched] = useState(false)

  const load = useCallback(async (rawName, { updateUrl = true } = {}) => {
    const username = cleanUsername(rawName)
    setError('')
    setProfile(null)
    if (!username) {
      setSearched(false)
      setError('Введите username пользователя')
      return
    }
    setBusy(true)
    setSearched(true)
    try {
      const data = await fetchPublicProfile(username)
      setProfile(data)
      const name = displayName(data) || data.login
      document.title = `${name} (@${data.login}) · Kittee Plus`
      if (updateUrl) {
        const next = `/u/${encodeURIComponent(data.login)}`
        if (window.location.pathname !== next) window.history.pushState(null, '', next)
      }
    } catch (e) {
      const fallbackName = displayName({ login: username })
      document.title = `${fallbackName} · Kittee Plus`
      setError(e.message)
      if (updateUrl) {
        const next = `/u/${encodeURIComponent(username)}`
        if (window.location.pathname !== next) window.history.pushState(null, '', next)
      }
    } finally {
      setBusy(false)
    }
  }, [])

  useEffect(() => {
    if (initialUsername) load(initialUsername, { updateUrl: false })
    else document.title = 'Публичный профиль · Kittee Plus'
  }, [initialUsername, load])

  useEffect(() => {
    const onPop = () => {
      const path = window.location.pathname
      if (path === '/u' || path === '/u/') {
        setQuery('')
        setProfile(null)
        setError('')
        setSearched(false)
        return
      }
      if (path.startsWith('/u/')) {
        let name = path.slice(3)
        try { name = decodeURIComponent(name) } catch { /* keep raw */ }
        setQuery(name)
        load(name, { updateUrl: false })
      }
    }
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [load])

  const submit = (event) => {
    if (event) event.preventDefault()
    load(query)
  }

  const nameMarks = profile
    ? (profile.badges || []).filter((b) => /\/(Verified|MaxVerified)\.png$/i.test(b))
    : []
  const otherBadges = profile
    ? (profile.badges || []).filter((b) => !/\/(Verified|MaxVerified)\.png$/i.test(b))
    : []

  return (
    <div className="pub-page">
      <header className="pub-top">
        <a href="/" aria-label="Kittee Plus — на главную">
          <img className="logo" src="/assets/TextLogo.png" alt="Kittee Plus" />
        </a>
        <a className="pub-home" href="/">← На главную</a>
      </header>

      <M3eCard variant="filled" className="pub-search-card">
        <div slot="content" className="pub-search">
          <div className="panel-head">
            <M3eIcon variant="rounded" name="person_search" />
            <h2>Публичный профиль</h2>
          </div>
          <p className="muted pub-hint">
            Введите username пользователя, чтобы открыть его профиль. Показываются только открытые профили.
          </p>
          <form className="pub-form" onSubmit={submit}>
            <label className="acct-field" htmlFor="pub-username">
              <span>Username</span>
              <input
                id="pub-username"
                className="acct-input"
                type="text"
                value={query}
                placeholder="например, nikiya"
                autoComplete="off"
                autoCapitalize="none"
                spellCheck="false"
                onChange={(e) => setQuery(e.target.value)}
              />
            </label>
            <M3eButton
              variant="filled"
              size="medium"
              shape="round"
              type="button"
              disabled={busy}
              onClick={submit}
            >
              <M3eIcon slot="leading" variant="rounded" name="search" />
              Открыть профиль
            </M3eButton>
          </form>
        </div>
      </M3eCard>

      {error && (
        <M3eCallout variant="error" className="pub-error">
          <span slot="label">Ошибка</span>{error}
        </M3eCallout>
      )}

      {busy && <p className="muted pub-loading">Загрузка профиля…</p>}

      {!busy && !searched && !error && (
        <p className="muted pub-empty">Введите username — профиль появится здесь.</p>
      )}

      {!busy && profile && (
        <M3eCard variant="filled" className="pub-card">
          <div slot="content" className="pub-content">
            <div className="pub-banner-wrap">
              <img
                className="pub-banner"
                src={profile.banner_url || DEFAULT_BANNER}
                alt=""
                onError={(e) => { if (!e.currentTarget.src.includes(DEFAULT_BANNER)) e.currentTarget.src = DEFAULT_BANNER }}
              />
            </div>

            <div className="pub-head">
              <PublicAvatar url={profile.avatar_url} size={96} />
              <div className="pub-identity">
                <div className="pub-name-row">
                  <strong>{displayName(profile) || profile.login}</strong>
                  {nameMarks.map((b) => (
                    <img
                      key={b}
                      className="pub-name-mark"
                      src={b}
                      alt=""
                      title={/MaxVerified\.png$/i.test(b) ? 'Max Verified' : 'Verified'}
                    />
                  ))}
                </div>
                <span className="pub-login">@{profile.login}</span>
                {otherBadges.length > 0 && (
                  <div className="acct-badges">
                    {otherBadges.map((b) => <img key={b} src={b} alt="" />)}
                  </div>
                )}
              </div>
            </div>

            <div className="pub-stats">
              <div><b>{profile.posts ?? 0}</b><span>постов</span></div>
              <div><b>{profile.followers ?? 0}</b><span>подписчиков</span></div>
              <div><b>{profile.following ?? 0}</b><span>подписок</span></div>
            </div>

            <p className="muted pub-note">
              Публикации в публичном профиле не показываются.
              {formatDate(profile.created_at) ? ` На Kittee Plus с ${formatDate(profile.created_at)}.` : ''}
            </p>
          </div>
        </M3eCard>
      )}
    </div>
  )
}
