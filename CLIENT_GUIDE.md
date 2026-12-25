# Kittee Plus Client Guide

Руководство для разработчиков мобильных клиентов **iOS (Swift)** и **Android (Kotlin)**:
от первого запуска и входа до создания MCP-токена или бота, работы с чатами,
уведомлениями и настройками конфиденциальности.

---

## 0. Менеджер инстансов (рекомендовано)

Рекомендуется добавить в клиент **менеджер инстансов**: экран/настройку, где пользователь
может выбрать сервер Kittee Plus, добавить свой инстанс и переключаться между ними.
Токены сессии и MCP-токены привязываются к выбранному инстансу и хранятся отдельно.

**Официальный инстанс по умолчанию:** `https://kitteeplus.nikiya.xyz`

```json
{
  "default_instance": {
    "name": "Kittee Plus",
    "url": "https://kitteeplus.nikiya.xyz",
    "api_base": "https://kitteeplus.nikiya.xyz/api/v1",
    "official": true
  }
}
```

При добавлении инстанса проверяйте `GET <url>/config`:
`service == "kitteeplus"`, `api_version == "v1"`, `official_instance` и `kv_supported`
(флаг KV имеет смысл только на официальном инстансе).

## 1.1. Время и часовой пояс

Все временные метки API (`created_at`, `expires_at`, `verification_requested_at`,
`last_used_at`, `read_at`, `updated` в `/stats.php`) приходят в **UTC** в формате
ISO 8601 (`2026-12-24T20:47:00Z`). Клиент должен **автоматически переводить их
в часовой пояс пользователя** (по умолчанию — пояс устройства), без ручного выбора.

- iOS: `ISO8601DateFormatter().date(from: string)` → `date.formatted(date: .abbreviated, time: .shortened)` (использует `TimeZone.current`).
- Android: `Instant.parse(string).atZone(ZoneId.systemDefault())` → `DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM)`.
- Web/React: `new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(iso))`.

## 1. Базовые сведения об API

- Канонический префикс: `https://<host>/api/v1`
- Старый префикс `/api` работает как алиас V1, но новым клиентам использовать его не нужно.
- Формат данных: JSON, `Content-Type: application/json; charset=utf-8`.
- Авторизация: `Authorization: Bearer <token>`.
- Версия API дублируется в каждом ответе: заголовок `X-Kitteeplus-Api-Version: v1`.
- Ошибки всегда в одном формате:

```json
{"error": "verify your email before using Kittee Plus", "code": "email_not_verified"}
```

HTTP-коды: `400` — неверный запрос, `401` — нет/просрочен токен или
неверные учётные данные, `403` — запрещено (бан, неподтверждённый email,
приватность), `404` — не найдено, `409` — конфликт (email/login/username занят),
`500` — внутренняя ошибка.

### Проверка сервера и конфиг

`GET /health` → `{"status":"ok"}`

`GET /config` (или `GET /api/v1/config`) — публичная конфигурация инстанса:

```json
{
  "service": "kitteeplus",
  "api_version": "v1",
  "api_base": "/api/v1",
  "instance_name": "Kittee Plus",
  "registration_enabled": true,
  "require_email_verification": true,
  "registration_disabled_reason": ""
}
```

Клиент должен прочитать конфиг при старте и учитывать:

- `registration_enabled` — показывать ли экран регистрации;
- `require_email_verification` — нужен ли экран/шаг подтверждения почты;
- `instance_name` — название инстанса в UI.

---

### Политика конфиденциальности и условия использования

Клиент должен запрашивать документы с инстанса и показывать их в приложении
(экран регистрации, настройки и т.п.):

- `GET /api/v1/legal` — список документов со ссылками и датой обновления;
- `GET /api/v1/legal/privacy` — политика конфиденциальности (`content` в Markdown);
- `GET /api/v1/legal/terms` — условия использования (`content` в Markdown);
- `?format=markdown` — тот же документ как `text/markdown` для прямого рендера.

Пример ответа `GET /api/v1/legal/privacy`:

```json
{
  "id": "privacy",
  "title": "Политика конфиденциальности",
  "format": "markdown",
  "updated_at": "2026-12-25",
  "url": "/api/v1/legal/privacy",
  "content": "# Политика конфиденциальности\n..."
}
```

Документы публичные, авторизация не нужна. Текст Markdown рендерите в клиенте
или открывайте по URL документа.

