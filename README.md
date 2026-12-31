# Kittee Plus API

Backend для **Kittee Plus** — мобильного приложения (Kittee Plus теперь только для телефона).
Написан на Go, в качестве БД использует PostgreSQL (`pgx/v5`), письма отправляет по SMTP.

Гайд по написанию клиента (iOS/Android) — от входа до создания MCP-токена или бота: [`CLIENT_GUIDE.md`](CLIENT_GUIDE.md).

Гайд по развёртыванию своего инстанса — от PostgreSQL и `variba.plist` до nginx и systemd: [`HOWTOMAKEINSTANCE.md`](HOWTOMAKEINSTANCE.md).

## Структура

| Файл | Назначение |
|---|---|
| `main.go` | загрузка `variba.plist`, инициализация пула БД, HTTP-роутинг и сервер |
| `auth.go` | регистрация, вход, сессии, верификация email, `/api/v1/me`, создание постов |
| `feed.go` | лента, лайки, бейджи |
| `community.go` | профили, подписки, комментарии, группы, чаты, друзья |
| `upload.go` | загрузка картинок (аватар, баннер, посты) и превью |
| `interests.go` | корректировка интересов пользователя по ключевым словам |
| `mail.go` | отправка писем через SMTP |
| `db.go` | пул подключений PostgreSQL |
| `bots.go` | MCP/бот-токены, создание ботов, репорты |
| `crypto.go` | серверное шифрование сообщений чатов (AES-256-GCM) |
| `privacy.go` | настройки конфиденциальности и проверки доступа |
| `notifications.go` | шаблонные уведомления и WebSocket |
| `recommendations.go` | умные рекомендации постов |
| `schema.sql` | базовый SQL для создания схемы БД нового инстанса |

Старое веб-приложение `/app/` и его исходники `frontend/` удалены как устаревшие; веб-интерфейс — лендинг в `landing/` и админ-панель `/admin`.

## Конфигурация

Все настройки лежат в `variba.plist` (XML plist, в `.gitignore`, в репозиторий не попадает).
Шаблоны:

- `variba.example.plist` — базовый вариант (Brevo SMTP, верификация email включена);
- `variba.example.custom-smtp.plist` — свой SMTP-сервер;
- `variba.example.no-email.plist` — режим без почты (письма не отправляются, подтверждение email отключено).

Скопируй подходящий пример в `variba.plist` и заполни значения.

Ключи конфига:

| Ключ | Описание |
|---|---|
| `InstanceName` | отображаемое имя инстанса (отдаётся в `/config`) |
| `DBHost`, `DBPort`, `DBUser`, `DBPassword`, `DBName`, `DBSSLMode` | подключение к PostgreSQL |
| `Port` | порт HTTP-сервера (по умолчанию `8494`) |
| `AppBaseURL`, `VerifyURL` | базовый URL и ссылка для подтверждения email |
| `PBKDF2Iterations` | число итераций PBKDF2 для паролей (по умолчанию `60000`) |
| `SMTPHost`, `SMTPPort`, `SMTPUser`, `SMTPPass`, `SMTPFromName`, `SMTPFromEmail` | настройки SMTP (поддерживаются порты 587/STARTTLS и 465/SSL) |
| `RegistrationEnabled` | разрешена ли регистрация |
| `RequireEmailVerification` | требовать ли подтверждение email для входа |
| `RegistrationDisabledReason` | причина, отдаваемая при выключенной регистрации |
| `ChatEncryptionKey` | base64 32-байтовый ключ AES-256-GCM для шифрования сообщений чатов (обязателен; `openssl rand -base64 32`) |

## Сборка и запуск

```bash
go build -o kitteeplusapi .
./kitteeplusapi
```

Сервер должен запускаться из директории, где лежит `variba.plist`. Слушает `:${Port}` (по умолчанию `:8494`).

Проверка:

```bash
curl http://127.0.0.1:8494/health
curl http://127.0.0.1:8494/config
```

## API V1

**Объявлен Kittee Plus API V1.**

