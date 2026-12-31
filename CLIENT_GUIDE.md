# Kittee Plus Client Guide

Руководство для разработчиков мобильных клиентов **iOS (Swift)** и **Android (Kotlin)**:
от первого запуска и входа до создания MCP-токена или бота, работы с чатами,
уведомлениями и настройками конфиденциальности.

Это **гайдлайны для создания клиентов**, а не только API-справочник: здесь
правила и рекомендации, как строить и менять клиент, чтобы он был корректным,
совместимым и удобным. API-описания нужны как опора для этих решений.

## Как пользоваться этим гайдом

- Разделы 0–4: менеджер инстансов, вход/сессии, подтверждение почты (6-значный код
  и deep link), минимальный HTTP-клиент, лента/посты, Markdown, чаты, приватность,
  команды клиенту и обращения/апелляции.
- Разделы 5–6: MCP-токены, боты, репорты, KV-флаг, username, бейджи, клиентская модерация.
- Раздел 7: WebSocket-уведомления, доставка, очистка и поведение клиента.
- Раздел 8: чек-лист приёмки интеграции.

Не дублируйте одинаковые вызовы в каждом экране: соберите HTTP-слой, обработку
`401/403/409/429` и WebSocket-события в один модуль, а экранные сценарии
(очистка уведомлений, апелляция, репорт) вызывайте из него.

## Клиентские гайдлайны

1. **Архитектура.** Отделите HTTP/API-слой, авторизацию/сессии, WebSocket/realtime,
   кеш/хранилище и UI/UX. Ошибки и события должны приходить в приложение
   единообразно, а не обрабатываться случайно в каждом экране.
2. **Совместимость.** Клиент должен игнорировать неизвестные поля, иметь fallback
   на новые коды ошибок и не ломаться от аддитивных серверных изменений.
   Существующие контракты не переименовывайте/не меняйте без версионирования.
3. **Сессии и токены.** Токен сессии храните в Keychain/Android Keystore, не в логях
   и не в открытом SharedPreferences/plist. При `401` — одна аккуратная попытка
   обновить/перелогиниться, затем явный экран входа; не повторяйте запрос в цикле.
4. **Ошибки и состояния.** Показывайте причины (`account_banned`, `account_muted`,
   `email_not_verified`, приватность и т.п.) и доступное восстановление.
   Учитывайте loading/empty/error/success/offlline; не блокируйте весь app
   из-за одного запроса. Для оптимистичных обновлений есть откат.
5. **Realtime/уведомления.** WS переподключайте с backoff, дедуплицируйте по `id`,
   храните историю локально. Сервер помечает доставленное WS-уведомление прочитанным;
   REST `GET` этого не делает. Обрабатывайте `notifications_cleared`/
   `notification_deleted`. Очистку уведомлений делайте по явному действию
   пользователя, а не автоматически при каждом запуске; `read-all` — только
   «прочитать», без удаления.
6. **Контент и Markdown.** Предпочитайте серверный `body_html` (он уже очищен),
   но не рендерите сырой HTML из пользовательского контента. Учитывайте
   `markdown`/`markdown_enabled`; шорткоды `@#@...` рендерите как кнопки/
   `client_command`, не исполняйте произвольный код и не открывайте URL автоматически.
   Неподдерживаемая команда — серая кнопка «Не поддерживаемая» для кастомного/
   официального клиента.
7. **Приватность и модерация.** Соблюдайте `who_can_view_posts`, скрытые/приватные
   посты, баны/муты и ограничения чатов; не обходите их на клиенте. Показывайте
   причины блокировки и доступные действия (апелляция/поддержка), когда они
   разрешены.
8. **UX/доступность.** Разумная иерархия, понятные действия, таргеты/контраст/фокус,
   локализация времени и текстов, поддержка крупного шрифта/переподключения.
   Не делайте оптимистичные изменения необратимыми без возможности отката.
9. **Чего не делать.** Не чистить уведомления/историю автоматически, не выполнять
   клиентские команды/ссылки из постов, не обходить бан/мут/приватность, не
   хранить токены в логах, не дублировать одни и те же запросы в каждом экране.
10. **Верификация почты.** Поддерживайте ввод 6-значного кода из письма и deep link
    `kitteeplus://verify`; не требуйте от пользователя копировать ссылку. Показывайте
    срок действия кода, кнопку «Отправить снова» и понятные ошибки (`code_expired`,
    `too_many_attempts`); не логируйте код/токен. Legacy-проверка по `token` должна
    продолжать работать.