## 2. Поток входа (email + пароль)

### 2.1. Регистрация

`POST /api/v1/register`

```json
{"email": "user@example.com", "login": "username", "password": "password123"}
```

Требования: корректный email, `login` 3–32 символа `[A-Za-z0-9_]`, пароль от 8 символов.
Ответ `201`:

```json
{"status": "ok", "user_id": 42}
```

### 2.2. Вход

`POST /api/v1/login`

```json
{"identifier": "username_or_email", "password": "password123"}
```

Успех `200`:

```json
{
  "token": "session_token_here",
  "expires_at": "2027-01-23T12:00:00Z",
  "user": {
    "id": 42,
    "email": "user@example.com",
    "email_missing": false,
    "login": "username",
    "email_verified": true,
    "avatar_url": null
  }
}
```

Если в инстансе включено подтверждение почты и email ещё не подтверждён,
сервер вернёт `403` с `code: "email_not_verified"` и **не выдаст сессию**.
В этом случае клиент показывает экран верификации.

Если на аккаунте вообще нет почты (например, перенесён из Kittee), вход разрешён,
а в ответе будет `"email_missing": true` (и пустой `email`; то же поле есть в `GET /api/v1/me`).
Клиент **обязан автоматически попросить указать почту** и отправить её:

```
POST /api/v1/me/email
{"email": "user@example.com"}
```

Ответ: `{"status": "ok", "email": "...", "email_verified": false, "verification_sent": true}`.
На почту придёт письмо для подтверждения; текущая сессия продолжает работать, а новый
вход до подтверждения вернёт `403 email_not_verified`.

### 2.3. Подтверждение почты

Пользователь получает письмо со ссылкой вида `https://<host>/verify?token=...`.
Мобильный клиент регистрирует deep link на свой URL-схем или universal/app link и
при получении токена вызывает:

`GET /api/v1/verify?token=<token>` → `{"status":"ok","message":"email verified"}`

Если письмо не пришло или нужно переотправить:

- `POST /api/v1/resend-verification` с `{"email": "user@example.com"}` — повторная отправка (есть кулдаун 60 секунд);
- `GET|POST /api/v1/doineedtoreverifyemail` с `?email=` или телом `{"email": "..."}`
  (либо с `Authorization: Bearer <token>`) — проверка статуса. Ответ строго один из двух:

```json
{"need_verify": true, "verification_requested_at": "2026-12-24T20:00:00Z"}
```

```json
{"need_verify": false}
```

Если `need_verify: true`, сервер сразу отправляет письмо повторно.
В режиме без почты (`require_email_verification: false` / SMTP не настроен) всегда `false`.

### 2.4. Токен сессии

После входа храните `token` в защищённом хранилище:

- iOS — Keychain (`kSecClassGenericPassword`);
- Android — EncryptedSharedPreferences / Android Keystore (или DataStore + шифрование).

Для выхода достаточно удалить токен на клиенте (отдельного logout-эндпоинта у сессий нет).
При `401 invalid_session` очищайте токен и отправляйте пользователя на экран входа.

---

## 3. Минимальный HTTP-клиент

### Swift (URLSession)

```swift
struct APIError: Decodable, Error {
    let error: String
    let code: String?
}

final class KitteeAPI {
    let base = URL(string: "https://your.host")!
    var token: String? // храните в Keychain

    func request<T: Decodable>(_ path: String,
                               method: String = "GET",
                               body: Encodable? = nil) async throws -> T {
        var req = URLRequest(url: base.appendingPathComponent("api/v1" + path))
        req.httpMethod = method
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        if let token { req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        if let body { req.httpBody = try JSONEncoder().encode(body) }

        let (data, resp) = try await URLSession.shared.data(for: req)
        let status = (resp as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else {
            throw (try? JSONDecoder().decode(APIError.self, from: data))
                ?? APIError(error: "HTTP \(status)", code: nil)
        }
        return try JSONDecoder().decode(T.self, from: data)
    }
}
```

### Kotlin (OkHttp + kotlinx.serialization)