- Канонический префикс: `/api/v1/...` (например `GET /api/v1/feed`, `POST /api/v1/posts`).
- Старый префикс `/api/...` работает как совместимый алиас для V1.
- Версия дублируется в каждом ответе заголовком `X-KitteePlus-API-Version: v1`,
  а также в `/config` (`api_version`, `api_base`) и в `GET /api/v1`.
- WebSocket: `GET /api/v1/ws?token=<session_token>` (алиас `/api/ws`).
- MCP-сервер ходит в `/api/v1`.

Публичные:

- `GET /health` — проверка сервера и БД;
- `GET /api/v1` — информация о версии API;
- `GET /config`, `GET /api/v1/config` — публичная конфигурация;
- `POST /api/v1/register`, `POST /api/v1/login`, `GET /api/v1/verify?token=<token>`, `POST /api/v1/resend-verification`;
- `GET|POST /api/v1/doineedtoreverifyemail` — нужно ли аккаунту подтверждение почты:
  `{"need_verify": true, "verification_requested_at": "..."}` или `{"need_verify": false}`.
  При `need_verify: true` письмо отправляется сразу же; в режиме без почты всегда `false`.
  Email передаётся в query (`?email=`) или JSON-теле (`{"email": "..."}`),
  либо подставляется из Bearer-сессии;
- `POST /api/v1/verifycode` (`{"email":"user@example.com","code":"123456"}`) —
  подтверждение по 6-значному коду из письма (код действует 10 минут, максимум 5
  неверных попыток); на успех возвращает сессию (`token`, `expires_at`, `user`).
  Ошибки: `invalid_code`, `code_expired`, `too_many_attempts` (429), `account_banned`
  (403). Письмо содержит также deep link `kitteeplus://verify?token=...&code=...&email=...`;
  legacy `GET /api/v1/verify?token=...` по-прежнему работает без сессии;
- `GET /api/v1/feed/public`;
- `GET /api/v1/public/users/{username}` — публичный профиль по username (без авторизации, только для открытого профиля; закрытый вернёт `403 profile_private`). Почта не отдаётся; в `posts_list` возвращаются публикации пользователя (до 50 последних) с картинками, лайками и комментариями;
- `GET /api/v1/legal` — список документов (политика конфиденциальности и условия использования) со ссылками;
- `GET /api/v1/legal/privacy`, `GET /api/v1/legal/terms` — документ в JSON (`content` — Markdown);
  с `?format=markdown` возвращается чистый Markdown (`text/markdown`).

В ответах `POST /api/v1/login` (в `user`) и `GET /api/v1/me` есть `email_missing` —
`true`, если на аккаунте нет почты. Клиент должен автоматически попросить указать почту
и отправить её через `POST /api/v1/me/email`. Аккаунты без почты могут войти, даже если
включено подтверждение почты. `GET /api/v1/me` также возвращает `is_admin` — есть ли
у аккаунта доступ к админ-панели.

С авторизацией (`Authorization: Bearer <token>`):

- `GET /api/v1/me`, `PATCH /api/v1/me` (`{"display_name": "..."}`), `POST /api/v1/me/email` (`{"email": "..."}` — добавить/сменить почту и отправить письмо для подтверждения), `POST /api/v1/me/password` (`{"current_password": "...", "new_password": "..."}`);
- `POST /api/v1/posts` — только из мобильного приложения: браузерные запросы с `Origin`/`Referer` получают `403 posts_mobile_only`;
- `DELETE /api/v1/posts/{id}` — удалить свою публикацию (чужую нельзя, `403 forbidden`); комментарии, лайки и картинки удаляются вместе с постом, открытые жалобы на него закрываются;
- `GET /api/v1/feed`, `POST|DELETE /api/v1/posts/{id}/like`;
- `POST /api/v1/upload`, `POST /api/v1/avatar`, `POST /api/v1/banner`;
- `GET /api/v1/users/{id}/profile`, `GET /api/v1/users/{id}/posts`, `POST|DELETE /api/v1/users/{id}/follow`;
- `GET|POST /api/v1/posts/{id}/comments`, `DELETE /api/v1/comments/{id}`;
- `GET|POST /api/v1/groups`, `POST /api/v1/groups/{id}/join`;
- `GET /api/v1/chats`, `POST /api/v1/chats`, `POST /api/v1/chats/request`, `POST /api/v1/chats/group`, `GET /api/v1/chats/{id}/messages`, `POST /api/v1/chats/{id}/messages`;
- `GET /api/v1/friends`, `POST /api/v1/friends`;
- `GET /api/v1/recommendations?limit=&offset=` — умные рекомендации постов (интересы, подписки, вовлечённость, свежесть, просмотры, разнообразие авторов); в ответе у постов есть `score` и `reasons`;
- `GET /api/v1/privacy`, `PUT|PATCH /api/v1/privacy` — настройки конфиденциальности:
  - `who_can_message_first`: `all` (Все), `request` (Запрос, по умолчанию), `nobody` (Никто);
  - `who_can_friend_request`: `all` (Все, по умолчанию), `friends_of_friends` (Друзья друзей), `nobody` (Никто);
  - `who_can_comment`: `all` (Все, по умолчанию), `friends` (Друзья), `nobody` (Никто);
