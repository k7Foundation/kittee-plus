import { useCallback, useEffect, useState } from 'react'
import { M3eAvatar } from '@m3e/react/avatar'
import { M3eBadge } from '@m3e/react/badge'
import { M3eButton } from '@m3e/react/button'
import { M3eCallout } from '@m3e/react/callout'
import { M3eCard } from '@m3e/react/card'
import { M3eDialog } from '@m3e/react/dialog'
import { M3eDivider } from '@m3e/react/divider'
import { M3eFab } from '@m3e/react/fab'
import { M3eIcon } from '@m3e/react/icon'
import { M3eIconButton } from '@m3e/react/icon-button'
import { M3eList, M3eListItem } from '@m3e/react/list'
import { M3eLoadingIndicator } from '@m3e/react/loading-indicator'
import { M3eNavItem } from '@m3e/react/nav-bar'
import { M3eNavRail } from '@m3e/react/nav-rail'
import { M3eTheme } from '@m3e/react/theme'
import { api, apiUpload, getToken, setToken } from './api.js'

const snack = (message) => window.M3eSnackbar?.open(message)

function Logo({ small = false }) {
  return <img className={small ? 'logo-image small' : 'logo-image'} src="/assets/TextLogo.png" alt="Kittee Plus" />
}

function Field({ id, label, type = 'text', value, onChange, autoComplete }) {
  return <M3eCard variant="outlined" className="field-card">
    <div slot="content">
      <label className="sr-only" htmlFor={id}>{label}</label>
      <input id={id} className="field" type={type} placeholder={label} value={value}
        autoComplete={autoComplete} onChange={(e) => onChange(e.target.value)} />
    </div>
  </M3eCard>
}

function ErrorCallout({ message }) {
  if (!message) return null
  return <M3eCallout variant="error" className="error-callout">
    <span slot="label">Ошибка</span>{message}
  </M3eCallout>
}

function Avatar({ url, login, size = 40 }) {
  return <M3eAvatar className="avatar" style={{ '--m3e-avatar-size': `${size}px` }}>
    {url ? <img src={url} alt="" /> : (login || 'K')[0].toUpperCase()}
  </M3eAvatar>
}

function timeAgo(value) {
  const diff = (Date.now() - new Date(value).getTime()) / 1000
  if (diff < 60) return 'только что'
  if (diff < 3600) return `${Math.floor(diff / 60)} мин назад`
  if (diff < 86400) return `${Math.floor(diff / 3600)} ч назад`
  return `${Math.floor(diff / 86400)} дн назад`
}