## 0.1. Клиенты

- Android: https://github.com/k7Foundation/kittee-plus-android

---

### Совместимость API и серверные изменения

Серверные изменения должны быть **аддитивными**, чтобы не ломать клиентов:

- добавляйте новые поля/эндпоинты/опциональные параметры; клиенты должны игнорировать
  неизвестные поля и иметь fallback на новые коды ошибок;
- не переименовывайте/не удаляйте и не меняйте типы существующих полей без версионирования
  и периода deprecation; канонический префикс — `/api/v1`;
- меняйте существующие сценарии (мут, скрытие поста, удаление аккаунта) только вместе
  с клиентской совместимостью и тестами; новые ошибки/поведение — опциональны;
- фиксируйте версию API в `X-Kitteeplus-Api-Version` и описывайте deprecation в ClientGuide.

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

### 2.3. Подтверждение почты (6-значный код и ссылка)

Письмо содержит два способа подтвердить почту:

1. **Код** — 6 цифр (`123456`). Действует 10 минут, максимум 5 неверных попыток.
   Код удобно вводить в приложении, не открывая письмо.
2. **Ссылка** — веб-ссылка `https://<host>/verify?token=...` (подтверждает по `token`,
   код не нужен) и deep link `kitteeplus://verify?token=...&code=...&email=...`
   для мобильного приложения.

Мобильный клиент должен:

- регистрировать схему `kitteeplus://verify` (custom scheme) и/или universal/app link
  для `https://<host>/verify`; по deep link доставать `token`, `code`, `email` и
  подтверждать код (ниже), а если приложения нет — отдавать пользователя на веб-ссылку;
- не требовать копировать ссылку вручную: код — штатный fallback, когда ОС/почта
  не открывает deep link;
- не логировать код/токен.

Подтверждение по коду (in-app):

`POST /api/v1/verifycode` (алиас `/api/verifycode`)

```json
{"email": "user@example.com", "code": "123456"}
```

Успех `200` — сервер сразу выдаёт сессию, отдельный вход не нужен:

```json
{
  "status": "ok",
  "message": "email verified",
  "token": "session_token_here",
  "expires_at": "2027-01-23T12:00:00Z",
  "user": {"id": 42, "email": "user@example.com", "email_missing": false, "login": "username", "email_verified": true, "avatar_url": null}
}
```

Ошибки:

- `400 invalid_request` — неверный email или код не из 6 цифр;
- `400 invalid_code` — неверный код (для неизвестного email — тот же ответ, аккаунт не раскрывается);
- `400 code_expired` — код истёк/не выпущен, запросите новый;
- `429 too_many_attempts` — 5 неверных попыток, запросите новый код;
- `403 account_banned` — аккаунт в бане.

Если почта уже подтверждена, возвращается `200 {"status":"ok","message":"email already verified"}`
(сессию не выдаёт — войдите обычным входом).

Переотправка/статус:

- `POST /api/v1/resend-verification` с `{"email": "user@example.com"}` — новое письмо
  с новым кодом и ссылками (кулдаун 60 секунд; ответ `200 {"status":"ok"}` и при кулдауне,
  и когда отправлено);
- `GET|POST /api/v1/doineedtoreverifyemail` с `?email=` или телом `{"email": "..."}`
  (либо с `Authorization: Bearer <token>`) — проверка статуса. Ответ строго один из двух:

```json
{"need_verify": true, "verification_requested_at": "2026-12-24T20:00:00Z"}
```

```json
{"need_verify": false}
```

Если `need_verify: true`, сервер сразу отправляет письмо с новым кодом.
В режиме без почты (`require_email_verification: false` / SMTP не настроен) всегда `false`.

Legacy-проверка по ссылке: `GET /api/v1/verify?token=<token>` →
`{"status":"ok","message":"email verified"}` (без сессии; после этого нужен обычный вход).
Код при этом не нужен. Этот путь по-прежнему работает.

Требования к клиенту: поддерживать оба пути (код и deep link), показывать срок действия
кода/кнопку «Отправить снова», обрабатывать `400 code_expired`/`429 too_many_attempts`
и не ломать вход, если письмо не пришло (используйте resend/`doineedtoreverifyemail`;
вход до подтверждения возвращает `403 email_not_verified`). Код отправляется только
на email (SMS нет).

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
- `GET /api/v1/feed?limit=20&offset=0` — лента. Строго хронологическая: новые посты
  сверху, порядок `created_at DESC, id DESC`; лайки, интересы и прошлые просмотры
  не переставляют посты.
