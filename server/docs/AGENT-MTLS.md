# mTLS для агентов за Nginx

В режиме mTLS Station проверяет токен агента и клиентский сертификат, привязанный к идентификатору станции. Виртуальный хост Nginx продолжает обслуживать веб-панель по HTTPS с существующим серверным сертификатом. Station требует проверенный клиентский сертификат для heartbeat, заданий, продления сертификата и агентского WebSocket. Первичная регистрация использует одноразовый токен, который создаётся в панели и действует 10 минут.

## Включение на существующем сервере

Пример предполагает, что Nginx принимает HTTPS на хосте, а встроенный Caddy доступен ему на `127.0.0.1:18080`. Все команды Compose выполняйте в `server/`.

1. Сохраните текущий `PUBLIC_URL` в формате `https://rmm.example.com`, установите `SITE_ADDRESS=:80`, `WEB_BIND=127.0.0.1`, `WEB_HTTP_PORT=18080` и `AGENT_MTLS_ENABLED=true` в `.env`. Для существующего `.env` задайте `AGENT_MTLS_PROXY_SECRET` случайным значением из `openssl rand -hex 32`, если переменная ещё отсутствует. `init-env.py` создаёт этот секрет при новой установке.
2. `python3 scripts/check-env.py && docker compose up --build -d`.
3. Скопируйте публичный сертификат CA в каталог Nginx и создайте отдельный файл заголовка с тем же общим секретом. Пример команд для root в `server/`:

   ```sh
   install -d -m 0755 /etc/nginx/station-rmm
   curl -fsS http://127.0.0.1:18080/agent-ca.crt -o /etc/nginx/station-rmm/agent-ca.crt
   (
     umask 077
     proxy_secret=$(sed -n 's/^AGENT_MTLS_PROXY_SECRET=\([[:xdigit:]]\{64\}\)$/\1/p' .env)
     test "${#proxy_secret}" -eq 64 || exit 1
     printf 'proxy_set_header X-RMM-Proxy-Secret "%s";\n' "$proxy_secret" > /etc/nginx/station-rmm/proxy-secret.conf
     chmod 600 /etc/nginx/station-rmm/proxy-secret.conf
   )
   ```

4. Добавьте в действующий HTTPS-блок `server` для Station:

   ```nginx
   ssl_client_certificate /etc/nginx/station-rmm/agent-ca.crt;
   ssl_verify_client optional;
   ```

   В тот же `location`, где задан `proxy_pass` на Caddy, добавьте:

   ```nginx
   include /etc/nginx/station-rmm/proxy-secret.conf;
   proxy_set_header X-RMM-Client-Verify $ssl_client_verify;
   proxy_set_header X-RMM-Client-Cert $ssl_client_escaped_cert;
   proxy_set_header X-RMM-Client-IP $remote_addr;
   ```

   Для WebSocket на Nginx добавьте в контекст `http` (если аналогичного `map` ещё нет):

   ```nginx
   map $http_upgrade $station_connection_upgrade {
       default upgrade;
       '' close;
   }
   ```

   В существующем проксирующем `location` (или в отдельном `location /ws/agent`, сохранив все настройки mTLS и `proxy_pass`):

   ```nginx
   proxy_http_version 1.1;
   proxy_set_header Upgrade $http_upgrade;
   proxy_set_header Connection $station_connection_upgrade;
   proxy_read_timeout 120s;
   ```

   Эти директивы должны применяться и к отдельному `location` для агентского WebSocket, если он создан. Nginx перезаписывает эти заголовки данными соединения. Храните файл общего секрета с правами `0600`. Бэкенд принимает заверение только от настроенного Caddy с этим секретом, проверяет сертификат и сравнивает его идентификатор с идентификатором агента.

5. Проверьте конфигурацию и перечитайте её. Подставьте имя своего поддомена:

   ```sh
   nginx -t && systemctl reload nginx
   curl -fsS https://rmm.example.com/readyz
   ```

## Подключение станции

В панели откройте «Рабочие станции → Подключить агента». Выберите ОС и скачайте ZIP. Распакуйте архив целиком, затем запустите агент. В `station-agent.json` уже есть адрес сервера и одноразовый токен. На Linux при необходимости восстановите право запуска командой `chmod +x station-agent`.

Агент локально создаёт закрытый ключ и отправляет серверу только запрос на сертификат. Приложение выдаёт сертификат на 90 дней и возвращает его вместе с идентификатором станции. Сертификат и ключ хранятся в файле состояния агента. Агент продлевает сертификат через HTTPS в последние семь дней срока действия, закрывает прежнее WSS-соединение и при следующем запросе использует новый сертификат. Телеметрия и диагностические задания идут по WSS; проверьте, что Nginx и Caddy пропускают WebSocket Upgrade и сохраняют доверенные mTLS-заголовки. Отключение станции в панели лишает её доступа к агентскому API.

Для агента, зарегистрированного до включения mTLS, скачайте новый архив и запустите новую сборку. При стандартном пути настроек агент создаст отдельный файл состояния для mTLS. Если задан `RMM_STATE`, укажите новый файл. После истечения клиентского сертификата скачайте новый архив и запустите агент с новым `RMM_STATE`.

Сохраняйте Docker volume `agentpki` вместе с резервной копией PostgreSQL. В нём хранится закрытый ключ CA. CA выпускается на 10 лет и не ротируется автоматически. При его замене или утрате требуется повторная регистрация станций и обновление публичного сертификата CA, которому доверяет Nginx.