```kotlin
class KitteeApi(private val baseUrl: String, var token: String? = null) {
    private val client = OkHttpClient()
    private val json = Json { ignoreUnknownKeys = true }

    suspend fun request(
        path: String,
        method: String = "GET",
        body: String? = null
    ): String = withContext(Dispatchers.IO) {
        val builder = Request.Builder()
            .url("$baseUrl/api/v1$path")
            .header("Content-Type", "application/json")
        token?.let { builder.header("Authorization", "Bearer $it") }
        if (body != null) {
            builder.method(method, body.toRequestBody("application/json".toMediaType()))
        } else {
            builder.method(method, null)
        }
        client.newCall(builder.build()).execute().use { resp ->
            val text = resp.body?.string().orEmpty()
            if (!resp.isSuccessful) throw ApiException(resp.code, text)
            text
        }
    }
}
```

> На iOS для `https://` ничего дополнительно не нужно. Для локальной разработки
> по `http://` добавьте ATS-исключение только для dev-домена. На Android cleartext
> разрешайте только в debug-сборке (`networkSecurityConfig`).

---

## 4. Основные экраны и запросы

Все запросы ниже требуют `Authorization: Bearer <session_token>`.

### Профиль и лента

- `GET /api/v1/me` — свой профиль (`id`, `login`, `display_name`, `email`, `email_verified`, `is_bot`, `bot_kind`, `badges`, `is_admin`, `banner`).
- `PATCH /api/v1/me` — изменить отображаемое имя: `{"display_name": "Имя"}` (1–64 символа).
- `POST /api/v1/me/email` — добавить или сменить почту: `{"email": "..."}` (отправляет письмо для подтверждения).
- `POST /api/v1/me/password` — сменить пароль: `{"current_password": "...", "new_password": "..."}` (новый — минимум 8 символов).
- `GET /api/v1/feed?limit=20&offset=0` — лента.
- `GET /api/v1/feed/public?limit=20&offset=0` — публичная лента без авторизации.
- `GET /api/v1/public/users/{username}` — публичный профиль по username без авторизации
  (`id`, `login`, `display_name`, `avatar_url`, `banner_url`, `badges`, `followers`, `following`,
  `posts` — количество публикаций, `posts_list` — до 50 последних публикаций с `id`, `body`,
  `created_at`, `ai_generated`, `likes`, `comments`, `images`, `created_at`). Почта не возвращается;
  для закрытого профиля — `403 profile_private`. Страница лендинга: `/u/{username}` (если публикаций
  нет, показывается заглушка с Lottie-анимацией).
- `GET /api/v1/recommendations?limit=20&offset=0` — умная лента; у постов есть `score` и `reasons`.
- `GET /api/v1/users/{id}/profile`, `GET /api/v1/users/{id}/posts`.
- `POST|DELETE /api/v1/users/{id}/follow`.
- `POST /api/v1/posts` — `{"body": "...", "image_ids": [1,2], "group_id": null, "ai_generated": false}`. Публикации создаются только из мобильного приложения Kittee: запросы из браузера (с заголовками `Origin`/`Referer`) получают `403` с `code: "posts_mobile_only"`.
- `DELETE /api/v1/posts/{id}` — удалить собственную публикацию. Удалить чужой пост нельзя (`403 forbidden`). Вместе с постом удаляются его комментарии, лайки и картинки; открытые жалобы на пост помечаются `actioned`.
- `POST|DELETE /api/v1/posts/{id}/like`.
- `GET|POST /api/v1/posts/{id}/comments`, `DELETE /api/v1/comments/{id}`.
- `POST /api/v1/upload`, `POST /api/v1/avatar`, `POST /api/v1/banner` — загрузка изображений (`multipart/form-data`, поле `file`).
- `GET|POST /api/v1/groups`, `POST /api/v1/groups/{id}/join`.
- `GET|POST /api/v1/friends` — `{"user_id": 42}` отправить заявку, `{"user_id": 42, "accept": true}` принять.

### Чаты

- `GET /api/v1/chats` — список чатов; `last_message` уже расшифрован сервером.
- `POST /api/v1/chats` с `{"user_id": 42}` — открыть/создать личный чат.
  Если пользователь не друг и его приватность `request`, вернётся
  `403 chat_request_required`; если `nobody` — `403 messages_disabled`.
- `POST /api/v1/chats` с `{"type": "request", "user_id": 42}` — отправить запрос на чат.
- Открытие чата получателем (`POST /api/v1/chats` с `user_id`) принимает запрос: статус
  `pending` меняется на `active`, и обоим можно писать. До принятия отправитель получает
  `403 chat_request_pending`.
