import { useCallback, useEffect, useRef, useState } from 'react'
import { M3eAvatar } from '@m3e/react/avatar'
import { M3eButton } from '@m3e/react/button'
import { M3eCallout } from '@m3e/react/callout'
import { M3eCard } from '@m3e/react/card'
import { M3eDivider } from '@m3e/react/divider'
import { M3eIcon } from '@m3e/react/icon'

const API = '/api/v1'
const TOKEN_KEY = 'kitteeplus_token'
const DEFAULT_AVATAR = '/assets/noavatar.png'
const PAGE_SIZE = 25

function detectsMarkdownSyntax(text) {
  return /\*\*|__|~~|`{3,}|\n#{1,6} |\n[-*+] |\n\[[ x]\] |\n> |\n\|/.test(text)
}

const ERROR_TEXT = {
  unauthorized: 'Нужно войти в аккаунт',
  invalid_session: 'Сессия истекла — войдите заново',
  forbidden_admin: 'Недостаточно прав администратора',
  account_banned: 'Аккаунт заблокирован',
  not_found: 'Не найдено',
  cannot_remove_own_admin: 'Нельзя снять права администратора у самого себя',
  cannot_ban_self: 'Нельзя заблокировать самого себя',
  invalid_banned_reason: 'Причина блокировки слишком длинная',
  invalid_body: 'Текст публикации должен быть от 1 до 10000 символов',
  too_many_images: 'Можно прикрепить не больше 4 картинок',
  invalid_image: 'Картинка не найдена или уже использована',
  upload_failed: 'Не удалось загрузить картинку',
}

const TABS = [
  ['overview', 'Обзор', 'dashboard'],
  ['new', 'Новый пост', 'edit'],
  ['client', 'Клиенту', 'system_update'],
  ['users', 'Пользователи', 'group'],
  ['posts', 'Публикации', 'article'],
  ['reports', 'Жалобы', 'flag'],
  ['support', 'Обращения', 'support_agent'],
]

const USER_FILTERS = [
  ['all', 'Все'],
  ['admins', 'Администраторы'],
  ['moderators', 'Модераторы'],
  ['banned', 'Заблокированные'],
  ['muted', 'Заглушённые'],
  ['bots', 'Боты'],
]

const REPORT_STATUSES = [
  ['open', 'Открыта'],
  ['reviewed', 'Просмотрена'],
  ['dismissed', 'Отклонена'],
  ['actioned', 'Действие принято'],
]

const REPORT_STATUS_LABEL = Object.fromEntries(REPORT_STATUSES)

const SUPPORT_STATUS_LABEL = { open: 'Открыто', in_review: 'В работе', resolved: 'Закрыто', rejected: 'Отклонено' }
const SUPPORT_KIND_LABEL = { contact: 'Обращение', ban_appeal: 'Оспаривание бана' }

const TARGET_LABEL = {
  post: 'Публикация',
  comment: 'Комментарий',
  user: 'Пользователь',
  message: 'Сообщение',
}

const USER_FLAGS = [
  ['is_admin', 'Администратор — доступ к админ-панели'],
  ['is_moder', 'Модератор'],
  ['verifica', 'Verified — галочка у имени'],
  ['maxed_verifica', 'Max Verified — максимальная галочка'],
  ['kittee_account', 'Kittee Account'],
  ['is_banned', 'Заблокирован'],
]

function getToken() {
  return localStorage.getItem(TOKEN_KEY) || ''
}

function formatDate(iso) {
  if (!iso) return '—'
  const d = new Date(iso)
  if (isNaN(d.getTime())) return String(iso)
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(d)
}

function displayName(u) {
  return (u?.display_name || u?.displayusername || u?.name || '').trim() || u?.login || 'Без имени'
}

function badgesFor(u) {
  const list = []
  if (u.is_admin) list.push('/assets/badge/Admin.png')
  if (u.is_moder) list.push('/assets/badge/Moderator.png')
  if (u.verifica) list.push('/assets/badge/Verified.png')
  if (u.maxed_verifica || u.maxVerified) list.push('/assets/badge/MaxVerified.png')
  if (u.kittee_account) list.push('/assets/badge/KitteeAccount.png')
  return list
}

async function api(path, { method = 'GET', body } = {}) {
  const token = getToken()
  const headers = { 'Content-Type': 'application/json' }
  if (token) headers.Authorization = `Bearer ${token}`
  let response
  try {
    response = await fetch(API + path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      cache: 'no-store',
    })
  } catch {
    throw new Error('Не удалось связаться с сервером')
  }
  let data = {}
  try { data = await response.json() } catch { /* пустой ответ */ }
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
    throw new Error('Не удалось загрузить картинку')
  }
  let data = {}
  try { data = await response.json() } catch { /* пустой ответ */ }
  if (!response.ok) {
    const err = new Error(ERROR_TEXT[data.code] || data.error || `Ошибка ${response.status}`)
    err.code = data.code
    err.status = response.status
    throw err
  }
  return data
}

function Avatar({ url, size = 38 }) {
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

function Pager({ total, offset, loaded, onChange, busy }) {
  if (total <= PAGE_SIZE) {
    return <p className="muted adm-count">Всего: {total}</p>
  }
  const from = total === 0 ? 0 : offset + 1
  const to = Math.min(offset + loaded, total)
  return (
    <div className="adm-pager">
      <span className="muted adm-count">{from}–{to} из {total}</span>
      <div className="adm-pager-btns">
        <M3eButton variant="tonal" size="small" shape="round" disabled={busy || offset <= 0}
          onClick={() => onChange(Math.max(0, offset - PAGE_SIZE))}>
          Назад
        </M3eButton>
        <M3eButton variant="tonal" size="small" shape="round" disabled={busy || offset + loaded >= total}
          onClick={() => onChange(offset + PAGE_SIZE)}>
          Вперёд
        </M3eButton>
      </div>
    </div>
  )
}

export default function AdminPanel() {
  const [authState, setAuthState] = useState('checking')
  const [me, setMe] = useState(null)
  const [authError, setAuthError] = useState('')
  const [tab, setTab] = useState('overview')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [actionBusy, setActionBusy] = useState(false)

  const [overview, setOverview] = useState(null)
  const [overviewBusy, setOverviewBusy] = useState(false)

  const [composeBody, setComposeBody] = useState('')
  const [composePhotos, setComposePhotos] = useState([])
  const [composeBusy, setComposeBusy] = useState(false)
  const [previewHtml, setPreviewHtml] = useState('')
  const [previewBusy, setPreviewBusy] = useState(false)
  const [previewCommand, setPreviewCommand] = useState(null)
  const [markdownEnabled, setMarkdownEnabled] = useState(true)
  const previewSeq = useRef(0)

  const [commandForm, setCommandForm] = useState({ command: 'Client/Update', version: '', url: '', title: '', text: '' })
  const [commandBusy, setCommandBusy] = useState(false)

  const [userSearch, setUserSearch] = useState('')
  const [userQuery, setUserQuery] = useState('')
  const [userFilter, setUserFilter] = useState('all')
  const [userOffset, setUserOffset] = useState(0)
  const [users, setUsers] = useState({ items: [], total: 0 })
  const [usersBusy, setUsersBusy] = useState(false)
  const [selectedUser, setSelectedUser] = useState(null)
  const [muteHours, setMuteHours] = useState('')

  const [postSearch, setPostSearch] = useState('')
  const [postQuery, setPostQuery] = useState('')
  const [postOffset, setPostOffset] = useState(0)
  const [posts, setPosts] = useState({ items: [], total: 0 })
  const [postsBusy, setPostsBusy] = useState(false)
  const [confirmPostId, setConfirmPostId] = useState(null)

  const [reportStatus, setReportStatus] = useState('all')
  const [reportOffset, setReportOffset] = useState(0)
  const [reports, setReports] = useState({ items: [], total: 0 })
  const [reportsBusy, setReportsBusy] = useState(false)
  const [reportDeleteId, setReportDeleteId] = useState(null)

  const [supportStatus, setSupportStatus] = useState('all')
  const [supportMessages, setSupportMessages] = useState([])
  const [supportBusy, setSupportBusy] = useState(false)
  const [supportDrafts, setSupportDrafts] = useState({})

  const clearMessages = () => { setError(''); setNotice('') }

  useEffect(() => {
    const body = composeBody.trim()
    if (!body) {
      previewSeq.current++
      setPreviewHtml('')
      setPreviewBusy(false)
      setPreviewCommand(null)
      return () => {}
    }
    const seq = ++previewSeq.current
    const timer = setTimeout(async () => {
      setPreviewBusy(true)
      try {
        const data = await api('/admin/posts/preview', {
          method: 'POST',
          body: { body, markdown: markdownEnabled },
        })
        if (seq === previewSeq.current) {
          setPreviewHtml(data.html || '')
          setPreviewCommand(data.client_command || null)
        }
      } catch (e) {
        if (seq === previewSeq.current) {
          setPreviewHtml('')
          setPreviewCommand(null)
        }
      } finally {
        if (seq === previewSeq.current) setPreviewBusy(false)
      }
    }, 400)
    return () => {
      clearTimeout(timer)
      if (seq === previewSeq.current) previewSeq.current++
    }
  }, [composeBody, markdownEnabled])

  useEffect(() => {
    let active = true
    document.title = 'Админ-панель · Kittee Plus'
    if (!getToken()) {
      setAuthState('denied')
      setAuthError('Войдите в аккаунт администратора через менеджер аккаунта на главной.')
      return () => { active = false }
    }
    api('/me')
      .then((data) => {
        if (!active) return
        if (!data.is_admin) {
          setAuthState('denied')
          setAuthError('Недостаточно прав: этот аккаунт не является администратором.')
          return
        }
        setMe(data)
        setAuthState('ok')
      })
      .catch((e) => {
        if (!active) return
        setAuthState('denied')
        setAuthError(e.message)
      })
    return () => { active = false }
  }, [])

  const logout = () => {
    localStorage.removeItem(TOKEN_KEY)
    window.location.assign('/')
  }

  const loadOverview = useCallback(async () => {
    setOverviewBusy(true)
    try {
      const data = await api('/admin/overview')
      setOverview(data.stats || null)
    } catch (e) {
      setError(e.message)
    } finally {
      setOverviewBusy(false)
    }
  }, [])

  const loadUsers = useCallback(async () => {
    setUsersBusy(true)
    try {
      const params = new URLSearchParams({
        limit: String(PAGE_SIZE),
        offset: String(userOffset),
        q: userQuery,
      })
      if (userFilter !== 'all') params.set('filter', userFilter)
      const data = await api(`/admin/users?${params.toString()}`)
      setUsers({ items: data.users || [], total: data.total || 0 })
    } catch (e) {
      setError(e.message)
    } finally {
      setUsersBusy(false)
    }
  }, [userQuery, userFilter, userOffset])

  const loadPosts = useCallback(async () => {
    setPostsBusy(true)
    try {
      const params = new URLSearchParams({
        limit: String(PAGE_SIZE),
        offset: String(postOffset),
        q: postQuery,
      })
      const data = await api(`/admin/posts?${params.toString()}`)
      setPosts({ items: data.posts || [], total: data.total || 0 })
    } catch (e) {
      setError(e.message)
    } finally {
      setPostsBusy(false)
    }
  }, [postQuery, postOffset])

  const loadReports = useCallback(async () => {
    setReportsBusy(true)
    try {
      const params = new URLSearchParams({
        limit: String(PAGE_SIZE),
        offset: String(reportOffset),
        status: reportStatus,
      })
      const data = await api(`/admin/reports?${params.toString()}`)
      setReports({ items: data.reports || [], total: data.total || 0 })
    } catch (e) {
      setError(e.message)
    } finally {
      setReportsBusy(false)
    }
  }, [reportStatus, reportOffset])

  useEffect(() => {
    if (authState === 'ok' && tab === 'overview') loadOverview()
  }, [authState, tab, loadOverview])

  useEffect(() => {
    if (authState === 'ok' && tab === 'users') loadUsers()
  }, [authState, tab, loadUsers])

  useEffect(() => {
    if (authState === 'ok' && tab === 'posts') loadPosts()
  }, [authState, tab, loadPosts])

  useEffect(() => {
    if (authState === 'ok' && tab === 'reports') loadReports()
  }, [authState, tab, loadReports])

  const loadSupportMessages = useCallback(async () => {
    setSupportBusy(true)
    try {
      const params = new URLSearchParams({ limit: String(PAGE_SIZE), offset: '0', status: supportStatus })
      const data = await api(`/admin/support-messages?${params.toString()}`)
      setSupportMessages(data.messages || [])
    } catch (e) {
      setError(e.message)
    } finally {
      setSupportBusy(false)
    }
  }, [supportStatus])

  useEffect(() => {
    if (authState === 'ok' && tab === 'support') loadSupportMessages()
  }, [authState, tab, loadSupportMessages])

  const replySupport = (id) => {
    const body = (supportDrafts[id] || '').trim()
    if (!body) {
      setError('Введите текст ответа')
      return
    }
    runAction(async () => {
      await api(`/admin/support-messages/${id}/reply`, { method: 'POST', body: { body } })
      setSupportDrafts((prev) => {
        const next = { ...prev }
        delete next[id]
        return next
      })
      await loadSupportMessages()
    }, 'Ответ отправлен')
  }

  const resolveSupport = (id, status, unban) => {
    if (unban && !window.confirm('Снять бан и закрыть апелляцию?')) return
    runAction(async () => {
      await api(`/admin/support-messages/${id}/resolve`, { method: 'POST', body: { status, unban } })
      await loadSupportMessages()
    }, status === 'resolved' ? 'Обращение закрыто' : 'Обращение отклонено')
  }

  const runAction = async (fn, successMessage) => {
    clearMessages()
    setActionBusy(true)
    try {
      await fn()
      if (successMessage) setNotice(successMessage)
    } catch (e) {
      setError(e.message)
    } finally {
      setActionBusy(false)
    }
  }

  const sendClientCommand = async () => {
    clearMessages()
    setCommandBusy(true)
    try {
      const data = await api('/admin/client-commands', { method: 'POST', body: commandForm })
      setNotice(`Команда отправлена пользователям: ${data.notified ?? 0}`)
      setCommandForm({ command: 'Client/Update', version: '', url: '', title: '', text: '' })
    } catch (e) {
      setError(e.message)
    } finally {
      setCommandBusy(false)
    }
  }

  const submitUserSearch = (event) => {
    event.preventDefault()
    clearMessages()
    const next = userSearch.trim()
    if (next === userQuery && userOffset === 0) loadUsers()
    else {
      setUserOffset(0)
      setUserQuery(next)
    }
  }

  const changeUserFilter = (value) => {
    clearMessages()
    setUserFilter(value)
    setUserOffset(0)
  }

  const openUserEditor = (u) => {
    clearMessages()
    setSelectedUser({
      ...u,
      banned_reason: u.banned_reason || '',
    })
    setMuteHours(u.is_muted && u.muted_until
      ? String(Math.max(0, Math.round((new Date(u.muted_until).getTime() - Date.now()) / 3600000)))
      : '')
  }

  const requestEmail = (id) => runAction(async () => {
    await api(`/admin/users/${id}/request-email`, { method: 'POST', body: {} })
    await loadUsers()
  }, 'Запрос почты отправлен')

  const deleteAccount = (u) => {
    if (!window.confirm(`Удалить аккаунт @${u.login} (ID ${u.id}) полностью? Будут удалены посты, комментарии, чаты, уведомления и файлы. Действие необратимо.`)) return
    runAction(async () => {
      await api(`/admin/users/${u.id}`, { method: 'DELETE' })
      setSelectedUser(null)
      await loadUsers()
    }, 'Аккаунт удалён')
  }

  const hidePost = (id) => {
    const reason = window.prompt('Причина скрытия (необязательно):')
    if (reason === null) return
    runAction(async () => {
      await api(`/admin/posts/${id}/hide`, { method: 'POST', body: { reason } })
      await loadPosts()
    }, 'Публикация скрыта')
  }

  const unhidePost = (id) => runAction(async () => {
    await api(`/admin/posts/${id}/unhide`, { method: 'POST', body: {} })
    await loadPosts()
  }, 'Публикация восстановлена')

  const toggleSelectedFlag = (key) => {
    setSelectedUser((prev) => ({ ...prev, [key]: !prev[key] }))
  }

  const saveUser = () => {
    if (!selectedUser) return
    runAction(async () => {
      await api(`/admin/users/${selectedUser.id}`, {
        method: 'PATCH',
        body: {
          is_admin: !!selectedUser.is_admin,
          is_moder: !!selectedUser.is_moder,
          verifica: !!selectedUser.verifica,
          maxed_verifica: !!selectedUser.maxed_verifica,
          kittee_account: !!selectedUser.kittee_account,
          is_banned: !!selectedUser.is_banned,
          banned_reason: selectedUser.is_banned ? (selectedUser.banned_reason || '').trim() : '',
          is_muted: !!selectedUser.is_muted,
          muted_until: selectedUser.is_muted && muteHours !== ''
            ? new Date(Date.now() + Number(muteHours) * 3600000).toISOString()
            : null,
          muted_reason: selectedUser.is_muted ? (selectedUser.muted_reason || '').trim() : '',
        },
      })
      setSelectedUser(null)
      await loadUsers()
    }, 'Пользователь обновлён')
  }

  const clearComposePhotos = () => {
    setComposePhotos((list) => {
      list.forEach((item) => URL.revokeObjectURL(item.url))
      return []
    })
  }

  const pickComposePhotos = (event) => {
    const picked = Array.from(event.target.files || [])
      .filter((file) => file.type.startsWith('image/'))
    event.target.value = ''
    if (picked.length === 0) return
    setComposePhotos((list) => {
      const room = 4 - list.length
      const next = picked.slice(0, Math.max(0, room)).map((file) => ({
        file, name: file.name, url: URL.createObjectURL(file),
      }))
      if (picked.length > room) setError('Можно прикрепить не больше 4 картинок')
      return [...list, ...next]
    })
  }

  const removeComposePhoto = (index) => {
    setComposePhotos((list) => {
      const item = list[index]
      if (item) URL.revokeObjectURL(item.url)
      return list.filter((_, i) => i !== index)
    })
  }

  const handleComposeChange = (value) => {
    setComposeBody(value)
    if (!markdownEnabled && detectsMarkdownSyntax(value)) {
      setMarkdownEnabled(true)
      setNotice('Markdown включён автоматически')
    }
  }

  const publishPost = async () => {
    clearMessages()
    const body = composeBody.trim()
    if (!body) {
      setError('Введите текст публикации')
      return
    }
    if (body.length > 10000) {
      setError(ERROR_TEXT.invalid_body)
      return
    }
    setComposeBusy(true)
    try {
      const imageIds = []
      for (const item of composePhotos) {
        const uploaded = await apiUpload('/upload', item.file)
        imageIds.push(uploaded.id)
      }
      await api('/admin/posts', {
        method: 'POST',
        body: { body, image_ids: imageIds, markdown: markdownEnabled },
      })
      setComposeBody('')
      clearComposePhotos()
      setNotice('Публикация создана')
      setPostSearch('')
      setPostQuery('')
      setPostOffset(0)
      setTab('posts')
    } catch (e) {
      setError(e.message)
    } finally {
      setComposeBusy(false)
    }
  }

  const submitPostSearch = (event) => {
    event.preventDefault()
    clearMessages()
    const next = postSearch.trim()
    if (next === postQuery && postOffset === 0) loadPosts()
    else {
      setPostOffset(0)
      setPostQuery(next)
    }
  }

  const deletePost = (id) => {
    runAction(async () => {
      await api(`/admin/posts/${id}`, { method: 'DELETE' })
      setConfirmPostId(null)
      await loadPosts()
    }, 'Публикация удалена')
  }

  const changeReportStatusFilter = (value) => {
    clearMessages()
    setReportStatus(value)
    setReportOffset(0)
  }

  const updateReportStatus = (id, status) => {
    runAction(async () => {
      await api(`/admin/reports/${id}`, { method: 'PATCH', body: { status } })
      await loadReports()
    }, `Статус жалобы: ${REPORT_STATUS_LABEL[status] || status}`)
  }

  const deleteReportTarget = (rep) => {
    if (rep.target_type !== 'post' && rep.target_type !== 'comment') return
    const path = rep.target_type === 'post' ? 'posts' : 'comments'
    runAction(async () => {
      await api(`/admin/${path}/${rep.target_id}`, { method: 'DELETE' })
      setReportDeleteId(null)
      await loadReports()
    }, rep.target_type === 'post' ? 'Публикация удалена, жалоба обработана' : 'Комментарий удалён, жалоба обработана')
  }

  const openReportUser = (rep) => {
    const login = (rep.target_excerpt || '').replace(/^@+/, '')
    clearMessages()
    setTab('users')
    setUserSearch(login)
    setUserQuery(login)
    setUserFilter('all')
    setUserOffset(0)
  }

  if (authState === 'checking') {
    return (
      <div className="adm-page">
        <header className="adm-top">
          <a href="/" className="adm-brand" aria-label="Kittee Plus — на главную">
            <img className="logo" src="/assets/TextLogo.png" alt="Kittee Plus" />
          </a>
        </header>
        <p className="muted">Проверка доступа…</p>
      </div>
    )
  }

  if (authState !== 'ok') {
    return (
      <div className="adm-page">
        <header className="adm-top">
          <a href="/" className="adm-brand" aria-label="Kittee Plus — на главную">
            <img className="logo" src="/assets/TextLogo.png" alt="Kittee Plus" />
          </a>
          <M3eButton variant="tonal" size="small" shape="round" href="/">
            <M3eIcon slot="leading" variant="rounded" name="home" />
            На главную
          </M3eButton>
        </header>
        <M3eCard variant="filled" className="adm-access-card">
          <div slot="content" className="adm-access">
            <div className="panel-head">
              <M3eIcon variant="rounded" name="admin_panel_settings" />
              <h1>Админ-панель</h1>
            </div>
            <M3eCallout variant="warning">
              <span slot="label">Доступ ограничен</span>
              {authError || 'Требуются права администратора'}
            </M3eCallout>
            <p className="muted adm-access-text">
              Откройте менеджер аккаунта на главной странице и войдите под аккаунтом администратора.
            </p>
            <div>
              <M3eButton variant="filled" size="medium" shape="round" href="/">
                <M3eIcon slot="leading" variant="rounded" name="manage_accounts" />
                Открыть главную
              </M3eButton>
            </div>
          </div>
        </M3eCard>
      </div>
    )
  }

  const bannerBadges = selectedUser ? badgesFor(selectedUser) : []
  const selfEditing = selectedUser && me && selectedUser.id === me.id

  return (
    <div className="adm-page">
      <header className="adm-top">
        <a href="/" className="adm-brand" aria-label="Kittee Plus — на главную">
          <img className="logo" src="/assets/TextLogo.png" alt="Kittee Plus" />
        </a>
        <div className="adm-top-actions">
          <span className="muted adm-me">Админ: {displayName(me)}</span>
          <M3eButton variant="tonal" size="small" shape="round" href="/">
            <M3eIcon slot="leading" variant="rounded" name="home" />
            На главную
          </M3eButton>
          <M3eButton variant="text" size="small" shape="round" onClick={logout}>
            <M3eIcon slot="leading" variant="rounded" name="logout" />
            Выйти
          </M3eButton>
        </div>
      </header>

      <div className="adm-title">
        <div className="panel-head adm-title-head">
          <M3eIcon variant="rounded" name="admin_panel_settings" />
          <h1>Админ-панель</h1>
        </div>
        <p className="muted adm-lead">
          Управление пользователями, публикациями и жалобами инстанса Kittee Plus.
        </p>
      </div>

      {error && (
        <M3eCallout variant="error" className="adm-callout">
          <span slot="label">Ошибка</span>{error}
        </M3eCallout>
      )}
      {notice && (
        <M3eCallout variant="info" className="adm-callout">
          <span slot="label">Готово</span>{notice}
        </M3eCallout>
      )}

      <div className="adm-tabs" role="tablist" aria-label="Разделы админ-панели">
        {TABS.map(([key, label, icon]) => (
          <M3eButton
            key={key}
            variant={tab === key ? 'filled' : 'tonal'}
            size="small"
            shape="round"
            onClick={() => { setTab(key); clearMessages() }}
          >
            <M3eIcon slot="leading" variant="rounded" name={icon} />
            {label}
            {key === 'reports' && overview?.open_reports > 0 && (
              <span className="adm-tab-count">{overview.open_reports}</span>
            )}
          </M3eButton>
        ))}
      </div>

      {tab === 'overview' && (
        <div className="adm-panel">
          {!overview && overviewBusy && <p className="muted">Загрузка статистики…</p>}
          {overview && (
            <>
              <div className="adm-stats-grid">
                <div className="adm-stat"><b>{overview.users}</b><span>пользователей</span></div>
                <div className="adm-stat"><b>{overview.active_users}</b><span>активных</span></div>
                <div className="adm-stat"><b>{overview.posts}</b><span>публикаций</span></div>
                <div className="adm-stat"><b>{overview.comments}</b><span>комментариев</span></div>
                <div className="adm-stat"><b>{overview.open_reports}</b><span>открытых жалоб</span></div>
                <div className="adm-stat"><b>{overview.reports}</b><span>всего жалоб</span></div>
                <div className="adm-stat"><b>{overview.banned_users}</b><span>заблокировано</span></div>
                <div className="adm-stat"><b>{overview.admins}</b><span>администраторов</span></div>
                <div className="adm-stat"><b>{overview.bots}</b><span>ботов</span></div>
                <div className="adm-stat"><b>{overview.active_tokens}</b><span>активных MCP-токенов</span></div>
              </div>
              <M3eCard variant="filled" className="adm-info-card">
                <div slot="content" className="adm-info">
                  <div className="panel-head">
                    <M3eIcon variant="rounded" name="shield" />
                    <h2>Что можно делать</h2>
                  </div>
                  <ul className="adm-info-list">
                    <li>Искать пользователей, выдавать и снимать роли, галочки и блокировку.</li>
                    <li>Публиковать посты с картинками (до 4 штук) от имени администратора.</li>
                    <li>Просматривать и удалять любые публикации, включая публикации из закрытых профилей.</li>
                    <li>Разбирать жалобы: менять статус и удалять нарушающие публикации или комментарии.</li>
                  </ul>
                  <p className="muted adm-info-note">
                    Доступ к API имеют только аккаунты с флагом администратора. Снять права или заблокировать себя нельзя.
                  </p>
                </div>
              </M3eCard>
            </>
          )}
        </div>
      )}

      {tab === 'new' && (
        <div className="adm-panel">
          <M3eCard variant="filled" className="adm-editor-card">
            <div slot="content" className="adm-compose">
              <div className="panel-head">
                <M3eIcon variant="rounded" name="edit" />
                <h2>Новая публикация</h2>
              </div>
              <p className="muted adm-hint">
                Публикация появится в ленте от имени аккаунта {displayName(me)}. Можно прикрепить до 4 картинок.
                Markdown поддерживается: **жирный**, *курсив*, списки, ссылки, код, таблицы, цитаты;
                предпросмотр обновляется автоматически. Шорткод <code>@#@client/update</code>
                (регистр не важен) рендерится как кнопка обновления. Переключатель Markdown
                выключает разметку; если ввести разметку, она включится автоматически.
              </p>
              <textarea
                className="adm-compose-text"
                placeholder="Что нового?"
                rows={6}
                maxLength={10000}
                value={composeBody}
                disabled={composeBusy}
                onChange={(e) => handleComposeChange(e.target.value)}
              />
              <div className="adm-compose-counter">{composeBody.length} / 10000</div>

              <div className="adm-toggle-row">
                <button
                  type="button"
                  className={`adm-toggle ${markdownEnabled ? 'is-on' : ''}`}
                  aria-pressed={markdownEnabled}
                  onClick={() => setMarkdownEnabled((v) => !v)}
                >
                  <span className="adm-toggle-dot" />
                  Markdown: {markdownEnabled ? 'вкл' : 'выкл'}
                </button>
                <span className="muted">
                  {markdownEnabled ? 'Markdown рендерится в превью и в посте' : 'Текст без Markdown: разметка не применяется'}
                </span>
              </div>

              <div className="adm-preview">
                <div className="adm-preview-head">
                  <strong>Предпросмотр</strong>
                  {previewBusy && <span className="muted">обновление…</span>}
                </div>
                <div className="adm-preview-body adm-post-body-html">
                  {previewHtml
                    ? <div dangerouslySetInnerHTML={{ __html: previewHtml }} />
                    : <span className="muted">Введите текст, чтобы увидеть отрендеренный Markdown.</span>}
                </div>
                {previewCommand && (
                  <M3eCallout variant="info" className="adm-preview-callout">
                    <span slot="label">Кнопка обновления</span>
                    В посте появится кнопка; клиент получит параметры команды
                    {previewCommand.version ? ` (версия ${previewCommand.version})` : ''}.
                  </M3eCallout>
                )}
              </div>

              <div className="adm-compose-photos">
                {composePhotos.map((item, index) => (
                  <div className="adm-compose-photo" key={item.url}>
                    <img src={item.url} alt={item.name} />
                    <button
                      type="button"
                      aria-label="Удалить картинку"
                      disabled={composeBusy}
                      onClick={() => removeComposePhoto(index)}
                    >
                      ×
                    </button>
                  </div>
                ))}
                {composePhotos.length < 4 && (
                  <button
                    type="button"
                    className="adm-compose-add"
                    disabled={composeBusy}
                    onClick={() => document.getElementById('adm-compose-files')?.click()}
                  >
                    <M3eIcon variant="rounded" name="add_photo_alternate" />
                    <span>Картинки {composePhotos.length}/4</span>
                  </button>
                )}
              </div>
              <input
                id="adm-compose-files"
                type="file"
                accept="image/*"
                multiple
                hidden
                onChange={pickComposePhotos}
              />

              <div className="acct-actions">
                <M3eButton
                  variant="filled"
                  size="medium"
                  shape="round"
                  disabled={composeBusy || !composeBody.trim()}
                  onClick={publishPost}
                >
                  <M3eIcon slot="leading" variant="rounded" name="send" />
                  {composeBusy ? 'Публикуем…' : 'Опубликовать'}
                </M3eButton>
                <M3eButton
                  variant="tonal"
                  size="medium"
                  shape="round"
                  disabled={composeBusy}
                  onClick={() => { clearMessages(); setComposeBody(''); clearComposePhotos() }}
                >
                  Очистить
                </M3eButton>
              </div>
            </div>
          </M3eCard>
        </div>
      )}

      {tab === 'client' && (
        <div className="adm-panel">
          <M3eCard variant="filled" className="adm-editor-card">
            <div slot="content" className="adm-editor">
              <div className="panel-head">
                <M3eIcon variant="rounded" name="system_update" />
                <h2>Команда клиенту</h2>
              </div>
              <p className="muted adm-hint">
                Отправьте всем пользователям уведомление с командой <code>@#@Client/Update</code>.
                Если клиент её поддерживает, он покажет кнопку обновления. Версия и ссылка нужны,
                чтобы клиент понял, какую версию предлагать и куда вести.
              </p>
              <div className="adm-form">
                <div className="adm-form-grid">
                  <label className="acct-field"><span>Команда</span>
                    <select className="acct-input acct-select" value={commandForm.command} disabled={commandBusy}
                      onChange={(e) => setCommandForm({ ...commandForm, command: e.target.value })}>
                      <option value="Client/Update">Client/Update — обновление клиента</option>
                    </select>
                  </label>
                  <label className="acct-field"><span>Версия</span>
                    <input className="acct-input" value={commandForm.version} disabled={commandBusy}
                      placeholder="1.2.3" maxLength={64}
                      onChange={(e) => setCommandForm({ ...commandForm, version: e.target.value })} />
                  </label>
                </div>
                <label className="acct-field"><span>Ссылка (https://…)</span>
                  <input className="acct-input" type="url" value={commandForm.url} disabled={commandBusy}
                    placeholder="https://..." maxLength={1000}
                    onChange={(e) => setCommandForm({ ...commandForm, url: e.target.value })} />
                </label>
                <label className="acct-field"><span>Заголовок</span>
                  <input className="acct-input" value={commandForm.title} disabled={commandBusy}
                    maxLength={200} placeholder="Обновление доступно"
                    onChange={(e) => setCommandForm({ ...commandForm, title: e.target.value })} />
                </label>
                <label className="acct-field"><span>Текст уведомления</span>
                  <textarea className="adm-compose-text" rows={4} maxLength={5000} value={commandForm.text} disabled={commandBusy}
                    placeholder={"Доступно обновление… можно вставить @#@Client/Update?version=1.2.3&url=…"}
                    onChange={(e) => setCommandForm({ ...commandForm, text: e.target.value })} />
                </label>
                <div className="acct-actions">
                  <M3eButton variant="filled" size="small" shape="round" disabled={commandBusy}
                    onClick={sendClientCommand}>
                    <M3eIcon slot="leading" variant="rounded" name="send" />
                    {commandBusy ? 'Отправляем…' : 'Отправить всем'}
                  </M3eButton>
                </div>
              </div>
            </div>
          </M3eCard>
        </div>
      )}

      {tab === 'users' && (
        <div className="adm-panel">
          {selectedUser && (
            <M3eCard variant="filled" className="adm-editor-card">
              <div slot="content" className="adm-editor">
                <div className="adm-editor-head">
                  <div className="adm-identity">
                    <Avatar url={selectedUser.avatar_url} size={52} />
                    <div>
                      <div className="adm-row-title">
                        <strong>{displayName(selectedUser)}</strong>
                        {bannerBadges.map((b) => <img key={b} className="adm-badge-img" src={b} alt="" />)}
                      </div>
                      <span className="muted">@{selectedUser.login} · ID {selectedUser.id} · {selectedUser.email || 'без почты'}</span>
                    </div>
                  </div>
                  <M3eButton variant="text" size="small" shape="round" onClick={() => setSelectedUser(null)}>
                    Закрыть
                  </M3eButton>
                </div>
                <M3eDivider />
                <div className="adm-flags">
                  {USER_FLAGS.map(([key, label]) => {
                    const locked = selfEditing && (key === 'is_admin' || key === 'is_banned')
                    return (
                      <label key={key} className={`adm-check${locked ? ' adm-check-locked' : ''}`}>
                        <input
                          type="checkbox"
                          checked={!!selectedUser[key]}
                          disabled={actionBusy || locked}
                          onChange={() => toggleSelectedFlag(key)}
                        />
                        <span>{label}</span>
                      </label>
                    )
                  })}
                </div>
                {selectedUser.is_banned && (
                  <label className="acct-field" htmlFor="adm-ban-reason">
                    <span>Причина блокировки (показывается пользователю)</span>
                    <input
                      id="adm-ban-reason"
                      className="acct-input"
                      type="text"
                      value={selectedUser.banned_reason}
                      disabled={actionBusy}
                      placeholder="Например: спам или нарушение правил"
                      onChange={(e) => setSelectedUser({ ...selectedUser, banned_reason: e.target.value })}
                    />
                  </label>
                )}
                {!selfEditing && (
                  <>
                    <label className="acct-field">
                      <span>Мут (запрет постов, комментариев и сообщений)</span>
                      <input type="checkbox" checked={!!selectedUser.is_muted} disabled={actionBusy}
                        onChange={(e) => {
                          const on = e.target.checked
                          setSelectedUser((prev) => ({ ...prev, is_muted: on }))
                          if (on && muteHours === '') setMuteHours('24')
                        }}
                      />
                    </label>
                    {selectedUser.is_muted && (
                      <>
                        <label className="acct-field">
                          <span>Срок мута</span>
                          <select className="acct-input acct-select" value={muteHours} disabled={actionBusy}
                            onChange={(e) => setMuteHours(e.target.value)}>
                            <option value="">Без срока</option>
                            <option value="1">1 час</option>
                            <option value="24">24 часа</option>
                            <option value="168">7 дней</option>
                          </select>
                        </label>
                        <label className="acct-field">
                          <span>Причина мута</span>
                          <input className="acct-input" type="text" value={selectedUser.muted_reason || ''}
                            disabled={actionBusy} placeholder="Например: спам или нарушение правил"
                            onChange={(e) => setSelectedUser((prev) => ({ ...prev, muted_reason: e.target.value }))} />
                        </label>
                        {selectedUser.muted_until && (
                          <p className="muted adm-hint">До: {formatDate(selectedUser.muted_until)}</p>
                        )}
                      </>
                    )}
                  </>
                )}
                {selfEditing && selectedUser.is_muted && (
                  <p className="muted adm-hint">Свой аккаунт заглушён.</p>
                )}
                {selfEditing && (
                  <p className="muted adm-hint">Нельзя снять права администратора или заблокировать собственный аккаунт.</p>
                )}
                <div className="acct-actions">
                  <M3eButton variant="filled" size="small" shape="round" disabled={actionBusy} onClick={saveUser}>
                    <M3eIcon slot="leading" variant="rounded" name="save" />
                    Сохранить
                  </M3eButton>
                  <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                    onClick={() => requestEmail(selectedUser.id)}>
                    <M3eIcon slot="leading" variant="rounded" name="mail" />
                    Запросить почту
                  </M3eButton>
                  <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy || selfEditing}
                    onClick={() => deleteAccount(selectedUser)}>
                    <M3eIcon slot="leading" variant="rounded" name="delete" />
                    Удалить аккаунт
                  </M3eButton>
                  <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                    onClick={() => setSelectedUser(null)}>
                    Отмена
                  </M3eButton>
                </div>
              </div>
            </M3eCard>
          )}

          <form className="adm-toolbar" onSubmit={submitUserSearch}>
            <label className="acct-field adm-search" htmlFor="adm-user-search">
              <span>Поиск пользователей</span>
              <input
                id="adm-user-search"
                className="acct-input"
                type="text"
                value={userSearch}
                placeholder="username, имя или почта"
                autoComplete="off"
                onChange={(e) => setUserSearch(e.target.value)}
              />
            </label>
            <label className="acct-field adm-filter" htmlFor="adm-user-filter">
              <span>Фильтр</span>
              <select
                id="adm-user-filter"
                className="acct-input acct-select"
                value={userFilter}
                onChange={(e) => changeUserFilter(e.target.value)}
              >
                {USER_FILTERS.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
              </select>
            </label>
            <M3eButton variant="filled" size="medium" shape="round" type="submit" disabled={usersBusy}>
              <M3eIcon slot="leading" variant="rounded" name="search" />
              Найти
            </M3eButton>
          </form>

          <div className="adm-list-head">
            <h2>Пользователи</h2>
            <span className="muted adm-count">Всего: {users.total}</span>
          </div>
          {usersBusy && <p className="muted">Загрузка пользователей…</p>}
          {!usersBusy && users.items.length === 0 && (
            <p className="muted adm-empty">Пользователи не найдены.</p>
          )}
          <div className="adm-list">
            {users.items.map((u) => (
              <div className="adm-row" key={u.id}>
                <Avatar url={u.avatar_url} size={40} />
                <div className="adm-row-main">
                  <div className="adm-row-title">
                    <strong>{displayName(u)}</strong>
                    {badgesFor(u).map((b) => <img key={b} className="adm-badge-img" src={b} alt="" />)}
                    {u.is_banned && <span className="adm-status-danger">заблокирован</span>}
                    {u.is_muted && <span className="adm-status">{u.muted_until ? `мут до ${formatDate(u.muted_until)}` : 'мут'}</span>}
                    {u.is_bot && <span className="adm-status">бот</span>}
                  </div>
                  <div className="adm-row-sub">
                    <span>@{u.login}</span>
                    <span>ID {u.id}</span>
                    <span>{u.email || 'без почты'}{u.email ? (u.email_verified ? ' · подтверждена' : ' · не подтверждена') : ''}</span>
                    <span>с {formatDate(u.created_at)}</span>
                    {u.last_login_at && <span>вход {formatDate(u.last_login_at)}</span>}
                  </div>
                  {u.is_banned && u.banned_reason && (
                    <div className="adm-ban-reason">Причина: {u.banned_reason}</div>
                  )}
                </div>
                <M3eButton variant="tonal" size="small" shape="round" onClick={() => openUserEditor(u)}>
                  <M3eIcon slot="leading" variant="rounded" name="edit" />
                  Изменить
                </M3eButton>
              </div>
            ))}
          </div>
          <Pager
            total={users.total}
            offset={userOffset}
            loaded={users.items.length}
            onChange={(next) => { clearMessages(); setUserOffset(next) }}
            busy={usersBusy}
          />
        </div>
      )}

      {tab === 'posts' && (
        <div className="adm-panel">
          <form className="adm-toolbar" onSubmit={submitPostSearch}>
            <label className="acct-field adm-search" htmlFor="adm-post-search">
              <span>Поиск публикаций</span>
              <input
                id="adm-post-search"
                className="acct-input"
                type="text"
                value={postSearch}
                placeholder="текст публикации или username автора"
                autoComplete="off"
                onChange={(e) => setPostSearch(e.target.value)}
              />
            </label>
            <M3eButton variant="filled" size="medium" shape="round" type="submit" disabled={postsBusy}>
              <M3eIcon slot="leading" variant="rounded" name="search" />
              Найти
            </M3eButton>
          </form>

          <div className="adm-list-head">
            <h2>Публикации</h2>
            <span className="muted adm-count">Всего: {posts.total}</span>
          </div>
          {postsBusy && <p className="muted">Загрузка публикаций…</p>}
          {!postsBusy && posts.items.length === 0 && (
            <p className="muted adm-empty">Публикации не найдены.</p>
          )}
          <div className="adm-list">
            {posts.items.map((p) => (
              <article className="adm-post" key={p.id}>
                <div className="adm-post-head">
                  <div className="adm-identity">
                    <Avatar url={p.author_avatar_url} size={38} />
                    <div>
                      <div className="adm-row-title">
                        <strong>{p.author_name || p.author_login || 'Без имени'}</strong>
                        <span className="muted">@{p.author_login || 'unknown'} · ID {p.user_id}</span>
                        {p.hidden && <span className="adm-status-danger">скрыт</span>}
                      </div>
                      <div className="adm-row-sub">
                        <span>Публикация #{p.id}</span>
                        <span>{formatDate(p.created_at)}</span>
                        {p.ai_generated && <span>AI</span>}
                      </div>
                    </div>
                  </div>
                  <div className="adm-post-actions">
                    {confirmPostId === p.id ? (
                      <>
                        <M3eButton variant="filled" size="small" shape="round" disabled={actionBusy}
                          onClick={() => deletePost(p.id)}>
                          Точно удалить
                        </M3eButton>
                        <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                          onClick={() => setConfirmPostId(null)}>
                          Отмена
                        </M3eButton>
                      </>
                    ) : (
                      <>
                        {p.hidden ? (
                          <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                            onClick={() => unhidePost(p.id)}>
                            <M3eIcon slot="leading" variant="rounded" name="undo" />
                            Восстановить
                          </M3eButton>
                        ) : (
                          <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                            onClick={() => hidePost(p.id)}>
                            <M3eIcon slot="leading" variant="rounded" name="visibility_off" />
                            Скрыть
                          </M3eButton>
                        )}
                        <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                          onClick={() => { clearMessages(); setConfirmPostId(p.id) }}>
                          <M3eIcon slot="leading" variant="rounded" name="delete" />
                          Удалить
                        </M3eButton>
                      </>
                    )}
                  </div>
                </div>
                <div className={p.body_html ? 'adm-post-body adm-post-body-html' : 'adm-post-body'}>
                  {p.body_html
                    ? <div dangerouslySetInnerHTML={{ __html: p.body_html }} />
                    : p.body}
                </div>
                <div className="adm-post-meta muted">
                  <span>♥ {p.likes}</span>
                  <span>💬 {p.comments}</span>
                  {p.images > 0 && <span>🖼 {p.images}</span>}
                  {p.hidden && p.hidden_reason && <span>Причина: {p.hidden_reason}</span>}
                </div>
              </article>
            ))}
          </div>
          <Pager
            total={posts.total}
            offset={postOffset}
            loaded={posts.items.length}
            onChange={(next) => { clearMessages(); setPostOffset(next) }}
            busy={postsBusy}
          />
        </div>
      )}

      {tab === 'reports' && (
        <div className="adm-panel">
          <div className="adm-toolbar adm-toolbar-reports">
            <label className="acct-field adm-filter" htmlFor="adm-report-status">
              <span>Статус жалоб</span>
              <select
                id="adm-report-status"
                className="acct-input acct-select"
                value={reportStatus}
                onChange={(e) => changeReportStatusFilter(e.target.value)}
              >
                <option value="all">Все</option>
                {REPORT_STATUSES.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
              </select>
            </label>
            <M3eButton variant="tonal" size="small" shape="round" disabled={reportsBusy}
              onClick={() => { clearMessages(); loadReports() }}>
              <M3eIcon slot="leading" variant="rounded" name="refresh" />
              Обновить
            </M3eButton>
          </div>

          <div className="adm-list-head">
            <h2>Жалобы</h2>
            <span className="muted adm-count">Всего: {reports.total}</span>
          </div>
          {reportsBusy && <p className="muted">Загрузка жалоб…</p>}
          {!reportsBusy && reports.items.length === 0 && (
            <p className="muted adm-empty">Жалоб нет.</p>
          )}
          <div className="adm-list">
            {reports.items.map((rep) => (
              <article className="adm-report" key={rep.id}>
                <div className="adm-report-head">
                  <div className="adm-row-title">
                    <strong>Жалоба #{rep.id}</strong>
                    <span className={`adm-status adm-status-${rep.status}`}>
                      {REPORT_STATUS_LABEL[rep.status] || rep.status}
                    </span>
                  </div>
                  <span className="muted adm-report-date">{formatDate(rep.created_at)}</span>
                </div>
                <div className="adm-report-target">
                  <span className="adm-target-type">{TARGET_LABEL[rep.target_type] || rep.target_type} #{rep.target_id}</span>
                  {rep.target_excerpt && <span className="adm-target-excerpt">{rep.target_excerpt}</span>}
                </div>
                <div className="adm-report-reason">
                  <b>Причина:</b> {rep.reason}
                </div>
                {rep.details && <div className="adm-report-details"><b>Детали:</b> {rep.details}</div>}
                <div className="adm-row-sub">
                  <span>Отправитель: @{rep.reporter_login || rep.reporter_id}</span>
                  {rep.reviewed_at && (
                    <span>
                      Рассмотрена: {formatDate(rep.reviewed_at)}
                      {rep.reviewed_by_login ? ` · @${rep.reviewed_by_login}` : ''}
                    </span>
                  )}
                </div>
                <div className="adm-report-actions">
                  {rep.status !== 'actioned' && (
                    <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                      onClick={() => updateReportStatus(rep.id, 'actioned')}>
                      Действие принято
                    </M3eButton>
                  )}
                  {rep.status !== 'reviewed' && rep.status !== 'actioned' && (
                    <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                      onClick={() => updateReportStatus(rep.id, 'reviewed')}>
                      Просмотрена
                    </M3eButton>
                  )}
                  {rep.status !== 'dismissed' && (
                    <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                      onClick={() => updateReportStatus(rep.id, 'dismissed')}>
                      Отклонить
                    </M3eButton>
                  )}
                  {rep.status !== 'open' && (
                    <M3eButton variant="text" size="small" shape="round" disabled={actionBusy}
                      onClick={() => updateReportStatus(rep.id, 'open')}>
                      Переоткрыть
                    </M3eButton>
                  )}
                  {(rep.target_type === 'post' || rep.target_type === 'comment') && (
                    reportDeleteId === rep.id ? (
                      <>
                        <M3eButton variant="filled" size="small" shape="round" disabled={actionBusy}
                          onClick={() => deleteReportTarget(rep)}>
                          Точно удалить {rep.target_type === 'post' ? 'публикацию' : 'комментарий'}
                        </M3eButton>
                        <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                          onClick={() => setReportDeleteId(null)}>
                          Отмена
                        </M3eButton>
                      </>
                    ) : (
                      <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                        onClick={() => { clearMessages(); setReportDeleteId(rep.id) }}>
                        <M3eIcon slot="leading" variant="rounded" name="delete" />
                        Удалить {rep.target_type === 'post' ? 'публикацию' : 'комментарий'}
                      </M3eButton>
                    )
                  )}
                  {rep.target_type === 'user' && rep.target_excerpt && (
                    <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                      onClick={() => openReportUser(rep)}>
                      Открыть пользователя
                    </M3eButton>
                  )}
                </div>
              </article>
            ))}
          </div>
          <Pager
            total={reports.total}
            offset={reportOffset}
            loaded={reports.items.length}
            onChange={(next) => { clearMessages(); setReportOffset(next) }}
            busy={reportsBusy}
          />
        </div>
      )}

      {tab === 'support' && (
        <div className="adm-panel">
          <div className="adm-toolbar">
            <label className="acct-field adm-filter" htmlFor="adm-support-status">
              <span>Статус обращений</span>
              <select id="adm-support-status" className="acct-input acct-select" value={supportStatus}
                onChange={(e) => { clearMessages(); setSupportStatus(e.target.value); loadSupportMessages() }}>
                <option value="all">Все</option>
                <option value="open">Открытые</option>
                <option value="in_review">В работе</option>
                <option value="resolved">Закрытые</option>
                <option value="rejected">Отклонённые</option>
              </select>
            </label>
            <M3eButton variant="tonal" size="small" shape="round" disabled={supportBusy}
              onClick={() => { clearMessages(); loadSupportMessages() }}>
              <M3eIcon slot="leading" variant="rounded" name="refresh" />
              Обновить
            </M3eButton>
          </div>

          <div className="adm-list-head">
            <h2>Обращения</h2>
            <span className="muted adm-count">{supportMessages.length}</span>
          </div>
          {supportBusy && <p className="muted">Загрузка обращений…</p>}
          {!supportBusy && supportMessages.length === 0 && <p className="muted adm-empty">Обращений нет.</p>}
          <div className="adm-list">
            {supportMessages.map((m) => (
              <article className="adm-report adm-support" key={m.id}>
                <div className="adm-report-head">
                  <div className="adm-row-title">
                    <strong>#{m.id} · {SUPPORT_KIND_LABEL[m.kind] || m.kind}</strong>
                    <span className={`adm-status adm-status-${m.status}`}>
                      {SUPPORT_STATUS_LABEL[m.status] || m.status}
                    </span>
                  </div>
                  <span className="muted adm-report-date">{formatDate(m.created_at)}</span>
                </div>
                <div className="adm-report-target">
                  <Avatar url={m.avatar_url} size={32} />
                  <span>@{m.login} · ID {m.user_id}
                    {m.is_banned ? ' · забанен' : ''}{m.is_muted ? ' · заглушён' : ''}
                  </span>
                </div>
                <div className="adm-report-reason"><b>Текст:</b> {m.body}</div>
                {m.admin_reply && (
                  <div className="adm-report-details">
                    <b>Ответ администратора:</b> {m.admin_reply}
                    {m.admin_reply_at && <span className="muted"> · {formatDate(m.admin_reply_at)}</span>}
                  </div>
                )}
                {m.resolved_at && <div className="muted">Закрыто: {formatDate(m.resolved_at)}</div>}
                <div className="adm-support-actions">
                  <input className="acct-input" placeholder="Ответ администратору..."
                    value={supportDrafts[m.id] || ''}
                    onChange={(e) => setSupportDrafts((prev) => ({ ...prev, [m.id]: e.target.value }))} />
                  <M3eButton variant="filled" size="small" shape="round" disabled={actionBusy}
                    onClick={() => replySupport(m.id)}>
                    Ответить
                  </M3eButton>
                  {m.kind === 'ban_appeal' && (
                    <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                      onClick={() => resolveSupport(m.id, 'resolved', true)}>
                      Снять бан и закрыть
                    </M3eButton>
                  )}
                  <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                    onClick={() => resolveSupport(m.id, 'resolved', false)}>
                    Закрыть
                  </M3eButton>
                  <M3eButton variant="tonal" size="small" shape="round" disabled={actionBusy}
                    onClick={() => resolveSupport(m.id, 'rejected', false)}>
                    Отклонить
                  </M3eButton>
                </div>
              </article>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
