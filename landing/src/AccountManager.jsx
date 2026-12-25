import { useCallback, useEffect, useRef, useState } from 'react'
import { M3eAvatar } from '@m3e/react/avatar'
import { M3eBadge } from '@m3e/react/badge'
import { M3eButton } from '@m3e/react/button'
import { M3eCallout } from '@m3e/react/callout'
import { M3eCard } from '@m3e/react/card'
import { M3eDivider } from '@m3e/react/divider'
import { M3eIcon } from '@m3e/react/icon'
import { M3eList, M3eListItem } from '@m3e/react/list'

const API = '/api/v1'
const TOKEN_KEY = 'kitteeplus_token'
const DEFAULT_AVATAR = '/assets/noavatar.png'
const DEFAULT_BANNER = '/assets/standartbanner.png'

const ERROR_TEXT = {
  invalid_credentials: 'Неверный логин или пароль',
  email_not_verified: 'Почта не подтверждена — проверьте письмо',
  account_banned: 'Аккаунт заблокирован',
  registration_disabled: 'Регистрация на этом инстансе выключена',
  conflict: 'Почта или юзернейм уже заняты',
  weak_password: 'Пароль должен быть минимум 8 символов',
  invalid_email: 'Некорректная почта',
  invalid_login: 'Юзернейм: 3–32 символа (буквы, цифры, _)',
  invalid_current_password: 'Неверный текущий пароль',
  invalid_display_name: 'Имя: от 1 до 64 символов',
}

const PRIVACY_FIELDS = [
  { key: 'who_can_view_posts', label: 'Кто видит мои посты' },
  { key: 'profile_type', label: 'Тип профиля' },
  { key: 'who_can_message_first', label: 'Кто может написать первым' },
  { key: 'who_can_friend_request', label: 'Кто может добавить в друзья' },
  { key: 'who_can_comment', label: 'Кто может комментировать' },
]

const OPTION_LABELS = {
  all: 'Все',
  friends: 'Друзья',
  friends_of_friends: 'Друзья друзей',
  request: 'По заявке',
  nobody: 'Никто',
  public: 'Открытый',
  private: 'Закрытый',
}

const DEFAULT_OPTIONS = {
  who_can_message_first: ['all', 'request', 'nobody'],
  who_can_friend_request: ['all', 'friends_of_friends', 'nobody'],
  who_can_comment: ['all', 'friends', 'nobody'],
  who_can_view_posts: ['all', 'friends', 'friends_of_friends'],
  profile_type: ['public', 'private'],
}

function getToken() {
  return localStorage.getItem(TOKEN_KEY) || ''
}

function setStoredToken(token) {
  if (token) localStorage.setItem(TOKEN_KEY, token)
  else localStorage.removeItem(TOKEN_KEY)
}