- `GET /api/v1/mcp/tokens`, `POST /api/v1/mcp/tokens` — список и создание MCP-токенов (сам токен показывается один раз при создании);
- `DELETE /api/v1/mcp/tokens/{id}` — отозвать токен;
- `GET /api/v1/mcp/bots`, `POST /api/v1/mcp/bots` — список и создание бота (`{"username":"@mybot","kind":"mcp"|"regular"}`, возвращает токен бота);
- `POST /api/v1/reports`, `GET /api/v1/reports` — репорт на `post`/`comment`/`user`/`message` (доступно пользователям и ботам; админы видят все репорты, остальные — свои);
- `GET /api/v1/notifications?limit=&offset=` — уведомления и счётчик `unread`;
- `POST /api/v1/notifications/{id}/read`, `POST /api/v1/notifications/read-all`;
- `GET /api/v1/ws?token=<session_token>` — WebSocket-уведомления в реальном времени.

Админ-панель (только `advcusers.is_admin`; остальным — `403 forbidden_admin`):

- `GET /api/v1/admin/overview` — сводка: пользователи, активные, боты, админы, блокировки, публикации, комментарии, жалобы, активные MCP-токены;
- `GET /api/v1/admin/users?q=&filter=&limit=&offset=` — поиск и список пользователей; `filter`: `admins`, `moderators`, `banned`, `bots`;
- `PATCH /api/v1/admin/users/{id}` — роли, галочки и блокировка: `is_admin`, `is_moder`, `verifica`, `maxed_verifica`, `kittee_account`, `is_banned`, `banned_reason`. Снять админа с себя или заблокировать себя нельзя;
- `GET /api/v1/admin/posts?q=&limit=&offset=` — все публикации (включая закрытые профили);
- `POST /api/v1/admin/posts` — опубликовать пост из админ-панели: `{"body": "...", "image_ids": [1,2]}` (сначала загрузите картинки через `POST /api/v1/upload`, до 4 штук; браузерное ограничение `posts_mobile_only` на админов не распространяется);
- `DELETE /api/v1/admin/posts/{id}`, `DELETE /api/v1/admin/comments/{id}` — удалить публикацию или комментарий; открытые жалобы на цель помечаются `actioned`;
- `GET /api/v1/admin/reports?status=&limit=&offset=`, `PATCH /api/v1/admin/reports/{id}` (`{"status":"open|reviewed|dismissed|actioned"}`) — разбор жалоб.

Веб-панель: `/admin` на лендинге. Кнопка «Админ-панель» появляется в менеджере аккаунта
только у администратора. Во вкладке «Новый пост» можно опубликовать запись с картинками
(до 4 штук).

## Шифрование чатов

Сообщения чатов хранятся в БД зашифрованными на сервере: AES-256-GCM (средний уровень,
ключ из `ChatEncryptionKey`). Формат: `enc:v1:<base64(nonce+ciphertext)>`; старые открытые
сообщения продолжают читаться. Расшифровка прозрачна для API.

## Настройки конфиденциальности

Хранятся в `privacy_settings` (значение по умолчанию — если строки нет).
API: `GET /api/v1/privacy` возвращает текущие значения и `options` со списком допустимых,
`PUT|PATCH /api/v1/privacy` обновляет переданные поля.