- `GET /api/v1/feed/public?limit=20&offset=0` — публичная лента без авторизации, тот же порядок.
- `GET /api/v1/public/users/{username}` — публичный профиль по username без авторизации
  (`id`, `login`, `display_name`, `avatar_url`, `banner_url`, `badges`, `followers`, `following`,
  `posts` — количество публикаций, `posts_list` — до 50 последних публикаций с `id`, `body`,
  `created_at`, `ai_generated`, `likes`, `comments`, `images`, `created_at`),
  `subscribers`/`subscriptions` (те же числа, что `followers`/`following`),
  `is_subscribed` и `is_mutual`. Если передан `Authorization: Bearer`, `is_subscribed`/`is_mutual`
  отражают подписки текущего пользователя; без токена они `false`. Почта не возвращается;
  для закрытого профиля — `403 profile_private`. Страница лендинга: `/u/{username}` (если публикаций
  нет, показывается заглушка с Lottie-анимацией).
- `GET /api/v1/recommendations?limit=20&offset=0` — умная лента; у постов есть `score` и `reasons`.
  Лайки не дают бонуса. Рекомендации учитывают комментарии, интересы, подписку/прежние
  лайки-комментарии автора и историю просмотров: авторов, чьи посты пользователь чаще
  открывал, поднимаются (до 10 просмотров, по 1.5 за просмотр; причина `author_watch`).
  Порядок дополнительно диверсифицируется по авторам.
- `GET /api/v1/users/{id}/profile`, `GET /api/v1/users/{id}/posts`.
  В профиле дополнительно есть `subscribers`/`subscriptions` (те же числа, что
  `followers`/`following`), `is_subscribed` (я подписан) и `is_mutual` (подписаны
  друг на друга; не путать с статусом дружбы — друзья без взаимной подписки
  дадут `is_mutual=false`).
- `POST|DELETE /api/v1/users/{id}/follow`.
- `POST|DELETE /api/v1/users/{id}/subscribe` — подписка/отписка. Это то же отношение,
  что `follow` (данные и лента/рекомендации общие), но при взаимной подписке
  автоматически создаётся/подтверждается дружба. Успех `200`:
  `{"status":"ok","subscribed":true,"mutual":false,"subscribers":N}`.
  `mutual=true` — оба подписаны друг на друга; тогда создаются/подтверждаются
  дружба в обе стороны. Отписка `DELETE` возвращает `subscribed:false` и новый
  `subscribers`; уже существующая дружба при отписке не удаляется.
- `GET /api/v1/users/{id}/subscribers` — кто подписан на пользователя
  (`id`, `login`, `display_name`, `avatar_url`, `badges`, `mutual`).
- `GET /api/v1/users/{id}/subscriptions` — кому этот пользователь подписан.
- `GET /api/v1/subscriptions` — мои подписки.
- Алиасы: `GET /api/v1/users/{id}/followers` = subscribers,
  `GET /api/v1/users/{id}/following` = subscriptions.
- Ошибки: `401` без токена, `404` неизвестный пользователь, `400 bad_request`
  при подписке на себя. Подписка на себя через `/follow` тоже запрещена.
- Списки подчиняются приватности: `who_can_see_subscriptions` для subscriptions/following
  и `who_can_see_subscribers` для subscribers/followers. Запрет — `403` с кодом
  `subscriptions_private` / `subscribers_private`. Владелец всегда видит свои списки;
  `GET /api/v1/subscriptions` — только мои подписки. Счётчики `subscribers`/`subscriptions`
  в профиле не скрываются, скрывается именно список.
- `POST /api/v1/posts` — `{"body": "...", "image_ids": [1,2], "group_id": null, "ai_generated": false}`. Публикации создаются только из мобильного приложения Kittee: запросы из браузера (с заголовками `Origin`/`Referer`) получают `403` с `code: "posts_mobile_only"`.
- `DELETE /api/v1/posts/{id}` — удалить собственную публикацию. Удалить чужой пост нельзя (`403 forbidden`). Вместе с постом удаляются его комментарии, лайки и картинки; открытые жалобы на пост помечаются `actioned`.
- `POST|DELETE /api/v1/posts/{id}/like`.
- `GET|POST /api/v1/posts/{id}/comments`, `DELETE /api/v1/comments/{id}`.
- `POST /api/v1/upload`, `POST /api/v1/avatar`, `POST /api/v1/banner` — загрузка изображений (`multipart/form-data`, поле `file`).
- `GET|POST /api/v1/groups`, `POST /api/v1/groups/{id}/join`.
- `GET|POST /api/v1/friends` — `{"user_id": 42}` отправить заявку, `{"user_id": 42, "accept": true}` принять.