function PostCard({ post, onLike, onComment, commentsOpen, comments, commentText, setCommentText, onSendComment, onProfile }) {
  return (
    <M3eCard variant="filled" className="post-card">
      <div slot="content">
        <div className="post-top">
          <button className="author-button" onClick={() => onProfile?.(post.author.id)}>
            <Avatar url={post.author.avatar_url} login={post.author.login} size={40} />
            <span className="author-info">
              <span className="author-name">{post.author.display_username || post.author.login}
                {post.author.badges?.length > 0 && <span className="author-badges">
                  {post.author.badges.map((badge) => (
                    <M3eBadge key={badge} size="small"><img src={badge} alt="" /></M3eBadge>
                  ))}
                </span>}
              </span>
              <span className="author-meta">@{post.author.login} · {timeAgo(post.created_at)}
                {post.group_name ? ` · ${post.group_name}` : ''}</span>
            </span>
          </button>
          <M3eIconButton variant="filled" size="extra-small" aria-label="Меню поста">
            <M3eIcon variant="rounded" name="more_vert" />
          </M3eIconButton>
        </div>
        {post.body && <p className="post-body">{post.body}</p>}
        {post.images?.length > 0 && (
          <div className={`post-images count-${Math.min(post.images.length, 4)}`}>
            {post.images.map((image) => (
              <a key={image.id} href={image.path} target="_blank" rel="noreferrer">
                <img src={image.thumb_path || image.path} alt="Фото из поста" />
              </a>
            ))}
          </div>
        )}
        <div className="post-actions">
          <M3eButton variant="filled" size="small" className={post.liked ? 'like active' : 'like'}
            aria-pressed={post.liked} onClick={() => onLike?.(post)}>
            <M3eIcon variant="rounded" name={post.liked ? 'favorite' : 'favorite_border'} /> {post.likes}
          </M3eButton>
          <M3eButton variant="tonal" size="small" className="comment" onClick={() => onComment?.(post)}>
            <M3eIcon variant="rounded" name="chat_bubble_outline" /> {post.comments}
          </M3eButton>
          <M3eIconButton variant="tonal" size="small" aria-label="Поделиться" onClick={() => snack('Ссылка скопирована')}>
            <M3eIcon variant="rounded" name="share" />
          </M3eIconButton>
        </div>
        {commentsOpen && (
          <div className="comments">
            {(comments || []).map((c) => (
              <M3eListItem key={c.id}>
                <Avatar slot="leading" url={c.author.avatar_url} login={c.author.login} size={24} />
                <b>{c.author.login}</b> {c.body}
                <span slot="supporting-text">{timeAgo(c.created_at)}</span>
              </M3eListItem>
            ))}
            <form onSubmit={onSendComment} className="comment-form">
              <input className="field" placeholder="Написать комментарий" value={commentText || ''}
                onChange={(e) => setCommentText(e.target.value)} />
              <M3eButton variant="filled" size="extra-small" type="submit">Отправить</M3eButton>
            </form>
          </div>
        )}
      </div>
    </M3eCard>
  )
}

