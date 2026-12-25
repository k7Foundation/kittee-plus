-- Удаление пользователя падало на FK с ON DELETE SET NULL, но колонки NOT NULL:
-- PostgreSQL пытался обнулить ссылку и получал ошибку. Всем внешним ключам на
-- users с NOT NULL-колонкой нужно ON DELETE CASCADE.
BEGIN;

DO $$
DECLARE
    r record;
BEGIN
    FOR r IN
        SELECT c.conrelid, c.conname, a.attname
        FROM pg_constraint c
        JOIN pg_attribute a
          ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
        WHERE c.contype = 'f'
          AND c.confrelid = 'users'::regclass
          AND c.confdeltype = 'n'
          AND a.attnotnull
    LOOP
        EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', r.conrelid::regclass, r.conname);
        EXECUTE format(
            'ALTER TABLE %s ADD CONSTRAINT %I FOREIGN KEY (%s) REFERENCES users (id) ON DELETE CASCADE',
            r.conrelid::regclass, r.conname, r.attname
        );
    END LOOP;
END $$;

COMMIT;