### Markdown в постах

`POST /api/v1/posts` принимает `body` в Markdown (CommonMark + GFM: заголовки,
жирный/курсив, код, списки, цитаты, ссылки, изображения, таблицы, зачёркивание).
Ответ и все ленты/профили включают `body_html` — безопасный HTML после рендера.
Raw HTML из текста не исполняется: goldmark его экранирует, результат дополнительно
прогоняется через bluemonday (удаляются script/style, обработчики событий и опасные
URL-схемы). `body` остаётся исходным Markdown; `body_html` — аддитивное поле,
старые клиенты его игнорируют. Комментарии пока остаются plain text.

Сохраняются GFM-особенности: таблицы, ссылки, изображения, цитаты, списки,
зачёркивание, code-флаги (например, `language-go`) и чекбоксы задач
(`- [x]`/`- [ ]` рендерятся как `<input type="checkbox">`). Raw HTML по-прежнему
не исполняется и очищается.

`body_html` приходит в:

- ответе `POST /api/v1/posts` и `POST /api/v1/admin/posts`;
- `GET /api/v1/feed`, `/api/v1/feed/public`, `/api/v1/recommendations`;
- `GET /api/v1/users/{id}/posts` и публичном профиле (`posts_list`);
- админском списке публикаций.

Клиент может рендерить `body` сам или использовать готовый `body_html`; не
рендерьте оба одновременно. Если используете `body_html`, вставляйте его как HTML
(сервер уже почистил его), а не как текст. Пример:

```text
body: "**Жирный** и `code`"
body_html: "<p><strong>Жирный</strong> и <code>code</code></p>"
```

### Markdown-флаг и кнопка обновления

`POST /api/v1/posts` и `POST /api/v1/admin/posts` принимают опциональный
`markdown` (boolean, по умолчанию `true`). Если `false`, `body` показывается
как plain text: `body_html` содержит тот же текст с переносами строк, но без
разметки. В ответе и в лентах/профилях есть `markdown_enabled`. В админ-панели
есть переключатель Markdown: выключенный не рендерит разметку; если ввести
синтаксис Markdown, он включается автоматически.

Шорткод `@#@Client/Update` можно писать прямо в посте; регистр не важен,
`@#@client/update` тоже работает. В `body_html` он заменяется на кнопку:

```html
<button type="button" class="client-update-button"
  data-client-update-command="Client/Update"
  data-shortcode="@#@client/update"
  data-version="1.2.3" data-url="https://example.com/update">Обновить клиент</button>
```

Исходный шорткод остаётся в `body` и в `data-shortcode`; ответ/ленты/профили/
админка включают `client_command` для первой поддерживаемой команды и
`client_commands` — массив всех найденных команд с полем `supported`
(`command`, `supported`, `version`, `url`, `shortcode`).

Если команда не входит в поддерживаемое рендерингом множество, вместо неё
рендерится серая кнопка с текстом **«Не поддерживаемая»**. Она `disabled`
в веб-версии и не является действием, но содержит `data-shortcode`,
`data-command`, `data-unsupported="true"` и `data-handled-by="custom-or-official"`,
а также `title` с объяснением: её может обработать только кастомный клиент или
официальный, если он поддерживает команду. Список команд, которые рендерер
умеет превращать в кнопки, лежит в `renderableClientCommands`;
`allowedClientCommands` — только для админ-рассылки.

Кнопка/шорткод в посте не рассылает уведомления всем — для рассылки
используйте `POST /api/v1/admin/client-commands`. Клиент по
`client_command`/`client_commands` или `data-shortcode` запускает нужную
акцию; не исполняйте произвольный код и не открывайте URL автоматически.

---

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

Мессенджер некоммерческий: без рекламы, коммерческой монетизации и платного доступа
к переписке. Клиент не должен добавлять рекламу/монетизацию в поток сообщений.

### Чаты: realtime и частые ошибки

- WebSocket `/api/v1/ws` сейчас передаёт только уведомления, а не сообщения чатов.
  Свежие сообщения получай через `GET /api/v1/chats/{id}/messages` (обновление при
  открытии чата/по polling/по действию пользователя), а не жди их в WS.
- Если `POST /api/v1/chats` с `user_id` возвращает `403 chat_request_required`,
  отправь запрос отдельно: `{"type":"request","user_id":<id>}`. Получатель должен
  открыть чат (это принимает запрос); до этого отправитель получает
  `403 chat_request_pending` при попытке написать.