- **Кто может мне написать первым** (`who_can_message_first`): `all`, `request`, `nobody`.
  Друзья всегда могут написать; боты могут открывать чаты свободно.
  При `request` не-друг получает `403 chat_request_required` (нужно `POST /api/v1/chats` с `type: "request"`).
- **Кто может добавить в друзья первым** (`who_can_friend_request`): `all`, `friends_of_friends`, `nobody`.
- **Кто может комментировать** (`who_can_comment`): `all`, `friends`, `nobody`.
- **Кто видит мои посты** (`who_can_view_posts`): `all` (Все), `friends` (Друзья),
  `friends_of_friends` (Друзья друзей). Ограничение применяется в ленте, публичной ленте,
  рекомендациях и `GET /api/v1/users/{id}/posts`; свои посты автор видит всегда.
- **Тип профиля** (`profile_type`): `public` (Открытый) или `private` (Закрытый — профиль
  и посты видны только друзьям). Для закрытого профиля `GET /api/v1/users/{id}/profile`
  возвращает `403 profile_private`, а посты скрываются из лент/рекомендаций и отдают
  `403 posts_private` в `/users/{id}/posts`.

## Флаг KV (официальный инстанс)

Флаг `kv` в `users` — это статус аккаунта (пользователь мигрирован из Kittee Videos),
а не бейдж: аккаунт прошёл миграции.
Это свойство **инстанса**, а не клиента: колонка есть в официальной БД (`kittee`) и
добавляется миграцией `migrations/012_kv_flag.sql`; в базовой `schema.sql` для
неофициальных инстансов её нет. Сервер определяет наличие колонки при старте:

- `GET /config` → `official_instance` и `kv_supported` (`true|false`);
- при `kv = true` поля `kv`, `original_kv_user`, `account_migrated` выставляются
  **только в профилях**: `GET /api/v1/me` и `GET /api/v1/users/{id}/profile`;
- публичный профиль `GET /api/v1/public/users/{username}` отдаёт `migrated_from_kv = true`,
  если `kv = true` и `created_at` раньше 1 августа 2026; в публичном профиле рядом с датой
  регистрации показывается «Аккаунт был мигрирован из Kittee Videos»;
- в ленте, рекомендациях и ответе логина этих полей нет — в ленте метку
  «пользователь Kittee Videos» показывать не нужно.

## MCP-токены и боты

- **MCP-токен** — Bearer-токен (`kpm_...`), создаётся через `POST /api/v1/mcp/tokens`; работает как обычная авторизация (`Authorization: Bearer <token>`) для API и `/api/v1/ws`. В БД хранится только SHA-256.
- **MCP-бот** — отдельный вид пользователя (`is_bot=true`, `bot_kind="mcp"`): без email и пароля, только `@username` и токен. Создаётся через `POST /api/v1/mcp/bots`; возвращает токен один раз. Бот может постить, комментировать, лайкать, репортить, пользоваться чатами (в том числе открывать личные чаты без дружбы).
- **Обычный бот** — то же самое с `kind: "regular"` (`bot_kind="regular"`).
- Вход по логину/паролю для ботов отключён; авторизация только по токену. Токен можно отозвать через `DELETE /api/v1/mcp/tokens/{id}`.

## WebSocket-уведомления

Подключение: `ws://<host>/api/v1/ws?token=<session_token>` (алиас `/api/ws`) (или заголовок `Authorization: Bearer <token>`).
При подключении приходят последние непрочитанные уведомления, затем новые события в реальном времени:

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

Уведомления шаблонные: `type` — категория (`like`, `comment`, `follow`),
`template` — ключ шаблона (`like_post`, `like_photos`, `comment_post`, `follow_user`),
`params` — значения плейсхолдеров (`actor`, `preview`), `message` — шаблонный текст
с плейсхолдерами. Клиент сам локализует текст под свой язык, подставляя `params`.
Уведомления также сохраняются в таблице `notifications` и доступны через REST.

## MCP-сервер для нейросетей

