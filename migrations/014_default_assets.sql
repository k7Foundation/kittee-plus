-- Стандартная аватарка и баннер для пользователей и групп/чатов.
ALTER TABLE users ALTER COLUMN avatar_url SET DEFAULT '/assets/noavatar.png';
UPDATE users
   SET avatar_url = '/assets/noavatar.png'
 WHERE avatar_url IS NULL OR avatar_url = '';

ALTER TABLE users ALTER COLUMN banner_url SET DEFAULT '/assets/standartbanner.png';
UPDATE users
   SET banner_url = '/assets/standartbanner.png'
 WHERE banner_url IS NULL OR banner_url = '' OR banner_url = '/assets/banner10k.png';

ALTER TABLE conversations ALTER COLUMN banner_url SET DEFAULT '/assets/standartbanner.png';
UPDATE conversations
   SET banner_url = '/assets/standartbanner.png'
 WHERE banner_url IS NULL OR banner_url = '' OR banner_url = '/assets/banner10k.png';