- `403 messages_disabled` — у собеседника приватность `nobody`; `403 friends_only`
  и подобные — ограничения приватности/дружбы. Проверь `GET /api/v1/privacy` и
  статус дружбы.
- Если чат есть, но сообщения не приходят в реальном времени, сначала обнови список
  и сообщения REST; отдельно проверь, что клиент не ждёт chat-событий в WS.

### Настройки конфиденциальности

`GET /api/v1/privacy`

```json
{
  "who_can_message_first": "request",
  "who_can_friend_request": "all",
  "who_can_comment": "all",
  "who_can_view_posts": "all",
  "who_can_see_subscriptions": "all",
  "who_can_see_subscribers": "all",
  "profile_type": "public",
  "options": {
    "who_can_message_first": ["all", "request", "nobody"],
    "who_can_friend_request": ["all", "friends_of_friends", "nobody"],
    "who_can_comment": ["all", "friends", "nobody"],
    "who_can_view_posts": ["all", "friends", "friends_of_friends"],
    "who_can_see_subscriptions": ["all", "friends", "friends_of_friends", "nobody"],
    "who_can_see_subscribers": ["all", "friends", "friends_of_friends", "nobody"],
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
  "who_can_see_subscriptions": "friends",
  "who_can_see_subscribers": "friends_of_friends",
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
| `who_can_see_subscriptions` | `all` | Все |
| | `friends` | Друзья |
| | `friends_of_friends` | Друзья друзей |
| | `nobody` | Никто |
| `who_can_see_subscribers` | `all` | Все |
| | `friends` | Друзья |
| | `friends_of_friends` | Друзья друзей |
| | `nobody` | Никто |
| `profile_type` | `public` | Открытый |
| | `private` | Закрытый |

Поведение:
- `who_can_view_posts` ограничивает видимость постов автора в ленте, публичной ленте,
  рекомендациях и `GET /api/v1/users/{id}/posts` (`403 posts_private`, если доступ закрыт).
  Свои посты автор видит всегда.
- `profile_type: "private"` скрывает профиль и посты от всех, кроме друзей:
  `GET /api/v1/users/{id}/profile` вернёт `403 profile_private`, посты не попадут в ленты
  и рекомендации. Друзья и сам владелец видят профиль как обычно.
- `who_can_see_subscriptions` / `who_can_see_subscribers` ограничивают только списки:
  `GET /api/v1/users/{id}/subscriptions` (и алиас `/following`) или
  `GET /api/v1/users/{id}/subscribers` (и алиас `/followers`) соответственно.
  Друзья/друзья друзей попадают под правила; `nobody` закрывает список от всех,
  кроме владельца. Счётчики в профиле остаются видимыми.

### Команды клиенту и кнопка обновления

Администратор может отправить всем пользователям (кроме ботов, забаненных и
неактивных) системное уведомление-команду. В лендинге это вкладка «Клиенту»
в `/admin`; API: `POST /api/v1/admin/client-commands` (только администратор).

```json
{
  "command": "Client/Update",
  "version": "1.2.3",
  "url": "https://example.com/update",
  "title": "Обновление доступно",
  "text": "Доступна новая версия клиента"
}
```

Ответ `201`:

```json
{
  "status": "ok",
  "id": 123,
  "notified": 1234,
  "command": "Client/Update",
  "version": "1.2.3",
  "url": "https://example.com/update",
  "shortcode": "@#@Client/Update?version=1.2.3&url=https%3A%2F%2Fexample.com%2Fupdate"
}
```

Сервер создаёт уведомления с `type: "client_command"`, `template: "client_update"`,
`params` (`command`, `version`, `url`, `title`, `shortcode`) и `message` = текст.
Если в `text` уже есть шорткод, сервер парсит из него `version`/`url`; если нет —
дописывает `@#@Client/Update` (с параметрами) в конце. Поддерживается только
команда `Client/Update`; неизвестная команда — `400 invalid_client_command`,
URL должен быть `http`/`https`, иначе `400 invalid_url`.

Шорткод можно писать вручную:

```text
#@Client/Update
#@Client/Update?version=1.2.3&url=https%3A%2F%2Fexample.com%2Fupdate
```

Что должен делать клиент:

- обрабатывать WS-событие или уведомление из `GET /api/v1/notifications` с
  `type == "client_command"` и `params.command == "Client/Update"` (либо парсить
  шорткод из `message`);
