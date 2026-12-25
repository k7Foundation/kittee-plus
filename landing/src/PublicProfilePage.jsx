import { useCallback, useEffect, useRef, useState } from 'react'
import lottie from 'lottie-web/build/player/lottie_light'
import { M3eAvatar } from '@m3e/react/avatar'
import { M3eButton } from '@m3e/react/button'
import { M3eCallout } from '@m3e/react/callout'
import { M3eCard } from '@m3e/react/card'
import { M3eIcon } from '@m3e/react/icon'

const API = '/api/v1'
const DEFAULT_AVATAR = '/assets/noavatar.png'
const DEFAULT_BANNER = '/assets/standartbanner.png'
const EMPTY_POSTS_ANIMATION = 'https://fonts.gstatic.com/s/e/notoemoji/latest/1f636_200d_1f32b/lottie.json'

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

function formatDateTime(iso) {
  if (!iso) return ''
  const d = new Date(iso)
  if (isNaN(d.getTime())) return ''
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(d)
}

function displayName(p) {
  return (p?.display_name || p?.login || '').trim()
}

async function fetchPublicProfile(username) {
  let response
  try {
    response = await fetch(`${API}/public/users/${encodeURIComponent(username)}`, { cache: 'no-store' })
  } catch {
    throw new Error('Не удалось связаться с сервером')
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

function EmptyPostsAnimation() {
  const holderRef = useRef(null)

  useEffect(() => {
    const holder = holderRef.current
    if (!holder) return undefined
    let active = true
    const animation = lottie.loadAnimation({
      container: holder,
      renderer: 'svg',
      loop: true,
      autoplay: true,
      path: EMPTY_POSTS_ANIMATION,
    })
    animation.addEventListener('data_failed', () => {
      if (active) holder.classList.add('pub-lottie-failed')
    })
    return () => {
      active = false
      animation.destroy()
    }
  }, [])

  return <div className="pub-lottie" ref={holderRef} aria-hidden="true" />
}

function PublicPostCard({ post }) {
  const images = post.images || []
  return (
    <M3eCard variant="filled" className="pub-post">
      <div slot="content" className="pub-post-content">
        <time className="pub-post-date" dateTime={post.created_at}>{formatDateTime(post.created_at)}</time>
        {post.body && <p className="pub-post-body">{post.body}</p>}
        {images.length > 0 && (
          <div className={`pub-post-images count-${Math.min(images.length, 4)}`}>
            {images.map((image) => (
              <div className="pub-post-image" key={image.id}>
                <img
                  src={image.path}
                  alt=""
                  loading="lazy"
                  onError={(e) => { e.currentTarget.style.display = 'none' }}
                />
              </div>
            ))}
          </div>
        )}
        <div className="pub-post-stats">
          <span><M3eIcon variant="rounded" name="favorite" /> {post.likes ?? 0}</span>
          <span><M3eIcon variant="rounded" name="chat_bubble" /> {post.comments ?? 0}</span>
        </div>
      </div>
    </M3eCard>
  )
}

export default function PublicProfilePage({ initialUsername = '' }) {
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
        setProfile(null)
        setError('')
        setSearched(false)
        return
      }
      if (path.startsWith('/u/')) {
        let name = path.slice(3)
        try { name = decodeURIComponent(name) } catch { /* keep raw */ }
        load(name, { updateUrl: false })
      }
    }
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [load])

  const nameMarks = profile
    ? (profile.badges || []).filter((b) => /\/(Verified|MaxVerified)\.png$/i.test(b))
    : []
  const otherBadges = profile
    ? (profile.badges || []).filter((b) => !/\/(Verified|MaxVerified)\.png$/i.test(b))
    : []
  const posts = profile?.posts_list || []

  return (
    <div className="pub-page">
      <header className="pub-top">
        <a href="/" aria-label="Kittee Plus — на главную">
          <img className="logo" src="/assets/TextLogo.png" alt="Kittee Plus" />
        </a>
        <M3eButton variant="tonal" size="small" shape="round" href="/">
          <M3eIcon slot="leading" variant="rounded" name="arrow_back" />
          На главную
        </M3eButton>
      </header>

      {error && (
        <M3eCallout variant="error" className="pub-error">
          <span slot="label">Ошибка</span>{error}
        </M3eCallout>
      )}

      {busy && <p className="muted pub-loading">Загрузка профиля…</p>}

      {!busy && !searched && !error && (
        <p className="muted pub-empty">Укажите username в адресе страницы: /u/username</p>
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

            {formatDate(profile.created_at) && (
              <p className="muted pub-note">На Kittee Plus с {formatDate(profile.created_at)}.</p>
            )}
          </div>
        </M3eCard>
      )}

      {!busy && profile && (
        <section className="pub-posts" aria-label="Публикации">
          {posts.length > 0 ? (
            posts.map((post) => <PublicPostCard key={post.id} post={post} />)
          ) : (
            <div className="pub-no-posts">
              <div className="pub-no-posts-art">
                <EmptyPostsAnimation />
              </div>
              <div className="pub-no-posts-copy">
                <span className="pub-no-posts-title">
                  <M3eIcon variant="rounded" name="inbox" />
                  Публикаций пока нет
                </span>
                <p className="pub-no-posts-text">
                  <strong>опаньки</strong> у пользователя нету публикаций! жалко что мы не можем попросить его написать пост
                </p>
              </div>
            </div>
          )}
        </section>
      )}
    </div>
  )
}
