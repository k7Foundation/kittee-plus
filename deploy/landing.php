<?php
// kitteeplus.nikiya.xyz — публичная страница Kittee Plus.
// Данные читаются из БД Kittee Plus; учётные данные лежат в /etc/kitteeplus/db.ini.
declare(strict_types=1);

$cfgFile = '/etc/kitteeplus/db.ini';
$cfg = is_file($cfgFile) ? parse_ini_file($cfgFile) : false;
$error = null;
$stats = ['users' => 0, 'posts' => 0, 'comments' => 0, 'likes' => 0, 'active_30d' => 0];
$leaders = [];
$admins = [];
$updated = date('Y-m-d H:i T');

if (!$cfg) {
    $error = 'Конфигурация БД недоступна';
} else {
    try {
        $dsn = sprintf('pgsql:host=%s;port=%s;dbname=%s',
            $cfg['host'] ?? '127.0.0.1', $cfg['port'] ?? '8493', $cfg['dbname'] ?? 'kittee');
        $pdo = new PDO($dsn, (string)($cfg['user'] ?? ''), (string)($cfg['pass'] ?? ''), [
            PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION,
            PDO::ATTR_DEFAULT_FETCH_MODE => PDO::FETCH_ASSOC,
        ]);
        $stats['users'] = (int)$pdo->query('SELECT count(*) FROM users_kp')->fetchColumn();
        $stats['posts'] = (int)$pdo->query('SELECT count(*) FROM posts')->fetchColumn();
        $stats['comments'] = (int)$pdo->query('SELECT count(*) FROM comments')->fetchColumn();
        $stats['likes'] = (int)$pdo->query('SELECT count(*) FROM post_likes')->fetchColumn();
        $stats['active_30d'] = (int)$pdo->query("
            SELECT count(DISTINCT user_id) FROM (
                SELECT user_id FROM posts WHERE created_at >= now() - interval '90 days'
                UNION ALL
                SELECT user_id FROM comments WHERE created_at >= now() - interval '90 days'
                UNION ALL
                SELECT user_id FROM post_likes WHERE created_at >= now() - interval '90 days'
            ) a
        ")->fetchColumn();

        $leaders = $pdo->query("
            SELECT * FROM (
                SELECT u.id, u.login, u.displayusername, u.avatar_url,
                       COALESCE(a.is_admin, false) AS is_admin,
                       COALESCE(a.is_moder, false) AS is_moder,
                       (SELECT count(*) FROM posts p WHERE p.user_id = u.id) AS posts,
                       (SELECT count(*) FROM comments c WHERE c.user_id = u.id) AS comments,
                       (SELECT count(*) FROM post_likes l WHERE l.user_id = u.id) AS likes
                FROM users_kp u
                LEFT JOIN advcusers a ON a.user_id = u.id
            ) s
            ORDER BY (posts * 5 + comments * 3 + likes) DESC, id ASC
            LIMIT 10
        ")->fetchAll();

        $admins = $pdo->query("
            SELECT u.id, u.login, u.displayusername, u.email, u.avatar_url,
                   COALESCE(a.is_moder, false) AS is_moder
            FROM users_kp u
            JOIN advcusers a ON a.user_id = u.id
            WHERE a.is_admin = true
            ORDER BY u.id
        ")->fetchAll();
    } catch (Throwable $e) {
        $error = 'Данные временно недоступны';
        error_log('kitteeplus landing db: ' . $e->getMessage());
    }
}

function h(?string $v): string {
    return htmlspecialchars((string)$v, ENT_QUOTES | ENT_SUBSTITUTE, 'UTF-8');
}
function displayName(array $u): string {
    $d = trim((string)($u['displayusername'] ?? ''));
    return $d !== '' ? $d : '@' . (string)($u['login'] ?? '');
}
?><!doctype html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Kittee Plus</title>
<link rel="icon" href="/assets/favicon.ico">
<meta name="description" content="Kittee Plus — социальная платформа, открытый backend, MCP и API V1.">
<style>
:root{--bg:#0b0f19;--card:#141b2d;--card2:#1b2440;--line:#283452;--text:#eef2ff;--muted:#96a3c4;--accent:#7c8cff;--accent2:#38d9c0;--pink:#ff6ea8}
*{box-sizing:border-box}
body{margin:0;background:radial-gradient(900px 500px at 15% -10%,#222e5a 0%,transparent 60%),var(--bg);color:var(--text);font:16px/1.55 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
a{color:inherit}
.wrap{max-width:980px;margin:0 auto;padding:28px 20px 60px}
.hero{position:relative;overflow:hidden;border:1px solid var(--line);border-radius:24px;background:linear-gradient(135deg,#1a2342,#11182c);padding:34px 32px}
.hero:after{content:"";position:absolute;right:-90px;top:-90px;width:280px;height:280px;border-radius:50%;background:radial-gradient(circle,rgba(124,140,255,.35),transparent 70%);pointer-events:none}
.brand{display:flex;align-items:center;gap:14px;margin-bottom:18px}
.brand img{height:44px;width:auto}
.badge{display:inline-block;border:1px solid #3a4873;background:#1d2847;color:#c7d2ff;border-radius:999px;padding:3px 12px;font-size:12px;letter-spacing:.04em}
h1{margin:0 0 10px;font-size:clamp(28px,5vw,44px);line-height:1.12}
h1 span{color:var(--accent)}
.lead{margin:0 0 24px;color:var(--muted);max-width:640px;font-size:17px}
.cta{display:flex;flex-wrap:wrap;gap:12px;position:relative;z-index:1}
.btn{display:inline-flex;align-items:center;gap:10px;padding:12px 20px;border-radius:14px;text-decoration:none;font-weight:650;transition:.15s}
.btn-primary{background:linear-gradient(135deg,var(--accent),#5b6ef0);color:#fff;box-shadow:0 8px 26px rgba(92,110,240,.35)}
.btn-primary:hover{transform:translateY(-1px);filter:brightness(1.08)}
.btn-ghost{border:1px solid var(--line);background:#16203a;color:var(--text)}
.btn-ghost:hover{border-color:var(--accent)}
.btn svg{width:20px;height:20px;fill:currentColor}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(170px,1fr));gap:12px;margin:22px 0}
.card{background:var(--card);border:1px solid var(--line);border-radius:18px;padding:18px}
.num{font-size:32px;font-weight:800;letter-spacing:-.02em}
.label{color:var(--muted);font-size:13px;margin-top:2px}
.cols{display:grid;grid-template-columns:1.35fr 1fr;gap:18px}
@media(max-width:760px){.cols{grid-template-columns:1fr}}
h2{margin:0 0 14px;font-size:20px}
.section{background:var(--card);border:1px solid var(--line);border-radius:20px;padding:22px}
table{width:100%;border-collapse:collapse;font-size:14px}
th,td{text-align:left;padding:10px 8px;border-bottom:1px solid var(--line)}
th{color:var(--muted);font-weight:600;font-size:12px;text-transform:uppercase;letter-spacing:.04em}
tr:last-child td{border-bottom:0}
.user{display:flex;align-items:center;gap:10px}
.avatar{width:32px;height:32px;border-radius:50%;background:linear-gradient(135deg,var(--accent),var(--pink));display:grid;place-items:center;font-weight:700;font-size:14px;flex:none;overflow:hidden}
.avatar img{width:100%;height:100%;object-fit:cover}
.tag{font-size:10px;border-radius:6px;padding:1px 6px;background:#2a3c6d;color:#bcd0ff;margin-left:5px;vertical-align:middle}
.admin{display:flex;align-items:center;gap:12px;padding:12px 0;border-bottom:1px solid var(--line)}
.admin:last-child{border-bottom:0}
.admin .info{flex:1;min-width:0}
.admin a{color:var(--accent2);text-decoration:none;word-break:break-all}
.admin a:hover{text-decoration:underline}
.admin .role{font-size:12px;color:var(--muted)}
.features{display:flex;flex-wrap:wrap;gap:8px;margin-top:18px}
.chip{border:1px solid var(--line);background:var(--card2);border-radius:999px;padding:5px 12px;font-size:13px;color:#c7d2ff}
.foot{margin-top:22px;color:var(--muted);font-size:13px;display:flex;justify-content:space-between;flex-wrap:wrap;gap:8px}
.err{background:#3a1b2b;border:1px solid #7a3352;color:#ffd4e4;border-radius:12px;padding:10px 14px;margin:14px 0;font-size:14px}
</style>
</head>
<body>
<div class="wrap">
  <div class="hero">
    <div class="brand"><img src="/assets/TextLogo.png" alt="Kittee Plus"><span class="badge">API V1 · OPEN SOURCE</span></div>
    <h1><span>Kittee Plus</span> — общайся, публикуй, подключай ИИ</h1>
    <p class="lead">Мобильная социальная платформа с лентой, чатами, умными рекомендациями,
       шаблонными уведомлениями, настройками приватности и открытым MCP-сервером для нейросетей.</p>
    <div class="cta">
      <a class="btn btn-primary" href="https://github.com/k7Foundation/kittee-plus" target="_blank" rel="noopener">
        <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.01 8.01 0 0 0 16 8c0-4.42-3.58-8-8-8Z"/></svg>
        Код на GitHub
      </a>
      <a class="btn btn-ghost" href="/config">Конфигурация инстанса</a>
    </div>
    <div class="features">
      <span class="chip">Лента и рекомендации</span>
      <span class="chip">Чаты с серверным шифрованием</span>
      <span class="chip">MCP-токены и боты</span>
      <span class="chip">Приватность</span>
      <span class="chip">WebSocket-уведомления</span>
    </div>
  </div>

  <?php if ($error): ?><div class="err"><?= h($error) ?></div><?php endif; ?>

  <div class="grid">
    <div class="card"><div class="num"><?= (int)$stats['users'] ?></div><div class="label">Пользователей в Kittee Plus</div></div>
    <div class="card"><div class="num"><?= (int)$stats['active_30d'] ?></div><div class="label">Активных за 90 дней</div></div>
    <div class="card"><div class="num"><?= (int)$stats['posts'] ?></div><div class="label">Публикаций</div></div>
    <div class="card"><div class="num"><?= (int)$stats['comments'] + (int)$stats['likes'] ?></div><div class="label">Комментариев и лайков</div></div>
  </div>

  <div class="cols">
    <div class="section">
      <h2>Активнейшие пользователи</h2>
      <?php if ($leaders): ?>
      <table>
        <thead><tr><th>#</th><th>Пользователь</th><th>Посты</th><th>Комменты</th><th>Лайки</th></tr></thead>
        <tbody>
        <?php foreach ($leaders as $i => $u): ?>
          <tr>
            <td><?= $i + 1 ?></td>
            <td><div class="user"><span class="avatar"><?= h(mb_strtoupper(mb_substr((string)$u['login'], 0, 1))) ?></span>
              <span><?= h(displayName($u)) ?><?php if (!empty($u['is_admin'])): ?><span class="tag">ADMIN</span><?php endif; ?><?php if (!empty($u['is_moder'])): ?><span class="tag">MOD</span><?php endif; ?></span>
            </div></td>
            <td><?= (int)$u['posts'] ?></td>
            <td><?= (int)$u['comments'] ?></td>
            <td><?= (int)$u['likes'] ?></td>
          </tr>
        <?php endforeach; ?>
        </tbody>
      </table>
      <?php else: ?><p style="color:var(--muted)">Пока нет данных об активности.</p><?php endif; ?>
    </div>

    <div class="section">
      <h2>Контакты админов</h2>
      <?php if ($admins): ?>
        <?php foreach ($admins as $a): ?>
          <div class="admin">
            <span class="avatar"><?= h(mb_strtoupper(mb_substr((string)$a['login'], 0, 1))) ?></span>
            <div class="info"><strong><?= h(displayName($a)) ?></strong><div class="role">Администратор</div></div>
            <?php if (!empty($a['email'])): ?><a href="mailto:<?= h($a['email']) ?>"><?= h($a['email']) ?></a><?php endif; ?>
          </div>
        <?php endforeach; ?>
      <?php else: ?><p style="color:var(--muted)">Администраторы не указаны.</p><?php endif; ?>
      <div class="admin">
        <span class="avatar">GH</span>
        <div class="info"><strong>Исходный код и issues</strong><div class="role">GitHub</div></div>
        <a href="https://github.com/k7Foundation/kittee-plus" target="_blank" rel="noopener">k7Foundation/kittee-plus</a>
      </div>
    </div>
  </div>

  <div class="foot">
    <span>Kittee Plus · публичная страница инстанса</span>
    <span>Обновлено: <?= h($updated) ?></span>
  </div>
</div>
</body>
</html>