- показывать кнопку/диалог обновления с `title`/`text`, версией и `url`;
- не обновлять приложение автоматически и не исполнять произвольный код;
- дедуплицировать уведомления по `id` и корректно работать при отсутствии/неполных
  `params`;
- если клиент поддерживает только шорткод, разбирать `@#@Client/Update` и query
  параметры `version`/`url`.

Мобильный клиент должен реализовать эту обработку сам: сервер и админка только
доставляют команду и форматируют шорткод. Уведомления приходят по WebSocket
(онлайн) и сохраняются в истории; при подключении сервер досылает непрочитанные.

### Обращения к администраторам и апелляция на бан

Во время мута или бана можно написать администраторам и (для бана) оспорить его.
Обычные посты/комментарии/чат при этом по-прежнему заблокированы.

- `POST /api/v1/support/contact` — `{"body": "..."}` (1–5000 символов). Создаёт
  обращение типа `contact`. Доступно и забаненным, и заглушённым.
- `POST /api/v1/support/appeal` — `{"body": "..."}`. Создаёт `ban_appeal`, но только
  если аккаунт сейчас забанен; иначе `409 not_banned`.
- `GET /api/v1/support/messages?limit=50&offset=0` — мои обращения: `id`, `kind`,
  `body`, `status`, `admin_reply`, `admin_reply_at`, `resolved_at`, `created_at`.
- Забаненному разрешён `GET /api/v1/me` и его профиль; остальные действие
  (посты/чаты) получают `403 account_banned`. Заглушённый может писать в поддержку,
  но апелляция на бан вернёт `409 not_banned`.

Админ-API:

- `GET /api/v1/admin/support-messages?status=all|open|in_review|resolved|rejected&limit=50&offset=0`
  — список обращений с автором (`login`, `display_name`, `avatar_url`, `is_banned`,
  `is_muted`).
- `POST /api/admin/support-messages/{id}/reply` — `{"body": "..."}`: ставит ответ,
  статус `in_review` и создаёт пользователю уведомление `support_reply`.
- `POST /api/admin/support-messages/{id}/resolve` —
  `{"status": "resolved"|"rejected", "unban": false}`. Для `ban_appeal` можно
  `"unban": true`: снимает бан (`is_banned=false`, `banned_reason=NULL`) и закрывает
  обращение. Для `contact` `unban` недопустим (`400 unban_requires_ban_appeal`).

В лендинге это вкладка «Поддержка» в менеджере аккаунта (написать/апелляция/история
с ответами) и вкладка «Обращения» в админ-панели (ответ, закрыть, снять бан).

---

## 5. Создание MCP-токена из клиента

MCP-токен привязан к аккаунту пользователя и используется в MCP-клиентах/агентах
(например, в конфиге `mcpServers`) как `KITTEEPLUS_TOKEN`.

MCP-сервер `kitteeplus-mcp` можно запускать двумя транспортами: stdio (по умолчанию,
для локальных клиентов) или Streamable HTTP (`./kitteeplus-mcp -http :8080`,
endpoint `/mcp`). Для HTTP/удалённых клиентов (Codex HTTP и т.п.) используйте
HTTP-режим; для локальных — stdio. В HTTP-режиме `KITTEEPLUS_TOKEN` остаётся
токеном Kittee API, а `MCP_BEARER_TOKEN` — опциональный отдельный Bearer для самого
MCP-эндпоинта. MCP-эндпоинт также поддерживает OAuth (DCR и CIMD: `client_id` = URL документа с
метаданными клиента, authorization code + PKCE, форма логина Kittee; включая
`private_key_jwt` client assertion с `jwks_uri`; access token — MCP-токен Kittee),
а `MCP_BEARER_TOKEN` — статический bearer для автоматизации; подробности в README.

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

Репорт создаётся обычным пользователем или ботом; нужен `Authorization: Bearer <token>`.

`POST /api/v1/reports`

```json
{
  "target_type": "post",
  "target_id": 123,
  "reason": "spam",
  "details": "необязательные подробности"
}
```

Поля:

- `target_type` — `post`, `comment`, `user` или `message` (обязательно);
- `target_id` — положительный ID объекта (обязательно, число; для поста/комментария/пользователя/сообщения);
- `reason` — обязательный текст 1–200 символов (можно свободный текст или пресеты, приведённые к тексту);
- `details` — необязательные детали до 2000 символов.

Успех: `201 Created`:

```json
{
  "status": "ok",
  "id": 42,
  "report_status": "open",
  "created_at": "2026-12-25T15:00:00Z"
}
```

