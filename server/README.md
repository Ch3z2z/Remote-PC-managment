# Station — Remote PC Management (Go edition)

Модульный монолит для мониторинга и разрешённых диагностических операций на собственных Windows/Linux станциях. Backend — Go, PostgreSQL, Redis; UI — встроенные HTML/CSS/JavaScript, без отдельного Node-сервера; Caddy — reverse proxy и TLS; Prometheus/Grafana — мониторинг.

## 1. Быстрый старт (локальная разработка)

Команды этого руководства выполняются из `server/`. Требования: Docker Engine с Compose 2.20+, Python 3 для генерации секретов и свободные порты.

```bash
python3 scripts/init-env.py
docker compose config --quiet
docker compose up --build -d
docker compose ps
docker compose logs backend
```

Откройте **http://localhost:8080** (именно localhost; `PUBLIC_URL` должен совпадать с origin браузера). Логин и пароль находятся в `.env` (`ADMIN_USER`, `ADMIN_PASSWORD`). Секреты генерируются отдельно; существующий `.env` скрипт не перезаписывает. Не добавляйте `.env` в Git. Можно создать файл вручную на основе `.env.example`.

- Grafana: `http://127.0.0.1:3000`, отдельные `GRAFANA_ADMIN_USER` / `GRAFANA_ADMIN_PASSWORD`.
- Prometheus: `http://127.0.0.1:9090`.
- Readiness: `http://localhost:8080/readyz`.

Внешние порты задаются в `.env`; внутренние порты контейнеров намеренно стабильны для service discovery. PostgreSQL и Redis не публикуются наружу.

## 2. Развёртывание на домене с HTTPS

На сервере настройте DNS A/AAAA (если IPv6 действительно работает), направленный на публичный IP сервера. Разрешите входящие TCP 80/443 в firewall. Не открывайте PostgreSQL, Redis, Prometheus или Grafana в интернет.

Измените сгенерированный `.env`, оставив секреты:

```dotenv
PUBLIC_URL=https://rmm.example.com
SITE_ADDRESS=rmm.example.com
ACME_EMAIL=ops@example.com
WEB_BIND=0.0.0.0
WEB_HTTP_PORT=80
WEB_HTTPS_PORT=443
MONITOR_BIND=127.0.0.1
GRAFANA_PORT=3100
PROMETHEUS_PORT=9190
```

Caddy автоматически запрашивает и продлевает TLS-сертификаты при доступности DNS и ACME-проверок. Данные сертификатов сохраняются в volume. Для стандартного публичного HTTPS используйте 80/443; нестандартный внешний порт требует отдельной корректной TLS/ACME конфигурации. `PUBLIC_URL` должен содержать реальную схему/хост/порт (без пути). Приложение отклоняет небезопасный публичный HTTP origin. Для локального порта 8180 задайте `WEB_HTTP_PORT=8180`, `PUBLIC_URL=http://localhost:8180`, `SITE_ADDRESS=:80`.

```bash
python3 scripts/check-env.py
docker compose config --quiet
docker compose up --build -d
curl -fsS https://rmm.example.com/readyz
```

Если подсеть `10.197.29.0/28` конфликтует с существующей сетью, измените `RMM_SUBNET`, `RMM_IP_RANGE` и `PROXY_IP` согласованно. Статический адрес Caddy должен входить в подсеть и находиться за пределами диапазона динамических адресов. Backend принимает `X-Real-IP` только от настроенного адреса Caddy. В стандартной схеме backend HTTP работает внутри закрытой Docker-сети, HTTPS завершается на Caddy. Отдельный TLS на Go можно включить через `TLS_CERT`, `TLS_KEY` при самостоятельном запуске.

Для доступа к мониторингу с личного компьютера используйте SSH-туннель, например:

```bash
ssh -L 3100:127.0.0.1:3100 -L 9190:127.0.0.1:9190 user@server
```

Откройте локально `http://127.0.0.1:3100` и `http://127.0.0.1:9190`. Prometheus не имеет встроенной защиты в этой конфигурации, не публикуйте его напрямую. Учетные данные PostgreSQL и Grafana задаются при первом создании их volumes; изменение `.env` само по себе не меняет существующие учетные данные. Для смены секретов следуйте процедурам соответствующей СУБД; изменение `JWT_SECRET` аннулирует действующие JWT.

## 3. Панель управления

В UI доступны: обзор состояния инфраструктуры, поиск и фильтрация станций, карточка станций с CPU/RAM/диском и историей, одноразовое подключение агентов, группы и их состав, создание массовых и запланированных диагностических заданий, история и результаты по каждой цели, отмена ожидающих заданий, шаблоны, инвентаризация, пороговые оповещения и подтверждение, пользователи и аудит. SSE обновляет списки после событий; при переподключении запрашивается актуальное состояние.

