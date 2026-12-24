# Kittee Plus API

Backend для **Kittee Plus** — мобильного приложения (Kittee Plus теперь только для телефона).
Написан на Go, в качестве БД использует PostgreSQL (`pgx/v5`), письма отправляет по SMTP.

## Структура

| Файл | Назначение |
|---|---|
| `main.go` | загрузка `variba.plist`, инициализация пула БД, HTTP-роутинг и сервер |
| `auth.go` | регистрация, вход, сессии, верификация email, `/api/me`, создание постов |
| `feed.go` | лента, лайки, бейджи |
| `community.go` | профили, подписки, комментарии, группы, чаты, друзья |
| `upload.go` | загрузка картинок (аватар, баннер, посты) и превью |
| `interests.go` | корректировка интересов пользователя по ключевым словам |
| `mail.go` | отправка писем через SMTP |
| `db.go` | пул подключений PostgreSQL |
| `schema.sql` | базовый SQL для создания схемы БД нового инстанса |

Фронтенд в репозиторий не входит: `frontend/` — старая заглушка, она в `.gitignore`.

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

## API

Публичные:

- `GET /health` — проверка сервера и БД;
- `GET /config`, `GET /api/config` — публичная конфигурация;
- `POST /api/register`, `POST /api/login`, `POST /api/verify`, `POST /api/resend-verification`;
- `GET|POST /api/doineedtoreverifyemail` — нужно ли аккаунту подтверждение почты:
  `{"need_verify": true, "verification_requested_at": "..."}` или `{"need_verify": false}`.
  При `need_verify: true` письмо отправляется сразу же; в режиме без почты всегда `false`.
  Email передаётся в query (`?email=`) или JSON-теле (`{"email": "..."}`),
  либо подставляется из Bearer-сессии;
- `GET /api/feed/public`.

С авторизацией (`Authorization: Bearer <token>`):

- `GET /api/me`, `POST /api/posts`;
- `GET /api/feed`, `POST|DELETE /api/posts/{id}/like`;
- `POST /api/upload`, `POST /api/avatar`, `POST /api/banner`;
- `GET /api/users/{id}/profile`, `GET /api/users/{id}/posts`, `POST|DELETE /api/users/{id}/follow`;
- `GET|POST /api/posts/{id}/comments`, `DELETE /api/comments/{id}`;
- `GET|POST /api/groups`, `POST /api/groups/{id}/join`;
- `GET /api/chats`, `POST /api/chats`, `POST /api/chats/request`, `POST /api/chats/group`, `GET /api/chats/{id}/messages`, `POST /api/chats/{id}/messages`;
- `GET /api/friends`, `POST /api/friends`;
- `GET /api/recommendations?limit=&offset=` — умные рекомендации постов (интересы, подписки, вовлечённость, свежесть, просмотры, разнообразие авторов); в ответе у постов есть `score` и `reasons`;
- `GET /api/notifications?limit=&offset=` — уведомления и счётчик `unread`;
- `POST /api/notifications/{id}/read`, `POST /api/notifications/read-all`;
- `GET /api/ws?token=<session_token>` — WebSocket-уведомления в реальном времени.

## WebSocket-уведомления

Подключение: `ws://<host>/api/ws?token=<session_token>` (или заголовок `Authorization: Bearer <token>`).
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

В `cmd/kitteeplus-mcp` есть MCP-сервер (stdio, JSON-RPC 2.0), который отдаёт API Kittee Plus как инструменты для LLM/агентов: конфиг, лента, рекомендации, посты, лайки, комментарии, профили, группы, чаты, друзья, уведомления, верификация почты.
Посты, созданные через MCP (`create_post`), автоматически получают метку `ai_generated: true`
(в лентах и рекомендациях у поста есть поле `ai_generated`).

```bash
go build -o kitteeplus-mcp ./cmd/kitteeplus-mcp
```

Переменные окружения:

- `KITTEEPLUS_API_URL` — базовый URL API (по умолчанию `http://127.0.0.1:8494`);
- `KITTEEPLUS_TOKEN` — Bearer-токен сессии для приватных методов.

Пример конфигурации MCP-клиента:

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

## Инициализация БД

Для нового инстанса схема создаётся одним файлом `schema.sql`:

```bash
createdb kitteeplus
psql -d kitteeplus -f schema.sql
```