Ошибки:

- `401 unauthorized` — нет/невалидный токен;
- `400 bad_request` / `invalid_target` / `invalid_reason` / `invalid_details` — неверный JSON, `target_type`, `target_id`, пустой/слишком длинный `reason` или `details`;
- `500 internal` — внутренняя ошибка сервера.

Клиентское поведение:

- давай пользователю действие репорта из поста, комментария, профиля/пользователя или сообщения;
- требуй `reason` (и, при желании, `details`), покажи подтверждение перед отправкой;
- принимай `201` как успех; покажи, что репорт принят;
- обрабатывай `401` (повторный вход) и `400` (показать причину от сервера), `500` — ошибку отправки;
- используй реальные ID из загруженного контента; сервер не выводит `target_id` за пределы переданного значения;
- сервер не дедуплицирует репорты: если нужно ограничить повторные жалобы, сделай это на клиенте/в своей логике.

`GET /api/v1/reports` — свои репорты; администраторы видят все. В элементах есть
`id`, `reporter_id`, `reporter_login`, `target_type`, `target_id`, `reason`, `details`,
`status`, `created_at`.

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
  `POST|DELETE /api/v1/users/{user}/follow`,
  `POST|DELETE /api/v1/users/{user}/subscribe`,
  `GET /api/v1/users/{user}/subscriptions`, `GET /api/v1/users/{user}/subscribers` —
  в path можно передать и ID, и username.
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

## 6.4. Модерация на клиенте

- Если аккаунт заглушён, попытка создать пост, комментарий или сообщение возвращает
  `403 account_muted` с `reason` и `muted_until`. Показывайте причину/срок и блокируйте
  это действие; вход и чтение ленты/профилей при этом работают.
- Скрытые посты не возвращаются в `/feed`, `/recommendations`, публичном профиле и
  `/users/{id}/posts`; комментарии к ним недоступны. Автор получает уведомление
  `post_hidden` с `post_id`, `params.actor` и `params.reason`.
- Уведомление `request_email` просит добавить/подтвердить email: покажите его и
  направьте пользователя на `POST /api/v1/me/email`.
- Клиенту не нужны админ-эндпоинты — только обрабатывать ошибки и уведомления.

---

## 7. WebSocket-уведомления

Подключение: `wss://<host>/api/v1/ws?token=<session_or_mcp_token>`
(или заголовок `Authorization: Bearer <token>`).

При подключении сервер досылает последние непрочитанные уведомления, затем новые события.
При успешной доставке по WebSocket сервер помечает уведомление прочитанным, поэтому
при переподключении оно не приходит повторно. Клиент всё равно должен дедуплицировать
по `id` и хранить уведомления у себя. REST `GET` не помечает уведомления читаемым —
используйте `POST /api/v1/notifications/{id}/read` или `.../read-all` при открытии
истории, если нужно обновить счётчик.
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
- `follow_user` — подписка;
- `client_command` — системная команда клиенту (например, обновление);
  здесь `params.command`, `params.version`, `params.url`, `params.shortcode` —
  структурные данные, а не шаблон для подстановки.

REST-дубль: `GET /api/v1/notifications?limit=30&offset=0` (возвращает `notifications` и `unread`),
`POST /api/v1/notifications/{id}/read`, `POST /api/v1/notifications/read-all`.

Очистка уведомлений (только свои):

- `DELETE /api/v1/notifications` — удалить все свои уведомления.
- `DELETE /api/v1/notifications?read=true` — удалить только прочитанные,
  непрочитанные оставить.
- `DELETE /api/v1/notifications/{id}` — удалить одно уведомление.

Успех: `200 {"status":"ok","deleted":N,"read_only":false}`. После удаления
сервер отправляет по WebSocket событие `notifications_cleared` (для массовой
очистки) или `notification_deleted` с `id` (для одного), чтобы онлайн-клиент
очистил локальный список и `unread`; если клиент офлайн, при следующем
`GET` списка удалённых уже нет. `read-all` по-прежнему только помечает
уведомления прочитанными, не удаляет их.

### Как клиенту чистить уведомления

- Показывайте явное действие «Очистить уведомления» (экран уведомлений/настроек).
  Не делайте очистку автоматической при каждом запуске, чтобы не терять историю.
- Спросите подтверждение и предложите выбор: «все» или «только прочитанные».
  Полная очистка удаляет историю безвозвратно.