Сессия браузера хранится в HttpOnly SameSite=Strict cookie с Secure для HTTPS. API-клиенты используют Bearer JWT. Мутации по cookie требуют совпадающего Origin и X-RMM-Browser. Роли: viewer (чтение), operator (диагностика, шаблоны, подтверждение оповещений), admin (управление группами, станциями, пользователями и отмена очереди). При истечении JWT нужно войти заново. JWT не хранится в localStorage. Аудит предназначен для операционного контроля, не является неизменяемым compliance-журналом.

## 4. Новый диагностический агент v2

Для сборки нужен Go 1.26.5 или новее. Создайте бинарник на доверенном компьютере:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o station-agent ./cmd/agent
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-H=windowsgui" -o station-agent.exe ./cmd/agent
```

В панели откройте «Рабочие станции» → «Подключить агента» и скачайте ZIP для нужной платформы. Распакуйте архив целиком и запустите агент рядом с `station-agent.json`. Адрес сервера и одноразовый токен уже в файле. Каждый архив подключает одну станцию, токен действует 10 минут. Устанавливайте агент под обычным пользователем на станциях, которыми вы управляете.

При ручной установке отдельного бинарника задайте адрес сервера и токен. Для первого запуска Linux:

```bash
export RMM_URL=https://rmm.example.com
read -rs RMM_ENROLLMENT; export RMM_ENROLLMENT
chmod +x station-agent
./station-agent
```

Windows (PowerShell; токен вводится в окружение текущего процесса, не в аргументы командной строки):

```powershell
$env:RMM_URL = 'https://rmm.example.com'
$env:RMM_ENROLLMENT = Read-Host 'One-time enrollment token'
.\station-agent.exe
```

После регистрации удалите `RMM_ENROLLMENT` из оболочки. Агент сохраняет идентификатор и секрет в каталоге конфигурации пользователя (`RMM_STATE` позволяет задать файл вручную). Linux — права 0600; на Windows защитите каталог ACL учетной записи. Следующий запуск требует только `RMM_URL`. Изменение домена требует контролируемой миграции идентичности или новой регистрации.

На Windows агент запускается в области уведомлений рядом с часами. Клик по значку открывает журнал текущего запуска. Закрытие журнала скрывает окно. Чтобы остановить агент, нажмите правой кнопкой по значку и выберите «Выход». На Linux агент пишет журнал в терминал. Установка службы и автозапуска выполняется отдельно, если нужна.

Сборка Docker-образа компилирует агенты Windows x64 и Linux x64 вместе с сервером. Для публичного HTTPS через Nginx доступен [режим mTLS для агентов](docs/AGENT-MTLS.md).

Агент раз в 30 сек. отправляет телеметрию, раз в 10 сек. проверяет очередь и исполняет **только** три встроенные read-only операции: `health_check`, `collect_telemetry`, `inventory_summary`. Linux инвентаризирует dpkg/rpm/apk, Windows — доступные HKLM uninstall DisplayName; список ограничен размером и не охватывает все portable/UWP/user-local приложения. Диски: корневой раздел Linux / системный диск Windows, не все физические тома. Агент Go v2 использует постоянное WebSocket-соединение (`WSS`, `/ws/agent`) для телеметрии, получения заданий и отправки их состояний/результатов. Регистрация и продление клиентского сертификата остаются на HTTPS REST. Задания по-прежнему запрашиваются каждые 10 сек. (polling поверх WSS, не server push); при обрыве агент повторно подключается при следующем запросе. Запрос получения задания автоматически не повторяется: потерянная выдача обрабатывается существующим сроком lease. REST-маршруты агента сохранены для совместимости. Исходный Rust-агент не переписан и не проверен с новой регистрацией и v2 leases. Для существующих станций требуется адаптация или контролируемая повторная регистрация. Произвольные shell/PowerShell команды, видеопоток и скрытые действия не реализованы.

Раздел «Файлы» поддерживает общую папку StationShare и доступ к выбранному локальному диску Windows с подтверждением на станции. Настройка, разрешения и лимиты описаны в [руководстве по работе с файлами](docs/LOCAL-MAINTENANCE.md#файлы).

### Подписанные релизы агента

Утилита `releasectl` подписывает манифест (имя, размер, версия, SHA-256) Ed25519 и проверяет его до ручного обновления. Храните закрытый ключ офлайн, закрепите доверенный открытый ключ заранее. Не загружайте закрытый ключ на RMM сервер.

```bash
go build -o releasectl ./cmd/releasectl
./releasectl keygen release.private release.public
./releasectl sign release.private 2.0.0 station-agent manifest.json
./releasectl verify release.public manifest.json station-agent
```

Установка проверенного бинарника выполняется администратором вручную. Централизованный автоматический rollout, журнал версий и rollback не реализованы. Проверка не исполняет артефакт.

## 5. Хранилище и архитектура

```
cmd/server         composition root
cmd/agent          reference diagnostic client
cmd/releasectl     offline signing and verification
internal/auth      JWT, RBAC, Redis rate limit, revocation
internal/agents    enrollment, presence, cache
internal/groups    membership
internal/jobs      durable queue, domain state machine, leases
internal/telemetry history, latest cache, alerts
internal/events    Redis Pub/Sub
internal/httpapi   HTTP/WS/SSE, read projections, admin endpoints
internal/webui     embedded dashboard
internal/config    validated config
internal/diagnostics OS-specific read-only probes
migrations         versioned SQL + checksums + advisory lock
monitoring         Prometheus rules + Grafana provisioning
deploy             Caddy
```

Модульный монолит, а не строгая Clean Architecture: часть прикладных сервисов использует pgx/Redis напрямую, дополнительные read models пока находятся в HTTP-слое. `jobs/domain.go` не зависит от инфраструктуры. Долговечные данные в PostgreSQL, Redis — состояние presence, cache, revocation, rate limits и Pub/Sub; не источник истины для заданий. Redis AOF + noeviction предотвращают тихое вытеснение токенов, но при переполнении операции будут отклоняться; следите за памятью. TTL heartbeat по умолчанию 90 сек.; история телеметрии хранится 30 дней, сбор 30 сек. История API ограничена 3000 точками, список станций — 1000, задания — 100, alerts/audit — 200. Для больших установок нужны pagination, агрегаты, partitioning и нагрузочное тестирование.

Очередь в PostgreSQL с `FOR UPDATE SKIP LOCKED`; каждый target имеет lease, историю и результат. Группы разворачиваются в список станций в момент создания задания. Idempotency-Key позволяет безопасно повторить создание с тем же payload. Таймаут lease — 2 мин., по истечении результат `timed_out`, автоматического повторного исполнения нет. Отмена применяется только к queued. SSE Pub/Sub не является гарантированной доставкой событий, поэтому при reconnect UI перечитывает состояние. Текущая конфигурация рассчитана на один экземпляр backend.

## 6. Обновление, резервное копирование, миграция

```bash
sh scripts/backup.sh
# обновить исходники только после проверки CI
docker compose up --build -d
```

Резервная копия PostgreSQL создаётся в `backups/` (права ограничены). Копируйте её на отдельное защищённое хранилище; дополнительно резервируйте `.env`, volumes Grafana/Caddy, Redis AOF (для отозванных JWT) и ключи согласно политике. Проверяйте восстановление на отдельной установке.

Пример восстановления в **новую пустую** базу (не выполняйте на production без плана):

```bash
docker compose stop backend
docker compose exec -T postgres sh -c 'PGPASSWORD="$POSTGRES_PASSWORD" pg_restore --exit-on-error -U "$POSTGRES_USER" -d "$POSTGRES_DB"' < backups/your-backup.dump
docker compose up -d backend
```

При восстановлении без Redis смените `JWT_SECRET`, чтобы не восстановить ранее отозванные JWT. SQL-миграции Go-схемы применяются транзакционно. Сервер сверяет контрольные суммы уже применённых миграций. Для перехода с Flask создайте отдельную базу PostgreSQL. Перенос старых данных требует отдельной миграции с проверкой исходных полей, ролей и идентификаторов агентов.

## 7. Проверки перед публичным запуском

```bash
go mod tidy -diff
go vet ./...
go test -race ./...
go build ./cmd/server
node --check internal/webui/static/app.js
python3 scripts/check-env.py
docker compose config --quiet
docker compose up --build -d
set -a; . ./.env; set +a
RMM_BASE="$PUBLIC_URL" python3 scripts/smoke.py
```

CI в [корне репозитория](../.github/workflows/ci.yml) выполняет сборку, race tests и проверку живого стека Compose. Для браузерного теста с имитацией API установите `playwright` и Chromium, затем запустите `python3 scripts/ui_preview_test.py`. Переменная `CHROMIUM` позволяет задать путь к браузеру. [Результаты проверок и ограничения](docs/VERIFICATION.md). [API](docs/API.md) и [дополнения v2](docs/API-v2.md).

## Локальные инструменты сопровождения

Разделы администратора «Программы», «Файлы» и отдельная интерактивная утилита описаны в [LOCAL-MAINTENANCE.md](docs/LOCAL-MAINTENANCE.md). Снимки JSON больше не импортируются: агент предоставляет актуальный список выделенного каталога и, при отдельном локальном разрешении, принимает небольшие текстовые файлы.
