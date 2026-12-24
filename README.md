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
| `migrations/` | SQL-миграции схемы БД |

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
- `GET /api/feed/public`.

С авторизацией (`Authorization: Bearer <token>`):

- `GET /api/me`, `POST /api/posts`;
- `GET /api/feed`, `POST|DELETE /api/posts/{id}/like`;
- `POST /api/upload`, `POST /api/avatar`, `POST /api/banner`;
- `GET /api/users/{id}/profile`, `GET /api/users/{id}/posts`, `POST|DELETE /api/users/{id}/follow`;
- `GET|POST /api/posts/{id}/comments`, `DELETE /api/comments/{id}`;
- `GET|POST /api/groups`, `POST /api/groups/{id}/join`;
- `GET|POST /api/chats`, `POST /api/chats/request`, `POST /api/chats/group`, `GET|POST /api/chats/{id}/messages`;
- `GET|POST /api/friends`.

## Миграции

SQL-файлы в `migrations/` применяются по порядку номеров (`001` … `007`):

```bash
psql -h 127.0.0.1 -p 8493 -U postgres -d kitteeplusbeta -f migrations/001_users.sql
# и так далее
```

## База данных

Данные старой Kittee Plus (`kitteeplusbeta`) перенесены в БД `kittee`:
неконфликтующие таблицы скопированы как есть, конфликтующие — с суффиксом `_kp`
(`users_kp`, `messages_kp`). Бэкапы до слияния: `/root/db-backups/`.
