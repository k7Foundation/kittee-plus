const TOKEN_KEY = 'kitteeplus_token'

export function getToken() {
  return localStorage.getItem(TOKEN_KEY)
}

export function setToken(token) {
  if (token) localStorage.setItem(TOKEN_KEY, token)
  else localStorage.removeItem(TOKEN_KEY)
}

export async function apiUpload(path, file) {
  const token = getToken()
  const form = new FormData()
  form.append('file', file)
  let response
  try {
    response = await fetch(`/api${path}`, {
      method: 'POST',
      headers: token ? { Authorization: `Bearer ${token}` } : undefined,
      body: form,
    })
  } catch {
    throw new Error('Не удалось загрузить файл')
  }
  let data = {}
  try {
    data = await response.json()
  } catch {
    // empty response
  }
  if (!response.ok) {
    const err = new Error(data.error || `Ошибка ${response.status}`)
    err.code = data.code
    throw err
  }
  return data
}

export async function api(path, { method = 'GET', body, auth = true } = {}) {
  const headers = { 'Content-Type': 'application/json' }
  const token = getToken()
  if (auth && token) headers.Authorization = `Bearer ${token}`

  let response
  try {
    response = await fetch(`/api${path}`, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch (e) {
    throw new Error('Не удалось связаться с сервером')
  }

  let data = {}
  try {
    data = await response.json()
  } catch {
    // пустой ответ — нормально для некоторых ошибок
  }

  if (!response.ok) {
    const err = new Error(data.error || `Ошибка ${response.status}`)
    err.code = data.code
    err.status = response.status
    throw err
  }
  return data
}
