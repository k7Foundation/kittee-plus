# Как поднять свой инстанс Kittee Plus

Пошаговый гайд по развёртыванию backend API Kittee Plus на своём сервере.
Подходит и для приватного/тестового инстанса, и для публичного сервера.

## 1. Что понадобится

- Linux-сервер (пример ниже — Debian/Ubuntu) с root/sudo;
- домен или поддомен, направленный на IP сервера (A/AAAA или CNAME);
- PostgreSQL 18 (на официальном инстансе Kittee Plus используется PostgreSQL 18; более старые версии не гарантируются);
- Go — версия не ниже указанной в `go.mod` (сейчас `1.27.4`);
- `nginx` (или другой reverse proxy) и TLS-сертификат (например, Let's Encrypt);
- ImageMagick с командой `magick` — для загрузки аватаров, баннеров и картинок постов;
- SMTP-доступ, если нужна отправка писем и подтверждение email;
- `git`, `curl`.

Установка пакетов на Debian/Ubuntu:

```bash
apt update
apt install -y git curl postgresql nginx imagemagick ca-certificates
```

## 2. Клонируем репозиторий и собираем backend

Рекомендуемое расположение — `/root/kitteeplus` (оттуда сервис будет читать `variba.plist`):

```bash
git clone https://github.com/k7Foundation/kittee-plus.git /root/kitteeplus
cd /root/kitteeplus
go build -o /usr/local/bin/kitteeplusapi .
```

Проверьте, что `go build` прошёл без ошибок. На сервере не обязательно хранить исходники,
но `variba.plist`, `privacy.md` и `terms.md` должны лежать в рабочей директории сервиса.

## 3. Создаём базу данных PostgreSQL

Пример для локального PostgreSQL (порт в примере — стандартный `5432`; можно использовать свой):

```bash
sudo -u postgres psql <<'SQL'
CREATE ROLE kitteeplus WITH LOGIN PASSWORD 'CHANGE_ME_DB_PASSWORD';
CREATE DATABASE kitteeplus OWNER kitteeplus;
SQL
```

Применяем схему к новой базе:

```bash
PGPASSWORD='CHANGE_ME_DB_PASSWORD' psql -h 127.0.0.1 -U kitteeplus -d kitteeplus -v ON_ERROR_STOP=1 -f schema.sql
```

`schema.sql` создаёт базовую схему нового инстанса. В ней **нет** колонки `kv` — этот флаг
относится только к официальному инстансу Kittee Plus.

Если вы переносите существующую базу или обновляете старый инстанс, применяйте
инкрементальные миграции из `migrations/` по порядку:

```bash
for f in migrations/*.sql; do
  psql -h 127.0.0.1 -U kitteeplus -d kitteeplus -v ON_ERROR_STOP=1 -f "$f"
done
```

Перед миграциями на рабочих данных всегда делайте резервную копию:

```bash
pg_dump -Fc -d kitteeplus -f /root/kitteeplus-backup-$(date +%F).dump
```

## 4. Настраиваем `variba.plist`

Файл `variba.plist` содержит секреты и в Git не попадает (он в `.gitignore`).
Скопируйте подходящий шаблон:

```bash
cp variba.example.plist variba.plist
# или, если почта не нужна:
# cp variba.example.no-email.plist variba.plist
chmod 600 variba.plist
```

Заполните значения:

| Ключ | Что указать |
|---|---|
| `InstanceName` | название вашего инстанса |
| `DBHost`, `DBPort`, `DBUser`, `DBPassword`, `DBName`, `DBSSLMode` | параметры вашей PostgreSQL |
| `Port` | порт API, по умолчанию `8494` |
| `AppBaseURL` | публичный URL инстанса, например `https://plus.example.com` |
| `VerifyURL` | ссылка подтверждения email, например `https://plus.example.com/verify` |
| `RegistrationEnabled` | включена ли регистрация |
| `RequireEmailVerification` | требовать ли подтверждение email |
| `RegistrationDisabledReason` | причина, если регистрация выключена |
| `SMTPHost`, `SMTPPort`, `SMTPUser`, `SMTPPass`, `SMTPFromName`, `SMTPFromEmail` | SMTP для писем (порты 587/STARTTLS и 465/SSL) |
| `ChatEncryptionKey` | **обязательный** base64-ключ 32 байта для AES-256-GCM чатов |

Сгенерируйте ключ шифрования чатов:

```bash
openssl rand -base64 32
```

Вставьте результат в `ChatEncryptionKey`. **Сохраните ключ в надёжном месте**: без него
зашифрованные сообщения чатов восстановить нельзя.

Если SMTP не настроен, используйте `variba.example.no-email.plist` и установите
`RequireEmailVerification` в `false` — иначе пользователи не смогут войти после регистрации.

## 5. Статические файлы, загрузки и локальные документы

Backend сохраняет загрузки в `/var/www/kitteeplus/uploads`, поэтому создайте каталоги:

```bash
mkdir -p /var/www/kitteeplus/uploads/{avatars,banners,thumbs}
chown -R www-data:www-data /var/www/kitteeplus/uploads
```

Каталог `/var/www/kitteeplus/assets` нужен для статических файлов сайта/приложения:
логотипы, favicon, стандартные аватарка и баннер (`noavatar.png`, `standartbanner.png`).
Скопируйте их из репозитория или своей сборки, например:

```bash
mkdir -p /var/www/kitteeplus/assets
cp pic/noavatar.png pic/standartbanner.png /var/www/kitteeplus/assets/
```

Документы инстанса `privacy.md` и `terms.md` лежат рядом с `variba.plist` и не коммитятся
в Git (они в `.gitignore`). API читает их при каждом запросе:

- `GET /api/v1/legal` — список документов;
- `GET /api/v1/legal/privacy` — политика конфиденциальности;
- `GET /api/v1/legal/terms` — условия использования;
- `?format=markdown` — текст в Markdown.

Если локальных файлов нет, API временно отдаёт `privacy.example.md` / `terms.example.md`.
Перед публичным запуском замените их на свои утверждённые документы.

## 6. systemd-сервис

Создайте `/etc/systemd/system/kitteeplus.service`:

```ini
[Unit]
Description=Kittee Plus API (Go)
After=network.target postgresql.service
Wants=postgresql.service

[Service]
Type=simple
WorkingDirectory=/root/kitteeplus
ExecStart=/usr/local/bin/kitteeplusapi
Restart=always
RestartSec=2
LimitNOFILE=65535
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
```

Запуск:

```bash
systemctl daemon-reload
systemctl enable --now kitteeplus
systemctl status kitteeplus --no-pager
```

Проверка локально:

```bash
curl http://127.0.0.1:8494/health
curl http://127.0.0.1:8494/config
```

`/health` должен вернуть `{"status":"ok"}`, а `/config` — `service: "kitteeplus"` и `api_version: "v1"`.

## 7. nginx и HTTPS

Пример конфигурации `/etc/nginx/sites-available/kitteeplus` (замените `plus.example.com`
на свой домен):

```nginx
server {
    listen 80;
    listen [::]:80;
    server_name plus.example.com;

    location ^~ /.well-known/acme-challenge/ {
        root /var/www/kitteeplus;
    }

    location / {
        return 301 https://$host$request_uri;
    }
}

server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name plus.example.com;

    ssl_certificate /etc/letsencrypt/live/plus.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/plus.example.com/privkey.pem;

    root /var/www/kitteeplus;

    location = /health {
        proxy_pass http://127.0.0.1:8494/health;
    }

    location = /config {
        proxy_pass http://127.0.0.1:8494/config;
    }

    # Страница подтверждения почты (лендинг сам вызывает /api/v1/verify)
    location = /verify {
        try_files /landing/index.html =404;
        add_header Cache-Control "no-store, no-cache, must-revalidate";
    }

    # Админ-панель (лендинг проверяет права администратора через /api/v1/me)
    location = /admin {
        try_files /landing/index.html =404;
        add_header Cache-Control "no-store, no-cache, must-revalidate";
    }

    location ^~ /admin/ {
        try_files /landing/index.html =404;
        add_header Cache-Control "no-store, no-cache, must-revalidate";
    }

    # Публичный профиль по username: /u/ и /u/{username}
    location = /u {
        try_files /landing/index.html =404;
        add_header Cache-Control "no-store, no-cache, must-revalidate";
    }

    location ^~ /u/ {
        try_files /landing/index.html =404;
        add_header Cache-Control "no-store, no-cache, must-revalidate";
    }

    # Правовые документы: /terms, /privacy и общая страница /legal
    location = /terms {
        try_files /landing/index.html =404;
        add_header Cache-Control "no-store, no-cache, must-revalidate";
    }

    location = /privacy {
        try_files /landing/index.html =404;
        add_header Cache-Control "no-store, no-cache, must-revalidate";
    }

    location = /legal {
        try_files /landing/index.html =404;
        add_header Cache-Control "no-store, no-cache, must-revalidate";
    }

    location /api/ {
        proxy_pass http://127.0.0.1:8494;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    # WebSocket-уведомления
    location = /api/v1/ws {
        proxy_pass http://127.0.0.1:8494;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_read_timeout 3600s;
    }

    location ^~ /uploads/ {
        try_files $uri =404;
        expires 30d;
    }

    location / {
        try_files $uri $uri/ =404;
    }
}
```

Включите конфиг и получите сертификат (если его ещё нет):

```bash
ln -s /etc/nginx/sites-available/kitteeplus /etc/nginx/sites-enabled/kitteeplus
nginx -t && systemctl reload nginx
certbot --nginx -d plus.example.com
```

Проверка через домен:

```bash
curl https://plus.example.com/health
curl https://plus.example.com/config
curl https://plus.example.com/api/v1
```

## 8. Публичная страница и статистика (опционально)

В репозитории есть исходники публичной страницы `landing/` (Vite + React + M3E).
Если она вам нужна:

```bash
cd /root/kitteeplus/landing
npm ci
npm run build
mkdir -p /var/www/kitteeplus/landing
cp -r dist/* /var/www/kitteeplus/landing/
```

В nginx добавьте отдачу `/` из `/var/www/kitteeplus/landing/index.html`.
В правом верхнем углу лендинга будет кнопка «Аккаунт» — менеджер аккаунта: регистрация, вход,
профиль, просмотр публикаций, приватность и MCP-токены прямо из браузера, без установки клиента.
Создавать публикации с компьютера нельзя — только в мобильном приложении Kittee.

На лендинге также есть страницы правовых документов: `/terms` (условия использования),
`/privacy` (политика конфиденциальности) и `/legal` (оба документа на одной странице),
а также публичный профиль `/u/{username}`: по username открывается профиль пользователя,
если у него открытый профиль. Почта там не показывается, а публикации с картинками видны;
если публикаций нет — показывается заглушка с Lottie-анимацией.
Администраторам доступна страница `/admin` (и кнопка «Админ-панель» в менеджере аккаунта):
публикация новых постов с картинками, пользователи, роли, блокировки, публикации и жалобы.
Текст берётся из API `/api/v1/legal/terms` и `/api/v1/legal/privacy`, то есть из локальных
файлов инстанса `terms.md` и `privacy.md` (или шаблонов `terms.example.md` / `privacy.example.md`).
Скрипт статистики `deploy/stats.php` в Git не входит (как и остальные live-конфиги) —
если он нужен, положите свой PHP-скрипт в `/var/www/kitteeplus/stats.php` и настройте
PHP-FPM в nginx. Для приватного инстанса публичную страницу можно не поднимать.

## 9. Первый администратор и проверка

1. Включите `RegistrationEnabled`, при необходимости выключите `RequireEmailVerification`.
2. Зарегистрируйте первого пользователя через `POST /api/v1/register`.
3. Подтвердите email (если требуется) и войдите через `POST /api/v1/login`.
4. Назначьте администратора в БД:

```bash
psql -h 127.0.0.1 -U kitteeplus -d kitteeplus
INSERT INTO advcusers (user_id, is_admin)
SELECT id, true FROM users WHERE lower(username) = lower('@ваш_логин')
ON CONFLICT (user_id) DO UPDATE SET is_admin = true;
```

5. Проверьте основные запросы с токеном:

```bash
API=https://plus.example.com/api/v1
TOKEN='<токен из /login>'
curl -H "Authorization: Bearer $TOKEN" $API/me
curl -H "Authorization: Bearer $TOKEN" $API/feed
curl -H "Authorization: Bearer $TOKEN" $API/legal
curl -H "Authorization: Bearer $TOKEN" $API/admin/overview
```

6. Откройте `https://plus.example.com/admin` — там должна открыться админ-панель.
   В `GET /api/v1/me` у администратора будет `"is_admin": true`.

## 10. Обновление инстанса

```bash
cd /root/kitteeplus
git pull
# примените новые migrations/*.sql, если они появились
go build -o /usr/local/bin/kitteeplusapi .
systemctl restart kitteeplus
curl http://127.0.0.1:8494/health
```

## 11. Чек-лист безопасности

- [ ] `variba.plist` имеет права `600` и не попал в Git;
- [ ] PostgreSQL слушает только localhost или закрыт firewall;
- [ ] `ChatEncryptionKey` сохранён в надёжном месте и не потерян;
- [ ] настроены бэкапы БД (`pg_dump`) и каталога `/var/www/kitteeplus/uploads`;
- [ ] SMTP-домен настроен (SPF/DKIM/DMARC), если используются письма;
- [ ] перед публичным запуском заменены `privacy.md` и `terms.md`;
- [ ] открыты только 80/443, порт API `8494` доступен только через nginx;
- [ ] для домена настроен HTTPS и автопродление сертификата.

## 12. Частые проблемы

- **`loadPlist` / `open variba.plist: no such file`** — сервис запущен не из директории
  с `variba.plist`; проверьте `WorkingDirectory` в systemd.
- **`database: ...`** — неверные `DBHost/DBPort/DBUser/DBPassword/DBName` или PostgreSQL не запущен.
- **`chat encryption: ...`** — `ChatEncryptionKey` пустой или не является base64 32-байтовым ключом.
- **Загрузка картинок падает** — не установлен ImageMagick или нет прав на `/var/www/kitteeplus/uploads`.
- **Письма не приходят** — проверьте SMTP-настройки, порт 587/465 и SPF/DKIM; либо включите режим без почты.
- **Не работает WebSocket** — проверьте отдельный `location` с `Upgrade`/`Connection` для `/api/v1/ws`.
- **Старый префикс `/api/...`** — работает как алиас V1, но новым клиентам используйте `/api/v1/...`.