В `cmd/kitteeplus-mcp` есть MCP-сервер (JSON-RPC 2.0), который отдаёт API Kittee Plus как инструменты для LLM/агентов: конфиг, лента, рекомендации, посты, лайки, комментарии, профили, группы, чаты, друзья, уведомления, верификация почты, создание MCP-токенов/ботов и репорты. По умолчанию он работает по **stdio** (для локальных клиентов), но умеет и **Streamable HTTP** (`-http ADDR`, endpoint `/mcp`).
Посты, созданные через MCP (`create_post`), автоматически получают метку `ai_generated: true`
(в лентах и рекомендациях у поста есть поле `ai_generated`).

**Админ-панель в MCP:** если токен принадлежит аккаунту с `is_admin`, сервер дополнительно
отдаёт `admin_*` инструменты: обзор, список/обновление пользователей (роли, бан, муть,
верификация), модерация публикаций (скрыть/восстановить/удалить), жалобы и их статусы,
удаление комментариев, обращения поддержки (ответ/закрыть/снять бан), создание поста от
имени администратора, предпросмотр и рассылка `Client/Update`. Не-админ не видит эти
инструменты, а каждый вызов дополнительно перепроверяет права; сам API также требует admin.

```bash
go build -o kitteeplus-mcp ./cmd/kitteeplus-mcp
```

Переменные окружения:

- `KITTEEPLUS_API_URL` — базовый URL API (по умолчанию `http://127.0.0.1:8494`);
- `KITTEEPLUS_TOKEN` — токен Kittee API (MCP-токен `kpm_...` или сессионный) для приватных методов;
- `MCP_BEARER_TOKEN` — опциональный отдельный Bearer-токен для самого MCP-эндпоинта (только HTTP).
  Если не задан, эндпоинт не требует transport-аутентификации — не выставляйте его публично
  без другой защиты/туннеля.

### stdio (по умолчанию)

Процесс запускает клиент, обмен идёт через stdin/stdout. Пример конфигурации MCP-клиента:

```json
{
  "mcpServers": {
    "kitteeplus": {
      "command": "/path/to/kitteeplus-mcp",
      "env": {
        "KITTEEPLUS_API_URL": "http://127.0.0.1:8494",
        "KITTEEPLUS_TOKEN": "<session_token>"
      }
    }
  }
}
```

### Streamable HTTP

Запуск:

```bash
KITTEEPLUS_API_URL=https://kitteeplus.nikiya.xyz \
KITTEEPLUS_TOKEN='kpm_...' \
MCP_BEARER_TOKEN='<mcp-bearer>' \
./kitteeplus-mcp -http :8080
```

Клиент подключается к `http://127.0.0.1:8080/mcp` (или к вашему домену). Транспорт: POST
JSON-RPC 2.0 с JSON-ответами; `initialize` возвращает `Mcp-Session-Id`, его нужно повторять
в заголовке `Mcp-Session-Id`; `DELETE /mcp` завершает сессию. `GET`/SSE не поддерживается
(405), батчи JSON-RPC не поддерживаются. Для публичного использования поставьте за reverse
proxy с TLS (Caddy/nginx). OAuth встроен в тот же `/mcp` (см. ниже), поэтому ChatGPT может
использовать его; статический `MCP_BEARER_TOKEN` удобен для автоматизации/Codex. Codex умеет
HTTP с bearer:

```toml
[mcp_servers.kitteeplus]
url = "https://your-host/mcp"
bearer_token_env_var = "KITTEEPLUS_MCP_BEARER"
```

где `KITTEEPLUS_MCP_BEARER` в окружении Codex совпадает с `MCP_BEARER_TOKEN` сервера;
`KITTEEPLUS_TOKEN` и `MCP_BEARER_TOKEN` задаются на сервере MCP.

### OAuth

`/mcp` также выступает OAuth authorization server (authorization code + PKCE; DCR и CIMD):

- `GET /.well-known/oauth-protected-resource` — metadata ресурса;
- `GET /.well-known/oauth-authorization-server` — metadata сервера авторизации
  (включает `client_id_metadata_document_supported: true`);
- `POST /register` — Dynamic Client Registration (public-клиент, PKCE S256 обязателен);
- `GET|POST /authorize` — форма логина Kittee (login/email + password), после успеха 302 с `code`;
- `POST /token` — обмен code (PKCE) и refresh_token.