- Вызовите `DELETE /api/v1/notifications` (все) или
  `DELETE /api/v1/notifications?read=true` (только прочитанные).
  После `200` обновите локальный список/`unread` (можно сразу сделать `GET`).
- Если WS онлайн, сервер пришлёт `notifications_cleared` либо
  `notification_deleted` — обработайте событие, удалите элементы/сбросьте `unread`
  и дедуплицируйте по `id`; не ожидайте дублей.
- Если офлайн, не удаляйте локальную копию «на веру»: покажите ошибку/отложите
  действие, при восстановлении повторите или перезапросите список.
- `read-all` используйте, когда нужно только прочитать, но сохранить историю;
  это не замена очистке.
- Требование к клиенту: кнопка/меню «Очистить», обработка `200/401/403/409/500`,
  обновление `unread`, корректная работа при отключении сети и переподключении WS.

---

## 8. Проверка после интеграции

- [ ] Клиент запрашивает `/api/v1/legal` и показывает политику и условия
- [ ] Все UTC-времени автоматически отображаются в поясе пользователя
- [ ] Менеджер инстансов: по умолчанию официальный `https://kitteeplus.nikiya.xyz`, можно добавить свой
- [ ] Клиент читает `/config` и учитывает `require_email_verification` / `registration_enabled`.
- [ ] Регистрация, вход, обработка `403 email_not_verified`.
- [ ] Подтверждение почты: письмо с 6-значным кодом и ссылками; `POST /api/v1/verifycode`
  выдаёт сессию, обрабатывает истечение/5 попыток/429; deep link `kitteeplus://verify`
  открывает приложение, а веб-ссылка работает без приложения.
- [ ] Переотправка/статус: `resend-verification` (кулдаун 60 с) и
  `doineedtoreverifyemail`; legacy `GET /api/v1/verify?token=` по-прежнему работает.
- [ ] Токен сессии хранится в Keychain / Android Keystore.
- [ ] Лента, публикация поста, лайк, комментарий, профиль.
- [ ] Чаты: список, отправка сообщения, расшифрованный текст приходит как обычный.
- [ ] Репорт: доступен из поста/комментария/пользователя/сообщения, отправляет `POST /api/v1/reports`, обрабатывает `201`/`400`/`401`.
- [ ] Лента/рекомендации: лента строго по дате; рекомендации учитывают автора с большим числом просмотров (`author_watch`).
- [ ] Подписки: `POST/DELETE /api/v1/users/{id}/subscribe`, списки subscribers/subscriptions, mutual -> друзья, обработка `200`/`400`/`401`/`404`.
- [ ] Настройки конфиденциальности читаются и сохраняются через `/api/v1/privacy`.
- [ ] Markdown в постах: `body` + `body_html`, флаг `markdown`/`markdown_enabled`, переключатель с авто-включением, raw HTML не исполняется, ленты/профили отдают `body_html`.
- [ ] Шорткод `@#@client/update` в посте рендерится кнопкой (регистр не важен), отдаёт `client_command`; админская команда рассылает уведомления всем.
- [ ] Админ отправляет `Client/Update`; клиент показывает кнопку обновления по WS/REST уведомлению и парсит шорткод.
- [ ] Забаненный/заглушённый пишет в поддержку; апелляция на бан только для баненого; админ отвечает/снимает бан, пользователь видит ответ и статус.
- [ ] Создание MCP-токена (`POST /api/v1/mcp/tokens`) и его отзыв.
- [ ] Создание бота (`POST /api/v1/mcp/bots`) и проверка работы с его токеном.
- [ ] Профиль: `kv` / `original_kv_user` / `account_migrated` в `/me` и `/users/{id}/profile` (только в профиле, не в ленте; KV — статус аккаунта, не бейдж).
- [ ] Username вместо ID работает в профиле/постах/подписках/друзьях/чатах; числовые ID по-прежнему работают.
- [ ] Бейджи отображаются у авторов постов/комментариев/сообщений и в списке друзей; KV не показан как бейдж.
- [ ] WebSocket: соединение к `/api/v1/ws` (или `/api/ws`) устанавливается, переживает больше 5 секунд, доставляет уведомления с `actor_badges`; токен можно передать query или `Authorization: Bearer`.
- [ ] Клиент умеет очищать уведомления (`DELETE /api/v1/notifications`, `?read=true`, `DELETE /api/v1/notifications/{id}`) и обрабатывает `notifications_cleared`/`notification_deleted` по WS.
- [ ] Клиент обрабатывает `403 account_muted`, уведомления `post_hidden`/`request_email`.
