#!/bin/sh
# Creates the application login role on first database start. Migrations then
# grant it table privileges. It never gets BYPASSRLS or table ownership.
set -eu
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<SQL
DO \$\$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'ringi_app') THEN
    CREATE ROLE ringi_app LOGIN NOBYPASSRLS PASSWORD '${RINGI_APP_DB_PASSWORD}';
  END IF;
END
\$\$;
SQL