CIMD: `client_id` — HTTPS URL JSON-документа с метаданными клиента (в документе
`client_id` должен совпадать с URL, нужны `client_name` и `redirect_uris`;
допустимы https/loopback/custom-app redirect URI и `token_endpoint_auth_method: none`
или `private_key_jwt` с `jwks_uri`). Сервер загружает документ (без редиректов, с
ограничением размера/SSRF, кеш ~5 минут) и валидирует его перед показом формы логина.
Для локальных тестов http-loopback можно разрешить переменной
`MCP_CIMD_ALLOW_LOOPBACK_HTTP=1` (в продакшене не нужна).

`private_key_jwt`: клиент подписывает JWT client assertion (`iss`/`sub` = `client_id`,
`aud` = endpoint токена, короткий `exp`) своим ключом; сервер берёт `jwks_uri` из
документа, проверяет подпись (RS256/PS256/ES256/ES384/ES512) и claims. Кеш JWKS ~5 минут,
при неизвестном `kid` — один повторный запрос. Это нужен ChatGPT: его CIMD-документ
объявляет `private_key_jwt`.

Если CIMD-документ разрешает `none`, а клиент не присылает assertion (например,
OpenAI connector присылает только `client_id`/`code`/`code_verifier`), сервер принимает
`none`. Для клиентов без `none` в `token_endpoint_auth_methods_supported` assertion
обязателен; иначе — `invalid_client`.

Access token — это MCP-токен Kittee (`kpm_...`), выданный вошедшему пользователю; MCP-эндпоинт
проверяет его через `/api/v1/me` и использует для API. ChatGPT/Codex находят метаданные и
запускают поток; в форме нужен аккаунт Kittee. `MCP_BEARER_TOKEN` — статический bearer для
автоматизации (мапится на `KITTEEPLUS_TOKEN`, бот-токен).
Ограничения: endpoint revocation не реализован; SSE/GET (405) и JSON-RPC батчи не
поддерживаются; access token — длительный Kittee MCP-токен, refresh выдаёт новый refresh
token с тем же access token.

Windows: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o kitteeplus-mcp.exe ./cmd/kitteeplus-mcp`
(или сборка на Windows), затем `.\kitteeplus-mcp.exe -http :8080` для localhost или
`-http 0.0.0.0:8080` для сети; для публичного ChatGPT-плагина используй OAuth (или статический
bearer для автоматизации).

## Инициализация БД

Для нового инстанса схема создаётся одним файлом `schema.sql`:

```bash
createdb kitteeplus
psql -d kitteeplus -f schema.sql
```

## Лицензия

Проект распространяется под **GNU Affero General Public License v3.0 (AGPL-3.0)** — полный текст в файле [`LICENSE`](LICENSE).

- Любой форк, изменённая версия и сетевой сервис на основе этого кода обязаны оставаться открытыми под AGPL-3.0: исходники должны быть доступны всем пользователям, включая пользователей сети.
- Авторы (правообладатели) сохраняют авторские права и могут в любой момент прекратить публикацию исходников новых версий, сменить лицензию для будущих версий или выпустить их под закрытой/коммерческой лицензией.
- Уже выпущенные под AGPL-3.0 версии остаются открытыми для тех, кто их получил; закрыть исходники уже выданных копий и форков нельзя.

## Документы

- [Шаблон политики конфиденциальности](privacy.example.md) — пример (рыба).
- [Шаблон условий использования](terms.example.md) — пример (рыба).
- [Шаблоны issue](.github/ISSUE_TEMPLATE/) — сообщение об ошибке, предложение функции и вопрос.

Файлы `privacy.md` и `terms.md` — это документы конкретного инстанса Kittee Plus;
они добавлены в `.gitignore` и не хранятся в репозитории. Если файлов нет,
API отдаёт содержимое `*.example.md` как заглушку.

API отдаёт актуальные документы по `GET /api/v1/legal`, `GET /api/v1/legal/privacy` и `GET /api/v1/legal/terms`;
текст читается из локальных `privacy.md` / `terms.md` при каждом запросе, без пересборки.