- `POST /api/v1/chats` с `{"type": "group", "name": "...", "member_ids": [1,2]}` — групповой чат.
- `GET /api/v1/chats/{id}/messages`, `POST /api/v1/chats/{id}/messages` с `{"body": "..."}`.

Шифрование чатов полностью прозрачно для клиента: сервер шифрует тела сообщений
(AES-256-GCM) при сохранении и расшифровывает при выдаче. Клиент работает с обычным текстом.

### Настройки конфиденциальности

`GET /api/v1/privacy`

```json
{
  "who_can_message_first": "request",
  "who_can_friend_request": "all",
  "who_can_comment": "all",
  "who_can_view_posts": "all",
  "profile_type": "public",
  "options": {
    "who_can_message_first": ["all", "request", "nobody"],
    "who_can_friend_request": ["all", "friends_of_friends", "nobody"],
    "who_can_comment": ["all", "friends", "nobody"],
    "who_can_view_posts": ["all", "friends", "friends_of_friends"],
    "profile_type": ["public", "private"]
  }
}
```

`PATCH /api/v1/privacy` (можно передавать только изменяемые поля):

```json
{
  "who_can_message_first": "nobody",
  "who_can_friend_request": "friends_of_friends",
  "who_can_comment": "friends",
  "who_can_view_posts": "friends",
  "profile_type": "public"
}
```

Локализация значений в UI:

| Поле | Значение | Подпись |
|---|---|---|
| `who_can_message_first` | `all` | Все |
| | `request` | Запрос |
| | `nobody` | Никто |
| `who_can_friend_request` | `all` | Все |
| | `friends_of_friends` | Друзья друзей |
| | `nobody` | Никто |
| `who_can_comment` | `all` | Все |
| | `friends` | Друзья |
| | `nobody` | Никто |
| `who_can_view_posts` | `all` | Все |
| | `friends` | Друзья |
| | `friends_of_friends` | Друзья друзей |
| `profile_type` | `public` | Открытый |
| | `private` | Закрытый |

Поведение:
- `who_can_view_posts` ограничивает видимость постов автора в ленте, публичной ленте,
  рекомендациях и `GET /api/v1/users/{id}/posts` (`403 posts_private`, если доступ закрыт).
  Свои посты автор видит всегда.
- `profile_type: "private"` скрывает профиль и посты от всех, кроме друзей:
  `GET /api/v1/users/{id}/profile` вернёт `403 profile_private`, посты не попадут в ленты
  и рекомендации. Друзья и сам владелец видят профиль как обычно.

---

## 5. Создание MCP-токена из клиента

MCP-токен привязан к аккаунту пользователя и используется в MCP-клиентах/агентах
(например, в конфиге `mcpServers`) как `KITTEEPLUS_TOKEN`.

1. Пользователь открывает раздел «MCP / AI-доступ».
2. Клиент запрашивает список: `GET /api/v1/mcp/tokens`.
3. По кнопке «Создать токен»: `POST /api/v1/mcp/tokens` с `{"name": "Мой iPhone"}`.

Ответ `201` (токен показывается **один раз** — сразу сохраните/покажите пользователю):

```json
{
  "id": 5,
  "name": "Мой iPhone",
  "token": "kpm_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",
  "created_at": "2026-12-24T20:00:00Z"
}
```

4. Отозвать токен: `DELETE /api/v1/mcp/tokens/5` → `{"status": "ok"}`.
   После отзыва запросы с этим токеном получают `401`.

Список токенов (`GET /api/v1/mcp/tokens`) возвращает только метаданные:
`id`, `name`, `created_at`, `last_used_at`, `revoked_at`, `revoked` — сам токен повторно не отдаётся.

---

## 6. Создание бота из клиента

Бот — отдельный вид пользователя: без email и пароля, только `@username` и токен.
Виды: `mcp` (по умолчанию) и `regular` (обычный бот).

`POST /api/v1/mcp/bots`

```json
{"username": "@my_helper_bot", "kind": "mcp", "name": "My Helper"}
```

- `username` — 3–32 символа `[A-Za-z0-9_]`, ведущий `@` можно передавать или нет;
- `kind` — `"mcp"` или `"regular"`;
- `name` — необязательное отображаемое имя (по умолчанию `@username`).

Ответ `201`:

```json
{
  "status": "ok",
  "bot": {
    "id": 77,
    "username": "@my_helper_bot",
    "login": "my_helper_bot",
    "display_username": "My Helper",
    "kind": "mcp",
    "is_bot": true,
    "created_at": "2026-12-24T20:00:00Z"
  },
  "token": "kpm_yyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy",
  "token_id": 9
}
```

