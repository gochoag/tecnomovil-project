# init.sql va copiado y no montado: un bind mount falla con Docker en WSL o remoto.
FROM postgres:17.12-alpine
COPY init.sql /docker-entrypoint-initdb.d/