async function api(path, { method = 'GET', body, auth = true } = {}) {
  const headers = { 'Content-Type': 'application/json' }
  const token = getToken()
  if (auth && token) headers.Authorization = `Bearer ${token}`
  let response
  try {
    response = await fetch(API + path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    })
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

async function apiUpload(path, file) {
  const token = getToken()
  const form = new FormData()
  form.append('file', file)
  let response
  try {
    response = await fetch(API + path, {
      method: 'POST',
      headers: token ? { Authorization: `Bearer ${token}` } : undefined,
      body: form,
    })
  } catch {
    throw new Error('Не удалось загрузить файл')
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

function formatDate(iso) {
  if (!iso) return ''
  const d = new Date(iso)
  if (isNaN(d.getTime())) return String(iso)
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(d)
}

function displayName(u) {
  return (u?.display_name || u?.display_username || u?.displayusername || u?.name || '').trim() || u?.login || ''
}

function Avatar({ url, size = 40 }) {
  return (
    <M3eAvatar className="avatar" style={{ '--m3e-avatar-size': `${size}px` }}>
      <img
        src={url || DEFAULT_AVATAR}
        alt=""
        onError={(e) => { if (!e.currentTarget.src.includes(DEFAULT_AVATAR)) e.currentTarget.src = DEFAULT_AVATAR }}
      />
    </M3eAvatar>
  )
}

function Field({ id, label, type = 'text', value, onChange, autoComplete, placeholder }) {
  return (
    <label className="acct-field" htmlFor={id}>
      <span>{label}</span>
      <input
        id={id}
        className="acct-input"
        type={type}
        value={value}
        placeholder={placeholder || label}
        autoComplete={autoComplete}
        onChange={(e) => onChange(e.target.value)}
      />
    </label>
  )
}

export default function AccountManager({ onClose }) {
  const [config, setConfig] = useState(null)
  const [token, setToken] = useState(getToken())
  const [me, setMe] = useState(null)
  const [profile, setProfile] = useState(null)
  const [authMode, setAuthMode] = useState('login')
  const [loginForm, setLoginForm] = useState({ identifier: '', password: '' })
  const [regForm, setRegForm] = useState({ email: '', login: '', password: '', confirm: '' })
  const [resendEmail, setResendEmail] = useState('')
  const [showResend, setShowResend] = useState(false)
  const [tab, setTab] = useState('profile')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  const [privacy, setPrivacy] = useState(null)
  const [privacyOptions, setPrivacyOptions] = useState(DEFAULT_OPTIONS)
  const [posts, setPosts] = useState([])
  const [postBody, setPostBody] = useState('')
  const [postFiles, setPostFiles] = useState([])
  const [postPreviews, setPostPreviews] = useState([])
  const [tokens, setTokens] = useState([])
  const [tokenName, setTokenName] = useState('')
  const [newToken, setNewToken] = useState('')
  const [displayNameInput, setDisplayNameInput] = useState('')
  const [passwordForm, setPasswordForm] = useState({ current: '', next: '', confirm: '' })
  const [addedEmail, setAddedEmail] = useState('')
  const avatarInput = useRef(null)
  const bannerInput = useRef(null)
  const postInput = useRef(null)

  const clearMessages = () => { setError(''); setNotice('') }

  const fail = (e) => {
    setError(e?.message || 'Ошибка')
    if (e?.code === 'email_not_verified' && loginForm.identifier.includes('@')) {
      setResendEmail(loginForm.identifier.trim())
      setShowResend(true)
    }
  }

  useEffect(() => {
    fetch('/config', { cache: 'no-store' })
      .then((r) => r.ok ? r.json() : null)
      .then((d) => { if (d) setConfig(d) })
      .catch(() => {})
  }, [])

  const logout = useCallback((message = '') => {
    setStoredToken('')
    setToken('')
    setMe(null)
    setProfile(null)
    setPrivacy(null)
    setPosts([])
    setTokens([])
    setNewToken('')
    setPostBody('')
    setPostFiles([])
    setPostPreviews([])
    setPasswordForm({ current: '', next: '', confirm: '' })
    setAddedEmail('')
    setError('')
    if (message) setNotice(message)
  }, [])

  const loadAccount = useCallback(async () => {
    if (!getToken()) return
    try {
      const meData = await api('/me')
      setMe(meData)
      setDisplayNameInput(meData.display_name || meData.login || '')
      const prof = await api(`/users/${meData.id}/profile`)
      setProfile(prof)
    } catch (e) {
      if (e.status === 401) logout()
      else setError(e.message)
    }
  }, [logout])

  useEffect(() => {
    const params = new URLSearchParams(window.location.search)
    const verifyToken = params.get('token')
    const onVerifyPage = window.location.pathname === '/verify'
    if (!verifyToken) {
      if (onVerifyPage) {
        setError('Ссылка подтверждения неполная: отсутствует токен')
        window.history.replaceState({}, '', '/')
      }
      return
    }
    api(`/verify?token=${encodeURIComponent(verifyToken)}`, { auth: false })
      .then(() => {
        setNotice('Почта подтверждена — теперь можно войти')
        window.history.replaceState({}, '', '/')
      })
      .catch((e) => {
        setError(e.message)
        window.history.replaceState({}, '', '/')
      })
  }, [])

  useEffect(() => {
    if (token) loadAccount()
  }, [token, loadAccount])

  const loadTab = useCallback(async (activeTab) => {
    if (!me) return
    try {
      if (activeTab === 'posts') {
        const data = await api(`/users/${me.id}/posts`)
        setPosts(data.posts || [])
      } else if (activeTab === 'privacy') {
        const data = await api('/privacy')
        setPrivacy({
          who_can_view_posts: data.who_can_view_posts,
          profile_type: data.profile_type,
          who_can_message_first: data.who_can_message_first,
          who_can_friend_request: data.who_can_friend_request,
          who_can_comment: data.who_can_comment,
        })
        if (data.options) setPrivacyOptions({ ...DEFAULT_OPTIONS, ...data.options })
      } else if (activeTab === 'mcp') {
        const data = await api('/mcp/tokens')
        setTokens(data.tokens || [])
      }
    } catch (e) {
      setError(e.message)
    }
  }, [me])

  useEffect(() => {
    if (me && tab && tab !== 'profile') loadTab(tab)
  }, [me, tab, loadTab])

  async function run(action, success) {
    clearMessages()
    setBusy(true)
    try {
      await action()
      if (success) setNotice(success)
    } catch (e) {
      fail(e)
    } finally {
      setBusy(false)
    }
  }

  const submitLogin = (e) => {
    e.preventDefault()
    run(async () => {
      const data = await api('/login', { method: 'POST', auth: false, body: loginForm })
      setStoredToken(data.token)
      setToken(data.token)
      setLoginForm({ identifier: '', password: '' })
      setTab('profile')
      setShowResend(false)
      setNotice('Вы вошли в аккаунт')
    })
  }

  const submitRegister = (e) => {
    e.preventDefault()
    clearMessages()
    if (regForm.password !== regForm.confirm) return setError('Пароли не совпадают')
    const email = regForm.email.trim().toLowerCase()
    const login = regForm.login.trim()
    if (!email.includes('@')) return setError('Введите корректную почту')
    if (!/^[A-Za-z0-9_]{3,32}$/.test(login)) return setError('Юзернейм: 3–32 символа (буквы, цифры, _)')
    if (regForm.password.length < 8) return setError('Пароль должен быть минимум 8 символов')
    run(async () => {
      await api('/register', { method: 'POST', auth: false, body: { email, login, password: regForm.password } })
      setResendEmail(email)
      setLoginForm({ identifier: email, password: '' })
      setRegForm({ email: '', login: '', password: '', confirm: '' })
      if (!config?.require_email_verification) {
        try {
          const data = await api('/login', { method: 'POST', auth: false, body: { identifier: login, password: regForm.password } })
          setStoredToken(data.token)
          setToken(data.token)
          setNotice('Аккаунт создан — вы вошли')
          return
        } catch { /* требуют подтверждение или другую ошибку покажем при входе */ }
      }
      setAuthMode('login')
      setShowResend(true)
      setNotice(`Аккаунт создан. ${config?.require_email_verification ? 'Подтвердите почту по ссылке из письма, затем войдите.' : 'Теперь войдите в аккаунт.'}`)
    })
  }

  const resendVerificationFor = (emailValue) => {
    const email = emailValue.trim().toLowerCase()
    if (!email) return setError('Укажите почту')
    run(async () => {
      await api('/resend-verification', { method: 'POST', auth: false, body: { email } })
    }, 'Если аккаунт с такой почтой существует и не подтверждён, письмо отправлено ещё раз')
  }

  const resendVerification = () => resendVerificationFor(resendEmail)

  const saveEmail = () => {
    clearMessages()
    const email = addedEmail.trim().toLowerCase()
    if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) return setError('Введите корректную почту')
    run(async () => {
      const data = await api('/me/email', { method: 'POST', body: { email } })
      setAddedEmail('')
      await loadAccount()
      setNotice(data.verification_sent
        ? 'Почта добавлена — подтвердите её по ссылке из письма'
        : 'Почта добавлена')
    })
  }

  const uploadImage = (kind, event, apply) => {
    const file = event.target.files?.[0]
    event.target.value = ''
    if (!file) return
    run(async () => {
      const data = await apiUpload(`/${kind}`, file)
      apply(data)
      await loadAccount()
    }, kind === 'avatar' ? 'Аватар обновлён' : 'Баннер обновлён')
  }

  const saveDisplayName = () => {
    run(async () => {
      await api('/me', { method: 'PATCH', body: { display_name: displayNameInput.trim() } })
      await loadAccount()
    }, 'Имя профиля сохранено')
  }

  const savePassword = () => {
    clearMessages()
    if (passwordForm.next.length < 8) return setError('Новый пароль должен быть минимум 8 символов')
    if (passwordForm.next !== passwordForm.confirm) return setError('Новые пароли не совпадают')
    run(async () => {
      await api('/me/password', {
        method: 'POST',
        body: { current_password: passwordForm.current, new_password: passwordForm.next },
      })
      setPasswordForm({ current: '', next: '', confirm: '' })
    }, 'Пароль изменён')
  }

  const pickPostPhotos = (event) => {
    const files = Array.from(event.target.files || []).slice(0, 4)
    postPreviews.forEach((p) => URL.revokeObjectURL(p.url))
    setPostFiles(files)
    setPostPreviews(files.map((f) => ({ name: f.name, url: URL.createObjectURL(f) })))
    event.target.value = ''
  }

  const removePostPhoto = (index) => {
    URL.revokeObjectURL(postPreviews[index].url)
    setPostPreviews(postPreviews.filter((_, i) => i !== index))
    setPostFiles(postFiles.filter((_, i) => i !== index))
  }

  const submitPost = () => {
    clearMessages()
    if (!postBody.trim()) return setError('Введите текст поста')
    run(async () => {
      const imageIds = []
      for (const file of postFiles) {
        const uploaded = await apiUpload('/upload', file)
        imageIds.push(uploaded.id)
      }
      await api('/posts', { method: 'POST', body: { body: postBody.trim(), image_ids: imageIds } })
      postPreviews.forEach((p) => URL.revokeObjectURL(p.url))
      setPostBody('')
      setPostFiles([])
      setPostPreviews([])
      const data = await api(`/users/${me.id}/posts`)
      setPosts(data.posts || [])
    }, 'Пост опубликован')
  }

  const savePrivacy = () => {
    if (!privacy) return
    run(async () => {
      const data = await api('/privacy', { method: 'PATCH', body: privacy })
      setPrivacy({
        who_can_view_posts: data.who_can_view_posts,
        profile_type: data.profile_type,
        who_can_message_first: data.who_can_message_first,
        who_can_friend_request: data.who_can_friend_request,
        who_can_comment: data.who_can_comment,
      })
      if (data.options) setPrivacyOptions({ ...DEFAULT_OPTIONS, ...data.options })
    }, 'Настройки приватности сохранены')
  }

  const createToken = () => {
    run(async () => {
      const data = await api('/mcp/tokens', { method: 'POST', body: { name: tokenName.trim() } })
      setNewToken(data.token)
      setTokenName('')
      const list = await api('/mcp/tokens')
      setTokens(list.tokens || [])
    }, 'MCP-токен создан — сохраните его, он показывается один раз')
  }

  const revokeToken = (id) => {
    run(async () => {
      await api(`/mcp/tokens/${id}`, { method: 'DELETE' })
      const list = await api('/mcp/tokens')
      setTokens(list.tokens || [])
    }, 'Токен отозван')
  }

  const copyText = async (text) => {
    try {
      await navigator.clipboard.writeText(text)
      setNotice('Скопировано')
    } catch {
      setError('Не удалось скопировать — выделите текст вручную')
    }
  }

  const registrationDisabled = config && config.registration_enabled === false

  return (
    <M3eCard variant="filled" className="acct-card">
      <div slot="content" className="acct-content">
        <div className="acct-head">
          <div>
            <div className="panel-head acct-title">
              <M3eIcon variant="rounded" name="manage_accounts" />
              <h2>Менеджер аккаунта</h2>
            </div>
            <p className="muted acct-sub">
              Создайте аккаунт или управляйте им прямо с компьютера — устанавливать приложение не обязательно.
            </p>
          </div>
          <div className="acct-head-actions">
            {me && (
              <M3eButton variant="outlined" size="small" shape="round" onClick={() => logout('Вы вышли из аккаунта')}>
                <M3eIcon slot="leading" variant="rounded" name="logout" />
                Выйти
              </M3eButton>
            )}
            {onClose && (
              <button type="button" className="acct-close" aria-label="Закрыть менеджер аккаунта" onClick={onClose}>×</button>
            )}
          </div>
        </div>

        {error && (
          <M3eCallout variant="error" className="acct-callout">
            <span slot="label">Ошибка</span>
            {error}
          </M3eCallout>
        )}
        {notice && (
          <M3eCallout variant="info" className="acct-callout">
            <span slot="label">Готово</span>
            {notice}
          </M3eCallout>
        )}

        {!me && (
          <div className="acct-auth">
            <div className="acct-mode-row">
              <M3eButton
                variant={authMode === 'login' ? 'filled' : 'text'}
                size="small"
                shape="round"
                onClick={() => { setAuthMode('login'); clearMessages() }}
              >Войти</M3eButton>
              <M3eButton
                variant={authMode === 'register' ? 'filled' : 'text'}
                size="small"
                shape="round"
                disabled={registrationDisabled}
                onClick={() => { setAuthMode('register'); clearMessages() }}
              >Регистрация</M3eButton>
            </div>

            {authMode === 'login' && (
              <form className="acct-form" onSubmit={submitLogin} noValidate>
                <Field id="acct-login-id" label="Юзернейм или почта" autoComplete="username"
                  value={loginForm.identifier} onChange={(v) => setLoginForm({ ...loginForm, identifier: v })} />
                <Field id="acct-login-pass" label="Пароль" type="password" autoComplete="current-password"
                  value={loginForm.password} onChange={(v) => setLoginForm({ ...loginForm, password: v })} />
                <div className="acct-actions">
                  <M3eButton variant="filled" size="medium" shape="round" type="button" disabled={busy} onClick={submitLogin}>Войти</M3eButton>
                  <M3eButton variant="text" size="small" type="button" onClick={() => { setShowResend((v) => !v); clearMessages() }}>
                    Не пришло письмо с подтверждением?
                  </M3eButton>
                </div>
                {showResend && (
                  <div className="acct-resend">
                    <Field id="acct-resend-email" label="Почта для повторного письма" type="email" autoComplete="email"
                      value={resendEmail} onChange={setResendEmail} />
                    <M3eButton variant="tonal" size="small" shape="round" type="button" disabled={busy} onClick={resendVerification}>
                      Отправить письмо ещё раз
                    </M3eButton>
                  </div>
                )}
              </form>
            )}

            {authMode === 'register' && (
              <form className="acct-form" onSubmit={submitRegister} noValidate>
                {registrationDisabled && (
                  <M3eCallout variant="warning">
                    <span slot="label">Регистрация</span>
                    {config.registration_disabled_reason || 'Регистрация на этом инстансе выключена'}
                  </M3eCallout>
                )}
                <div className="acct-grid-2">
                  <Field id="acct-reg-email" label="Почта" type="email" autoComplete="email"
                    value={regForm.email} onChange={(v) => setRegForm({ ...regForm, email: v })} />
                  <Field id="acct-reg-login" label="Юзернейм" autoComplete="username"
                    value={regForm.login} onChange={(v) => setRegForm({ ...regForm, login: v })} />
                </div>
                <div className="acct-grid-2">
                  <Field id="acct-reg-pass" label="Пароль" type="password" autoComplete="new-password"
                    value={regForm.password} onChange={(v) => setRegForm({ ...regForm, password: v })} />
                  <Field id="acct-reg-confirm" label="Повторите пароль" type="password" autoComplete="new-password"
                    value={regForm.confirm} onChange={(v) => setRegForm({ ...regForm, confirm: v })} />
                </div>
                <p className="muted acct-hint">Юзернейм: 3–32 символа, буквы, цифры и _. Пароль — минимум 8 символов.</p>
                <div className="acct-actions">
                  <M3eButton variant="filled" size="medium" shape="round" type="button" disabled={busy || registrationDisabled} onClick={submitRegister}>
                    Создать аккаунт
                  </M3eButton>
                </div>
              </form>
            )}
          </div>
        )}

        {me && !me.email && (
          <div className="acct-email-prompt">
            <div className="panel-head">
              <M3eIcon variant="rounded" name="mark_email_unread" />
              <h3>Укажите почту</h3>
            </div>
            <p className="muted acct-sub">
              На аккаунте не указана почта. Добавьте её — на неё придёт письмо для подтверждения,
              а также она понадобится для входа и восстановления доступа.
            </p>
            <div className="acct-inline-form">
              <Field id="acct-add-email" label="Почта" type="email" autoComplete="email"
                value={addedEmail} onChange={setAddedEmail} />
              <M3eButton variant="filled" size="small" shape="round" disabled={busy || !addedEmail.trim()} onClick={saveEmail}>
                Сохранить почту
              </M3eButton>
            </div>
          </div>
        )}

        {me && me.email && profile && (
          <div className="acct-panel">
            <div className="acct-identity">
              <Avatar url={profile.avatar_url || me.avatar_url} size={56} />
              <div className="acct-identity-text">
                <strong>{displayName(profile) || 'Без имени'}</strong>
                <span className="muted">@{me.login} · {me.email || 'без почты'}</span>
                <div className="acct-badges">
                  {me.email_verified && <M3eBadge size="small">Почта подтверждена</M3eBadge>}
                  {profile.kv && <M3eBadge size="small">KV</M3eBadge>}
                  {profile.badges?.map((b) => <img key={b} src={b} alt="" />)}
                </div>
              </div>
            </div>

            {me.email && !me.email_verified && (
              <M3eCallout variant="warning" className="acct-callout">
                <span slot="label">Почта не подтверждена</span>
                <div className="acct-verify-row">
                  <span>Подтвердите {me.email} по ссылке из письма.</span>
                  <M3eButton variant="tonal" size="small" shape="round" disabled={busy}
                    onClick={() => resendVerificationFor(me.email)}>
                    Отправить ещё раз
                  </M3eButton>
                </div>
              </M3eCallout>
            )}

            <div className="acct-tabs">
              {[
                ['profile', 'Профиль', 'person'],
                ['posts', 'Публикации', 'article'],
                ['privacy', 'Приватность', 'lock'],
                ['mcp', 'MCP-токены', 'key'],
              ].map(([key, label, icon]) => (
                <M3eButton
                  key={key}
                  variant={tab === key ? 'filled' : 'tonal'}
                  size="small"
                  shape="round"
                  onClick={() => { setTab(key); clearMessages() }}
                >
                  <M3eIcon slot="leading" variant="rounded" name={icon} />
                  {label}
                </M3eButton>
              ))}
            </div>

            {tab === 'profile' && (
              <div className="acct-tab-body">
                <div className="acct-banner-wrap">
                  <img className="acct-banner" src={profile.banner_url || DEFAULT_BANNER} alt="Баннер профиля"
                    onError={(e) => { if (!e.currentTarget.src.includes(DEFAULT_BANNER)) e.currentTarget.src = DEFAULT_BANNER }} />
                  <M3eButton variant="tonal" size="small" shape="round" className="acct-banner-btn"
                    disabled={busy} onClick={() => bannerInput.current?.click()}>
                    <M3eIcon slot="leading" variant="rounded" name="photo_library" />
                    Сменить баннер
                  </M3eButton>
                  <input ref={bannerInput} type="file" accept="image/*" hidden
                    onChange={(e) => uploadImage('banner', e, (d) => setProfile((p) => ({ ...p, banner_url: d.banner_url })))} />
                </div>

                <div className="acct-profile-row">
                  <div className="acct-avatar-edit">
                    <Avatar url={profile.avatar_url || me.avatar_url} size={72} />
                    <M3eButton variant="tonal" size="small" shape="round" disabled={busy} onClick={() => avatarInput.current?.click()}>
                      Сменить аватар
                    </M3eButton>
                    <input ref={avatarInput} type="file" accept="image/*" hidden
                      onChange={(e) => uploadImage('avatar', e, (d) => setProfile((p) => ({ ...p, avatar_url: d.avatar_url })))} />
                  </div>
                  <div className="acct-stats">
                    <div><b>{profile.posts ?? 0}</b><span>постов</span></div>
                    <div><b>{profile.followers ?? 0}</b><span>подписчиков</span></div>
                    <div><b>{profile.following ?? 0}</b><span>подписок</span></div>
                  </div>
                </div>

                <M3eDivider />

                <div className="acct-section">
                  <h3>Имя профиля</h3>
                  <div className="acct-inline-form">
                    <Field id="acct-display-name" label="Отображаемое имя" value={displayNameInput} onChange={setDisplayNameInput} />
                    <M3eButton variant="filled" size="small" shape="round" disabled={busy || !displayNameInput.trim()} onClick={saveDisplayName}>
                      Сохранить
                    </M3eButton>
                  </div>
                </div>

                <div className="acct-section">
                  <h3>Смена пароля</h3>
                  <div className="acct-grid-3">
                    <Field id="acct-cur-pass" label="Текущий пароль" type="password" autoComplete="current-password"
                      value={passwordForm.current} onChange={(v) => setPasswordForm({ ...passwordForm, current: v })} />
                    <Field id="acct-new-pass" label="Новый пароль" type="password" autoComplete="new-password"
                      value={passwordForm.next} onChange={(v) => setPasswordForm({ ...passwordForm, next: v })} />
                    <Field id="acct-new-pass2" label="Повторите новый" type="password" autoComplete="new-password"
                      value={passwordForm.confirm} onChange={(v) => setPasswordForm({ ...passwordForm, confirm: v })} />
                  </div>
                  <M3eButton variant="tonal" size="small" shape="round" disabled={busy || !passwordForm.current || !passwordForm.next}
                    onClick={savePassword}>
                    Изменить пароль
                  </M3eButton>
                </div>
              </div>
            )}

            {tab === 'posts' && (
              <div className="acct-tab-body">
                <div className="acct-section">
                  <h3>Новый пост</h3>
                  <textarea
                    className="acct-textarea"
                    placeholder="Что нового?"
                    rows={4}
                    maxLength={10000}
                    value={postBody}
                    onChange={(e) => setPostBody(e.target.value)}
                  />
                  <div className="acct-counter">{postBody.length} / 10000</div>
                  <div className="acct-photos">
                    {postPreviews.map((preview, index) => (
                      <div className="acct-photo" key={preview.url}>
                        <img src={preview.url} alt={preview.name} />
                        <button type="button" aria-label="Удалить фото" onClick={() => removePostPhoto(index)}>×</button>
                      </div>
                    ))}
                    {postPreviews.length < 4 && (
                      <button type="button" className="acct-photo-add" onClick={() => postInput.current?.click()}>
                        <M3eIcon variant="rounded" name="add_photo_alternate" />
                        <span>Фото {postPreviews.length}/4</span>
                      </button>
                    )}
                  </div>
                  <input ref={postInput} type="file" accept="image/*" multiple hidden onChange={pickPostPhotos} />
                  <div className="acct-actions">
                    <M3eButton variant="filled" size="small" shape="round" disabled={busy || !postBody.trim()} onClick={submitPost}>
                      Опубликовать
                    </M3eButton>
                  </div>
                </div>

                <M3eDivider />

                <div className="acct-section">
                  <h3>Мои публикации</h3>
                  {posts.length === 0 && <p className="muted">Публикаций пока нет.</p>}
                  <M3eList className="acct-list">
                    {posts.map((post) => (
                      <M3eListItem key={post.id} className="acct-post-item">
                        <div className="acct-post-body">{post.body}</div>
                        <div slot="supporting-text" className="muted">
                          {formatDate(post.created_at)} · ♥ {post.likes ?? 0} · 💬 {post.comments ?? 0}
                        </div>
                      </M3eListItem>
                    ))}
                  </M3eList>
                </div>
              </div>
            )}

            {tab === 'privacy' && (
              <div className="acct-tab-body">
                {!privacy && <p className="muted">Загрузка настроек…</p>}
                {privacy && (
                  <>
                    <div className="acct-privacy-grid">
                      {PRIVACY_FIELDS.map(({ key, label }) => (
                        <label key={key} className="acct-field" htmlFor={`privacy-${key}`}>
                          <span>{label}</span>
                          <select
                            id={`privacy-${key}`}
                            className="acct-input acct-select"
                            value={privacy[key] || ''}
                            onChange={(e) => setPrivacy({ ...privacy, [key]: e.target.value })}
                          >
                            {(privacyOptions[key] || []).map((opt) => (
                              <option key={opt} value={opt}>{OPTION_LABELS[opt] || opt}</option>
                            ))}
                          </select>
                        </label>
                      ))}
                    </div>
                    <div className="acct-actions">
                      <M3eButton variant="filled" size="small" shape="round" disabled={busy} onClick={savePrivacy}>
                        Сохранить настройки
                      </M3eButton>
                    </div>
                  </>
                )}
              </div>
            )}

            {tab === 'mcp' && (
              <div className="acct-tab-body">
                <div className="acct-section">
                  <h3>Создать MCP-токен</h3>
                  <p className="muted acct-hint">
                    Токен нужен для подключения MCP-клиентов и агентов. Он показывается один раз — сразу сохраните его.
                  </p>
                  <div className="acct-inline-form">
                    <Field id="acct-token-name" label="Название токена" value={tokenName} onChange={setTokenName} />
                    <M3eButton variant="filled" size="small" shape="round" disabled={busy} onClick={createToken}>
                      Создать
                    </M3eButton>
                  </div>
                  {newToken && (
                    <div className="acct-new-token">
                      <span className="muted">Новый токен (показывается один раз):</span>
                      <code>{newToken}</code>
                      <M3eButton variant="tonal" size="small" shape="round" onClick={() => copyText(newToken)}>Скопировать</M3eButton>
                    </div>
                  )}
                </div>
                <M3eDivider />
                <div className="acct-section">
                  <h3>Мои токены</h3>
                  {tokens.length === 0 && <p className="muted">Токенов пока нет.</p>}
                  <M3eList className="acct-list">
                    {tokens.map((t) => (
                      <M3eListItem key={t.id} className="acct-token-item">
                        <M3eIcon slot="leading" variant="rounded" name="key" />
                        <div>{t.name}</div>
                        <div slot="supporting-text" className="muted">
                          {t.revoked ? 'Отозван' : 'Активен'} · создан {formatDate(t.created_at)}
                          {t.last_used_at ? ` · использован ${formatDate(t.last_used_at)}` : ''}
                        </div>
                        {!t.revoked && (
                          <M3eButton slot="trailing" variant="text" size="small" disabled={busy} onClick={() => revokeToken(t.id)}>
                            Отозвать
                          </M3eButton>
                        )}
                      </M3eListItem>
                    ))}
                  </M3eList>
                </div>
              </div>
            )}
          </div>
        )}
      </div>
    </M3eCard>
  )
}