Токен бота показывается один раз. Для бота он является единственным способом входа:
`POST /api/v1/login` для ботов запрещён. С этим токеном бот работает как обычный
пользователь: постит, лайкает, комментирует, репортит и использует чаты
(может открывать личные чаты без дружбы). Отозвать токен бота можно через
`DELETE /api/v1/mcp/tokens/{token_id}`.

`GET /api/v1/mcp/bots` — список созданных вами ботов.

### Репорты (доступно и ботам)

`POST /api/v1/reports`

```json
{
  "target_type": "post",
  "target_id": 123,
  "reason": "spam",
  "details": "необязательные подробности"
}
```

`target_type`: `post`, `comment`, `user`, `message`.
`GET /api/v1/reports` — свои репорты (администраторы видят все).

### Админ-панель (веб, `/admin`)

Веб-панель доступна на лендинге по адресу `/admin` и только аккаунтам с
`advcusers.is_admin = true` (в `GET /api/v1/me` это поле `is_admin`).
В менеджере аккаунта у администратора появляется кнопка «Админ-панель».
Остальным API возвращает `403` с `code: "forbidden_admin"`.

Возможности панели:

- обзор: количество пользователей, активных, ботов, админов, блокировок, публикаций, комментариев, жалоб и активных MCP-токенов;
- пользователи: поиск и фильтры (`admins`, `moderators`, `banned`, `bots`), выдача/снятие ролей и галочек, блокировка с причиной;
- новый пост: публикация текста с картинками (до 4 штук) от имени администратора; картинки загружаются через `POST /api/v1/upload`, затем пост создаётся через `POST /api/v1/admin/posts`;
- публикации: поиск по тексту/автору и удаление;
- жалобы: фильтр по статусу, смена статуса (`open`, `reviewed`, `dismissed`, `actioned`) и удаление публикации/комментария прямо из жалобы.

Администратор не может снять права администратора с самого себя или заблокировать
себя. При блокировке все сессии пользователя удаляются, а его запросы начинают
получать `403 account_banned`.

Создать пост из админ-панели можно только через админский эндпоинт
`POST /api/v1/admin/posts` (`{"body": "...", "image_ids": [1,2]}`): обычный
`POST /api/v1/posts` из браузера по-прежнему запрещён для всех, включая админов.

---

## 6.1. Флаг KV (официальный инстанс)

Флаг `kv` — это свойство **инстанса**, а не конкретного клиента:

- `GET /config` отдаёт `official_instance` и `kv_supported` — работает ли инстанс с флагом KV.
- `kv: true` — это **статус аккаунта**: пользователь оригинально был в Kittee Videos,
  и его аккаунт прошёл миграцию. Это **не бейдж** и не наклейка: не рисуйте отдельный
  иконка/бейдж KV. В интерфейсе допустима текстовая пометка рядом с датой регистрации
  на экране профиля: «Аккаунт был мигрирован из Kittee Videos».

Поля `kv`, `original_kv_user`, `account_migrated` приходят **только в профиле**:

- `GET /api/v1/me`;
- `GET /api/v1/users/{id}/profile`.

```json
{
  "login": "old_kv_user",
  "kv": true,
  "original_kv_user": true,
  "account_migrated": true
}
```

Если флаг не установлен или инстанс неофициальный (нет колонки `kv`) — все три поля `false`.
Публичный профиль `GET /api/v1/public/users/{username}` дополнительно отдаёт `migrated_from_kv`:
`true`, если стоит флаг `kv` и `created_at` раньше 1 августа 2026. Отметку «аккаунт
мигрирован из Kittee Videos» показывайте **только на экране профиля**: в ленте и
рекомендациях этих полей нет, метки и бейджа в ленте делать не нужно. KV не входит
в массив `badges` — это статус аккаунта, а не наклейка.

## 6.2. Username вместо ID

Где это возможно, пользователя можно указывать username вместо числового ID
(с префиксом `@` или без; регистр не важен):

- `GET /api/v1/users/{user}/profile`, `GET /api/v1/users/{user}/posts`,
  `POST|DELETE /api/v1/users/{user}/follow` — в path можно передать и ID, и username.