export default function App() {
  const [view, setView] = useState('auth')
  const [authView, setAuthView] = useState('home')
  const [section, setSection] = useState('feed')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [me, setMe] = useState(null)

  const [loginForm, setLoginForm] = useState({ identifier: '', password: '' })
  const [reg, setReg] = useState({ email: '', login: '', password: '', confirm: '' })
  const [previewPosts, setPreviewPosts] = useState([])

  const [posts, setPosts] = useState([])
  const [postBody, setPostBody] = useState('')
  const [postFiles, setPostFiles] = useState([])
  const [postPreviews, setPostPreviews] = useState([])
  const [showComposer, setShowComposer] = useState(false)
  const [commentsOpen, setCommentsOpen] = useState({})
  const [comments, setComments] = useState({})
  const [commentText, setCommentText] = useState('')
  const [commentPostID, setCommentPostID] = useState(null)

  const [profileUser, setProfileUser] = useState(null)
  const [profilePosts, setProfilePosts] = useState([])
  const [chats, setChats] = useState([])
  const [activeChat, setActiveChat] = useState(null)
  const [messages, setMessages] = useState([])
  const [messageText, setMessageText] = useState('')
  const [groups, setGroups] = useState([])
  const [groupName, setGroupName] = useState('')
  const [friends, setFriends] = useState([])

  const clearError = () => setError('')

  const loadFeed = useCallback(async () => {
    try { setPosts((await api('/feed?limit=30')).posts || []) } catch (e) { setError(e.message) }
  }, [])
  const loadProfile = useCallback(async (id) => {
    try {
      const [profile, userPosts] = await Promise.all([api(`/users/${id}/profile`), api(`/users/${id}/posts`)])
      setProfileUser(profile); setProfilePosts(userPosts.posts || []); setSection('profile'); setView('app')
    } catch (e) { setError(e.message) }
  }, [])
  const loadChats = useCallback(async () => {
    try { setChats((await api('/chats')).chats || []) } catch (e) { setError(e.message) }
  }, [])
  const loadMessages = useCallback(async (id) => {
    try { setActiveChat(id); setMessages((await api(`/chats/${id}/messages`)).messages || []) }
    catch (e) { setError(e.message) }
  }, [])
  const loadGroups = useCallback(async () => {
    try { setGroups((await api('/groups')).groups || []) } catch (e) { setError(e.message) }
  }, [])
  const loadFriends = useCallback(async () => {
    try { setFriends((await api('/friends')).friends || []) } catch (e) { setError(e.message) }
  }, [])
  const loadMe = useCallback(async () => {
    if (!getToken()) return
    try { const profile = await api('/me'); setMe(profile); setView('app'); await loadFeed() }
    catch { setToken(null); setMe(null) }
  }, [loadFeed])

  useEffect(() => {
    loadMe()
    const token = new URLSearchParams(window.location.search).get('token')
    if (!token) return
    api(`/verify?token=${encodeURIComponent(token)}`, { auth: false })
      .then(() => { snack('Почта подтверждена'); setAuthView('login'); window.history.replaceState({}, '', window.location.pathname) })
      .catch((e) => { setError(e.message); setAuthView('login') })
  }, [loadMe])

  async function run(action, success) {
    clearError(); setBusy(true)
    try { await action(); if (success) snack(success) }
    catch (e) { setError(e.message || 'Ошибка') }
    finally { setBusy(false) }
  }

  const go = (name) => {
    setSection(name); setView('app'); clearError()
    if (name === 'feed') loadFeed()
    if (name === 'chats') loadChats()
    if (name === 'groups') loadGroups()
    if (name === 'new') loadFriends()
    if (name === 'profile' && me) loadProfile(me.id)
  }

  const openPreview = async () => {
    clearError(); setAuthView('preview')
    try { setPreviewPosts((await api('/feed/public?limit=20', { auth: false })).posts || []) }
    catch (e) { setError(e.message) }
  }

  const closeComposer = () => {
    postPreviews.forEach((item) => URL.revokeObjectURL(item.url))
    setPostPreviews([]); setPostFiles([]); setPostBody(''); setShowComposer(false)
  }

  const pickPhotos = (event) => {
    const files = Array.from(event.target.files || []).slice(0, 4)
    postPreviews.forEach((item) => URL.revokeObjectURL(item.url))
    setPostFiles(files)
    setPostPreviews(files.map((file) => ({ name: file.name, url: URL.createObjectURL(file) })))
    event.target.value = ''
  }

  const removePhoto = (index) => {
    URL.revokeObjectURL(postPreviews[index].url)
    setPostPreviews(postPreviews.filter((_, i) => i !== index))
    setPostFiles(postFiles.filter((_, i) => i !== index))
  }

  const submitLogin = (e) => {
    e.preventDefault()
    run(async () => {
      const data = await api('/login', { method: 'POST', auth: false, body: loginForm })
      setToken(data.token); setMe(data.user); setView('app'); setSection('feed'); await loadFeed()
    })
  }
  const submitRegister = (e) => {
    e.preventDefault()
    if (reg.password !== reg.confirm) return setError('Пароли не совпадают')
    const email = reg.email.trim().toLowerCase(); const login = reg.login.trim()
    if (!email.includes('@')) return setError('Введите корректную почту')
    if (!/^[A-Za-z0-9_]{3,32}$/.test(login)) return setError('Юзернейм: 3–32 символа')
    run(() => api('/register', { method: 'POST', auth: false, body: { email, login, password: reg.password } }),
      'Аккаунт создан — проверьте почту')
  }
  const submitPost = (e) => {
    e.preventDefault()
    run(async () => {
      if (!postBody.trim()) return
      const imageIds = []
      for (const file of postFiles) imageIds.push((await apiUpload('/upload', file)).id)
      await api('/posts', { method: 'POST', body: { body: postBody.trim(), image_ids: imageIds } })
      closeComposer(); await loadFeed()
    }, 'Пост опубликован')
  }
  const toggleLike = async (post) => {
    try {
      const data = await api(`/posts/${post.id}/like`, { method: post.liked ? 'DELETE' : 'POST' })
      setPosts((list) => list.map((p) => p.id === post.id ? { ...p, liked: !post.liked, likes: data.likes } : p))
    } catch (e) { snack(e.message) }
  }
  const toggleComments = async (post) => {
    if (commentsOpen[post.id]) { setCommentsOpen({ ...commentsOpen, [post.id]: false }); return }
    setCommentsOpen({ ...commentsOpen, [post.id]: true }); setCommentPostID(post.id)
    try { setComments({ ...comments, [post.id]: (await api(`/posts/${post.id}/comments`)).comments || [] }) }
    catch (e) { snack(e.message) }
  }
  const sendComment = async (e) => {
    e.preventDefault()
    if (!commentText.trim() || !commentPostID) return
    await run(async () => {
      await api(`/posts/${commentPostID}/comments`, { method: 'POST', body: { body: commentText.trim() } })
      setComments({ ...comments, [commentPostID]: (await api(`/posts/${commentPostID}/comments`)).comments || [] })
      setCommentText(''); await loadFeed()
    })
  }
  const sendMessage = async (e) => {
    e.preventDefault()
    if (!messageText.trim() || !activeChat) return
    await run(async () => {
      await api(`/chats/${activeChat}/messages`, { method: 'POST', body: { body: messageText.trim() } })
      setMessageText(''); await loadMessages(activeChat); await loadChats()
    })
  }
  const simpleAction = (url, body, reload, success) => run(async () => {
    await api(url, { method: 'POST', body }); await reload()
  }, success)
  const createGroup = () => run(async () => {
    if (!groupName.trim()) return
    await api('/groups', { method: 'POST', body: { name: groupName.trim(), description: '' } })
    setGroupName(''); await loadGroups()
  }, 'Группа создана')
  const changeFile = (endpoint, setter) => async (e) => {
    const file = e.target.files?.[0]; if (!file) return
    await run(async () => { setter(await apiUpload(endpoint, file)); setMe(await api('/me')) }, 'Обновлено')
  }
  const logout = () => {
    setToken(null); setMe(null); setPosts([]); setView('auth'); setAuthView('home'); clearError()
  }

  if (view === 'app') {
    const nav = [
      ['feed', 'auto_stories', 'Для вас'], ['chats', 'chat_bubble', 'Чаты'],
      ['groups', 'groups', 'Группы'], ['new', 'mark_email_unread', 'Новые'],
    ]
    return (
      <M3eTheme color="#2196F3" scheme="dark" strong-focus motion="standard">
        <div className="app-shell">
          <M3eNavRail className="m3e-rail">
            <M3eIconButton aria-label="Меню"><M3eIcon variant="rounded" name="menu" /></M3eIconButton>
            <M3eFab size="small" aria-label="Новый пост" onClick={() => setShowComposer(true)}>
              <M3eIcon variant="rounded" name="edit" />
            </M3eFab>
            <div className="rail-nav">
              {nav.map(([key, icon, label]) => (
                <div className="rail-item-wrap" key={key}>
                  <M3eIconButton variant={section === key ? 'tonal' : 'standard'} size="small"
                    aria-label={label} onClick={() => go(key)}>
                    <M3eIcon variant="rounded" name={icon} />
                  </M3eIconButton>
                  <span className="rail-label">{label}</span>
                </div>
              ))}
            </div>
          </M3eNavRail>
          <button className="profile-fab" aria-label="Профиль" onClick={() => me && loadProfile(me.id)}>
            <Avatar url={me?.avatar_url} login={me?.login} size={79} />
            <span className="avatar-camera"><M3eIcon variant="rounded" name="photo_camera" /></span>
          </button>

          <main className="content">
            <ErrorCallout message={error} />

            <M3eDialog className="post-dialog" open={showComposer} dismissible
              close-label="Закрыть" onCancel={closeComposer}>
              <span slot="header">Новый пост</span>
              <div className="dialog-body">
                <textarea className="composer-text" placeholder="Что нового?" value={postBody}
                  onChange={(e) => setPostBody(e.target.value)} rows={4} maxLength={10000} />
                <div className="dialog-counter">{postBody.length} / 10000</div>

                <div className="dialog-photos">
                  {postPreviews.map((item, index) => (
                    <div className="dialog-photo" key={item.url}>
                      <img src={item.url} alt={item.name} />
                      <button type="button" aria-label="Удалить фото" onClick={() => removePhoto(index)}>×</button>
                    </div>
                  ))}
                  {postPreviews.length < 4 && (
                    <button type="button" className="dialog-add"
                      onClick={() => document.getElementById('photo-input')?.click()}>
                      <M3eIcon variant="rounded" name="add_photo_alternate" />
                      <span>Фото {postPreviews.length}/4</span>
                    </button>
                  )}
                </div>
                <input id="photo-input" type="file" accept="image/*" multiple hidden onChange={pickPhotos} />
              </div>
              <div slot="actions" end className="dialog-actions">
                <M3eButton variant="text" size="small" onClick={closeComposer}>Отмена</M3eButton>
                <M3eButton variant="filled" size="small" disabled={busy || !postBody.trim()} onClick={submitPost}>
                  Опубликовать
                </M3eButton>
                {busy && <M3eLoadingIndicator aria-label="Публикация" />}
              </div>
            </M3eDialog>

            {section === 'feed' && <div className="feed-list">
              {posts.length === 0 && <p className="empty-state">Пока нет постов. Будь первым.</p>}
              {posts.map((post) => <PostCard key={post.id} post={post} onLike={toggleLike}
                onComment={toggleComments} commentsOpen={commentsOpen[post.id]} comments={comments[post.id]}
                commentText={commentText} setCommentText={setCommentText} onSendComment={sendComment} onProfile={loadProfile} />)}
            </div>}

            {section === 'profile' && profileUser && <div className="profile-page">
              <M3eCard variant="outlined" className="banner-card">
                <div slot="content" className="banner-wrap">
                  <img className="profile-banner" src={profileUser.banner_url || '/assets/banner10k.png'} alt="" draggable="false" />
                  {profileUser.is_self && <M3eButton variant="tonal" size="extra-small" className="banner-change"
                    onClick={() => document.getElementById('banner-input')?.click()}>Сменить баннер</M3eButton>}
                  <input id="banner-input" type="file" accept="image/*" hidden
                    onChange={changeFile('/banner', (d) => setProfileUser({ ...profileUser, banner_url: d.banner_url }))} />
                </div>
              </M3eCard>
              <div className="profile-head">
                <Avatar url={profileUser.avatar_url} login={profileUser.login} size={64} />
                {profileUser.is_self
                  ? <M3eButton variant="tonal" size="extra-small" onClick={() => document.getElementById('avatar-input')?.click()}>
                      Сменить аватар</M3eButton>
                  : <M3eButton variant={profileUser.is_following ? 'outlined' : 'filled'} size="extra-small"
                      onClick={() => simpleAction(`/users/${profileUser.id}/follow`, {}, () => loadProfile(profileUser.id), 'Готово')}>
                      {profileUser.is_following ? 'Отписаться' : 'Подписаться'}</M3eButton>}
                <input id="avatar-input" type="file" accept="image/*" hidden
                  onChange={changeFile('/avatar', (d) => setMe({ ...me, avatar_url: d.avatar_url }))} />
              </div>
              <h2>{profileUser.display_username || profileUser.login}</h2>
              <p className="muted">@{profileUser.login} · {profileUser.email}</p>
              <div className="stats">
                <span><b>{profileUser.posts}</b> постов</span>
                <span><b>{profileUser.followers}</b> подписчиков</span>
                <span><b>{profileUser.following}</b> подписок</span>
              </div>
              {!profileUser.is_self && <div className="profile-actions">
                <M3eButton variant="outlined" size="extra-small" onClick={() => simpleAction('/friends', { user_id: profileUser.id }, loadFriends, 'Заявка в друзья')}>В друзья</M3eButton>
                <M3eButton variant="outlined" size="extra-small" onClick={() => simpleAction('/chats', { type: 'direct', user_id: profileUser.id }, loadChats, 'Чат открыт')}>Написать</M3eButton>
                <M3eButton variant="text" size="extra-small" onClick={() => simpleAction('/chats/request', { user_id: profileUser.id }, loadChats, 'Заявка на чат')}>Заявка на чат</M3eButton>
              </div>}
              <M3eDivider />
              {profilePosts.map((post) => <PostCard key={post.id} post={{ ...post, author: { id: profileUser.id, login: profileUser.login, avatar_url: profileUser.avatar_url, badges: profileUser.badges }, liked: false, images: [] }} onProfile={loadProfile} />)}
            </div>}

            {section === 'chats' && <div className="split-view">
              <M3eList className="side-list">
                <M3eListItem>Чаты</M3eListItem>
                {chats.map((chat) => <M3eListItem key={chat.id} selected={activeChat === chat.id} onClick={() => loadMessages(chat.id)}>
                  <M3eIcon variant="rounded" slot="leading" name={chat.type === 'group' ? 'groups' : 'chat_bubble'} />
                  {chat.name || `Чат ${chat.id}`}
                  <span slot="supporting-text">{chat.status}</span>
                </M3eListItem>)}
              </M3eList>
              <M3eCard variant="outlined" className="chat-panel">
                <div slot="content">
                  {activeChat ? <>
                    <div className="messages">
                      {messages.slice().reverse().map((m) => <M3eListItem key={m.id}>
                        <Avatar slot="leading" url={m.sender.avatar_url} login={m.sender.login} size={24} />
                        <b>{m.sender.login}</b> {m.body}
                        <span slot="supporting-text">{timeAgo(m.created_at)}</span>
                      </M3eListItem>)}
                    </div>
                    <form className="comment-form" onSubmit={sendMessage}>
                      <input className="field" placeholder="Сообщение" value={messageText} onChange={(e) => setMessageText(e.target.value)} />
                      <M3eButton variant="filled" size="extra-small" onClick={sendMessage}>Отправить</M3eButton>
                    </form>
                  </> : <p className="muted">Выбери чат или напиши пользователю из профиля.</p>}
                </div>
              </M3eCard>
            </div>}

            {section === 'groups' && <div className="feed-list">
              <M3eCard variant="outlined" className="composer">
                <div slot="content" className="composer-actions">
                  <input className="field" placeholder="Название группы" value={groupName} onChange={(e) => setGroupName(e.target.value)} />
                  <M3eButton variant="filled" size="extra-small" onClick={createGroup}>Создать группу</M3eButton>
                </div>
              </M3eCard>
              {groups.map((group) => <M3eCard variant="filled" key={group.id}>
                <div slot="content">
                  <img className="group-banner" src={group.banner_url} alt="" draggable="false" />
                  <h3>{group.name}</h3><p className="muted">{group.description} · {group.members} участников</p>
                  {!group.joined && <M3eButton variant="outlined" size="extra-small"
                    onClick={() => simpleAction(`/groups/${group.id}/join`, {}, loadGroups, 'Вы в группе')}>Вступить</M3eButton>}
                </div>
              </M3eCard>)}
            </div>}

            {section === 'new' && <M3eList className="feed-list">
              <M3eListItem>Заявки и друзья</M3eListItem>
              {friends.length === 0 && <M3eListItem><span slot="supporting-text">Пока нет заявок.</span></M3eListItem>}
              {friends.map((f) => <M3eListItem key={f.id}>
                <Avatar slot="leading" url={f.avatar_url} login={f.login} size={36} />
                {f.login} · {f.status} · {f.direction}
                {f.direction === 'incoming' && f.status === 'pending' &&
                  <M3eButton slot="trailing" variant="filled" size="extra-small"
                    onClick={() => simpleAction('/friends', { user_id: f.id, accept: true }, loadFriends, 'Принято')}>Принять</M3eButton>}
              </M3eListItem>)}
            </M3eList>}
          </main>
        </div>
      </M3eTheme>
    )
  }

  return (
    <M3eTheme color="#2196F3" scheme="dark" strong-focus motion="standard">
      <main className="center-screen">
        <div className={authView === 'preview' ? 'screen-card preview-card' : 'screen-card'}>
          {authView === 'home' && <>
            <Logo />
            <p className="subtitle">Тестовый инстанс. будьте готовы к лагам и т.д</p>
            <div className="button-row">
              <M3eButton variant="filled" size="medium" onClick={() => { setAuthView('login'); clearError() }}>Войти</M3eButton>
              <M3eButton variant="filled" size="medium" onClick={openPreview}>Просмотр</M3eButton>
            </div>
          </>}
          {authView === 'login' && <>
            <Logo /><ErrorCallout message={error} />
            <form onSubmit={submitLogin} noValidate className="form-stack">
              <Field id="login-id" label="Юзернейм или Почта" autoComplete="username" value={loginForm.identifier}
                onChange={(v) => setLoginForm({ ...loginForm, identifier: v })} />
              <Field id="login-pass" label="Пароль" type="password" autoComplete="current-password" value={loginForm.password}
                onChange={(v) => setLoginForm({ ...loginForm, password: v })} />
              <div className="primary-action">
                <M3eButton variant="filled" size="medium" disabled={busy} onClick={submitLogin}>Войти</M3eButton>
                {busy && <M3eLoadingIndicator aria-label="Вход" />}
              </div>
            </form>
            <div className="button-row tiny-row">
              <M3eButton variant="filled" size="extra-small" onClick={() => snack('Google пока не настроен')}>Google</M3eButton>
              <M3eButton variant="filled" size="extra-small" onClick={() => { setAuthView('register'); clearError() }}>Регистрация</M3eButton>
            </div>
          </>}
          {authView === 'register' && <>
            <Logo /><ErrorCallout message={error} />
            <form onSubmit={submitRegister} noValidate className="form-stack">
              <div className="field-pair">
                <Field id="reg-email" label="Почта" type="email" value={reg.email} onChange={(v) => setReg({ ...reg, email: v })} />
                <Field id="reg-login" label="Юзернейм" value={reg.login} onChange={(v) => setReg({ ...reg, login: v })} />
              </div>
              <Field id="reg-pass" label="Пароль" type="password" value={reg.password} onChange={(v) => setReg({ ...reg, password: v })} />
              <Field id="reg-confirm" label="Опять пароль" type="password" value={reg.confirm} onChange={(v) => setReg({ ...reg, confirm: v })} />
              <div className="primary-action">
                <M3eButton variant="filled" size="medium" disabled={busy} onClick={submitRegister}>Зарегистрироваться</M3eButton>
                {busy && <M3eLoadingIndicator aria-label="Регистрация" />}
              </div>
            </form>
            <div className="button-row tiny-row">
              <M3eButton variant="filled" size="extra-small" onClick={() => snack('Google пока не настроен')}>Google</M3eButton>
              <M3eButton variant="filled" size="extra-small" onClick={() => { setAuthView('login'); clearError() }}>Вход</M3eButton>
            </div>
          </>}
          {authView === 'preview' && <>
            <Logo /><p className="subtitle">Публичная лента</p><ErrorCallout message={error} />
            <div className="feed-list">
              {previewPosts.length === 0 && <p className="empty-state">Постов пока нет</p>}
              {previewPosts.map((post) => <PostCard key={post.id} post={post} onProfile={() => {}} />)}
            </div>
            <M3eButton variant="outlined" size="extra-small" onClick={() => setAuthView('home')}>Назад</M3eButton>
          </>}
        </div>
      </main>
    </M3eTheme>
  )
}