- `POST /api/v1/friends` — `{"user_id": 42}` или `{"user_id": "@name"}`.
- `POST /api/v1/chats` — личный чат/запрос: `{"user_id": "@name"}`;
  групповой чат: `member_ids` может содержать и числа, и username.
- Числовые ID по-прежнему работают и полностью обратно совместимы.
- Неизвестный username/ID: для path-эндпоинтов — `404 not_found`, для ссылок в
  теле запроса (`friends.user_id`, `chats.user_id`, `member_ids`) — `400 bad_request`.

## 6.3. Бейджи (обязательны для всех клиентов Kittee Plus)

- Каждый клиент Kittee Plus обязан поддерживать и показывать бейджи пользователей.
  `badges` — массив путей иконок в объектах пользователя: `/me`, профиль, автор поста
  в ленте/рекомендациях, друзья, отправитель сообщения в чате, автор комментария.
  Рисуйте все бейджи из массива; пустой массив = бейджей нет. Не выдумывайте бейджи
  и не выводите их из флагов — используйте `badges`.
- KV **не бейдж**: поля `kv`, `original_kv_user`, `account_migrated`,
  `migrated_from_kv` описывают статус миграции из Kittee Videos. Не добавляйте их
  в `badges` и не рисуйте бейдж KV; допустима только текстовая пометка на профиле.
- Типы бейджей: Admin, Moderator, Verified, MaxVerified, KitteeAccount. Пути
  приходят в API — используйте возвращённые значения, а не хардкод.
- Если клиент не умеет показывать бейджи, интеграция считается неполной.
  Проверьте бейджи в ленте, профиле, друзьях, комментариях и чате.

## 6.4. Модерация: мут, скрытие поста, удаление поста с медиа и удаление аккаунта

Админ-панель (`/admin`) использует `/api/v1/admin/...` и требует прав администратора.

### Запрос почты

`POST /api/v1/admin/users/{id}/request-email` — создаёт in-app уведомление для пользователя
с template `request_email` и `params.actor` (логин админа). Почта не отправляется: клиент
должен показать уведомление и подсказать добавить/подтвердить email (`POST /api/v1/me/email`).

### Мут

`PATCH /api/v1/admin/users/{id}` с `is_muted: true`, `muted_until` (RFC3339; `null` = без срока)
и `muted_reason` (необязательно, до 500 символов).

- Мут блокирует создание постов, комментарии и отправку сообщений в чатах. Логин, чтение
  ленты/профилей и другие действия не блокируются.
- При попытке отправить post/comment/message возвращается `403 account_muted` с полями
  `reason` и `muted_until`.
- `muted_until` в прошлом не действует; `is_muted: false` снимает мут и очищает срок/причину.
- В админ-панели есть чекбокс мута, срок (без срока / 1 час / 24 часа / 7 дней) и причина;
  в списке пользователей показывается статус, есть фильтр `muted`.

### Скрытие поста

`POST /api/v1/admin/posts/{id}/hide` body `{ "reason": "..." }` (reason необязателен, до 500).
`POST /api/v1/admin/posts/{id}/unhide`.

Скрытый пост не отдаётся в `/feed`, `/recommendations`, публичном профиле и
`/users/{id}/posts`; комментарии к нему недоступны. Автор получает уведомление
template `post_hidden` с `post_id` и `params.actor`/`params.reason`. В админке пост
помечается «скрыт» и можно восстановить.

`DELETE /api/v1/admin/posts/{id}` удаляет пост, записи `post_images` и файлы
изображений/превью; ответ содержит `media_deleted` (количество удалённых файлов).
Открытые жалобы на пост помечаются `actioned`.

### Корневое удаление аккаунта

`DELETE /api/v1/admin/users/{id}` — жёсткое удаление аккаунта (не бан/скрытие): удаляет
пользователя и связанные данные (посты, комментарии, лайки, подписки, друзья, чаты/сообщения,
сессии, уведомления/жалобы, связанные legacy-таблицы) и файлы аватара/баннера/медиа постов.
Собственный аккаунт удалить нельзя (`400 cannot_delete_self`). Ответ содержит `media_deleted`.

### Клиентам и админ-панели

- Обрабатывать `403 account_muted`: показать причину/срок и запретить пост, комментарий,
  отправку сообщения.
- Отображать уведомления `post_hidden` (скрытие поста, reason) и `request_email`
  (запрос почты); `actor_badges` показывать.
- Скрытые посты не приходят в ленты/профили; при использовании обновлённого API
  дополнительная фильтрация не обязательна, но допустима.
- Админ-панель: запрос почты, мут/снятие, скрыть/восстановить пост, удаление поста
  с медиа, корневое удаление аккаунта.

## 6.5. Возраст и контакты

- Минимальный возраст — 12 лет и старше. Возраст не запрашивается и не проверяется.
  Если пользователю меньше 12 (включая младше 11), он может использовать Сервис, но
  сервис не гарантирует, что его не заблокируют/не удалят, если станет известно,
  что ему меньше 12, в том числе если он укажет 11.
- Обращения направляйте через интерфейс/формы и каналы в Сервисе (например, контакты
  администраторов или GitHub). Почтовый ящик для получения ответа не поддерживается.

---

## 7. WebSocket-уведомления

Подключение: `wss://<host>/api/v1/ws?token=<session_or_mcp_token>`
(или заголовок `Authorization: Bearer <token>`).

При подключении сервер досылает последние непрочитанные уведомления, затем новые события.
В событиях и REST-ответе уведомлений есть `actor_badges` — бейджи автора; клиент должен
их показывать. WebSocket-соединение не должно закрываться через 5 секунд: при обрыве
клиент должен переподключиться (сервер раз в 30 секунд отправляет ping).
Пример события:

```json
{
  "id": 12,
  "type": "like",
  "template": "like_post",
  "params": {"actor": "@someuser"},
  "actor_id": 5,
  "actor_login": "someuser",
  "post_id": 42,
  "message": "{actor} liked your post",
  "created_at": "2026-01-01T12:00:00Z"
}
```

Клиент локализует текст сам по `template` и подставляет `params`:

- `like_post` — лайк поста;
- `like_photos` — лайк фотографий поста;
- `comment_post` — комментарий (`{preview}`);
- `follow_user` — подписка.

REST-дубль: `GET /api/v1/notifications?limit=30&offset=0` (возвращает `notifications` и `unread`),
`POST /api/v1/notifications/{id}/read`, `POST /api/v1/notifications/read-all`.

---

## 8. Проверка после интеграции

- [ ] Клиент запрашивает `/api/v1/legal` и показывает политику и условия
- [ ] Все UTC-времени автоматически отображаются в поясе пользователя
- [ ] Менеджер инстансов: по умолчанию официальный `https://kitteeplus.nikiya.xyz`, можно добавить свой
- [ ] Клиент читает `/config` и учитывает `require_email_verification` / `registration_enabled`.
- [ ] Регистрация, вход, обработка `403 email_not_verified`.
- [ ] Deep link подтверждения email + `doineedtoreverifyemail` / `resend-verification`.
- [ ] Токен сессии хранится в Keychain / Android Keystore.
- [ ] Лента, публикация поста, лайк, комментарий, профиль.
- [ ] Чаты: список, отправка сообщения, расшифрованный текст приходит как обычный.
- [ ] Настройки конфиденциальности читаются и сохраняются через `/api/v1/privacy`.
- [ ] WebSocket подключается и локализует шаблонные уведомления.
- [ ] Создание MCP-токена (`POST /api/v1/mcp/tokens`) и его отзыв.
- [ ] Создание бота (`POST /api/v1/mcp/bots`) и проверка работы с его токеном.
- [ ] Профиль: `kv` / `original_kv_user` / `account_migrated` в `/me` и `/users/{id}/profile` (только в профиле, не в ленте; KV — статус аккаунта, не бейдж).
- [ ] Username вместо ID работает в профиле/постах/подписках/друзьях/чатах; числовые ID по-прежнему работают.
- [ ] Бейджи отображаются у авторов постов/комментариев/сообщений и в списке друзей; KV не показан как бейдж.
- [ ] WebSocket: соединение к `/api/v1/ws` (или `/api/ws`) устанавливается, переживает больше 5 секунд, доставляет уведомления с `actor_badges`; токен можно передать query или `Authorization: Bearer`.
- [ ] Админ-панель: запрос почты, мут/снятие, скрыть/восстановить пост, удаление поста с медиа, корневое удаление аккаунта.
- [ ] Клиент обрабатывает `403 account_muted`, уведомления `post_hidden`/`request_email`.
- [ ] Минимальный возраст 12+; возраст не запрашивается; нет гарантии блокировки младше 12 (включая 11).
- [ ] Контакты только через интерфейс/формы; почта для приёма обращений не поддерживается.
