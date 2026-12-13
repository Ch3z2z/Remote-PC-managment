> Базовый протокол предыдущего Go-прототипа. Актуальные настройки: README.md и API-v2.md.

# API, протокол и переход с Flask

Все admin API требуют `Authorization: Bearer <access_token>`. Роли viewer/operator/admin; проект однопользовательской организации, без tenant/group-scoped RBAC. Агент использует X-Agent-ID и X-Agent-Token; сервер связывает URL id с аутентифицированным id. Ошибки 400/401/403/404/409/429/500; не все ответы сохраняют формат Flask.

| Method | Path | Назначение |
|---|---|---|
| POST | /api/v1/auth/login | username/password -> access_token, expires_in |
| POST | /api/v1/auth/logout | revoke jti |
| POST | /api/v1/enrollments | admin: одноразовый токен на 10 мин |
| POST | /api/v1/agents/register | X-Enrollment-Token + hostname, os_info, protocol_version |
| GET | /api/v1/agents/ | каталог (до 1000) |
| GET/DELETE | /api/v1/agents/{id} | детали / отключение (admin) |
| POST | /api/v1/agents/{id}/heartbeat | заголовки агента, sysinfo опционально |
| GET | /api/v1/agents/{id}/telemetry/latest | текущий или последний исторический образец |
| GET | /api/v1/agents/{id}/telemetry/history?hours=24 | до 3000 образцов, максимум 168h |
| GET/POST | /api/v1/groups | список / создание |
| PUT/DELETE | /api/v1/groups/{group}/agents/{id} | членство |
| POST | /api/v1/jobs | operator: kind, agent_ids, group_ids, run_at, Idempotency-Key |
| GET | /api/v1/jobs | последние 100 заданий |
| GET | /api/v1/jobs/{id} | задание и цели |
| GET | /api/v1/jobs/{id}/history | переходы состояний |
| POST | /api/v1/jobs/{id}/cancel | admin: отменить queued |
| POST | /api/v2/agent/jobs/claim | агент v2: один lease либо null |
| POST | /api/v2/agent/jobs/{target}/state | агент v2: lease_id, state, result |
| GET | /api/v1/events | SSE, заголовок Bearer |
| GET | /ws/agent | WebSocket: v1 sysinfo/pong/heartbeat; Go v2 request/reply (см. API-v2.md) |
| GET | /healthz, /readyz | liveness, readiness |

## Задания v2

Разрешены только `collect_telemetry`, `inventory_summary`, `health_check`; выполнение определяется фиксированными обработчиками на стороне обновлённого агента. Сервер не посылает shell-текст. Поле run_at — RFC3339, опционально. AgentIDs и GroupIDs объединяются, дубли убираются. Цели без v2/отключённые исключаются, если нет допустимых целей — ошибка. Группы разворачиваются при создании задания, не в момент выполнения. Idempotency-Key (8–128 символов) привязан к пользователю; тот же JSON с тем же ключом возвращает исходный job; другой запрос с таким ключом — 409.

Пример тела (UUID подставляются из своего тестового окружения):

```json
{"kind":"health_check","agent_ids":["00000000-0000-0000-0000-000000000001"],"group_ids":[]}
```

Agent v2 claim возвращает target_id, job_id, kind, lease_id, lease_until. Агент выполняет только фиксированные безопасные операции, сообщает running, затем succeeded/failed с JSON-результатом (до 64 KiB). Lease привязан к agent_id и target_id. Неизвестные виды должны отклоняться. Истёкшие задания не переисполняются автоматически. Реализация нового Rust-обработчика, верификация согласия владельца устройства и установка агента вне этого архива.

## SSE

Клиент подключается `GET /api/v1/events` с JWT в Authorization. Получает `event: resync` при подключении и дальше JSON в data. Типы событий: agent.online/offline/registered/disabled, telemetry.updated, alert.threshold, group.created/changed, job.created/leased/running/succeeded/failed/timed_out/cancelled_queued. Клиент обновляет REST-снимок после resync, разрыва или пропущенного события; токены не передавать в query string. Сервер периодически перепроверяет JWT, а соединение закрывается при истечении/отзыве. Нативный EventSource не поддерживает произвольный Authorization header, используйте fetch streaming.

## Совместимость с Rust v1

По изученному исходнику `agent/src/auth.rs` существующий клиент сначала проверяет регистрацию POST heartbeat с пустым JSON, а при отказе регистрируется заново. `websocket_client.rs` посылает agent_id/token, ожидает auth_ok и шлёт sysinfo каждые 30 секунд. `sysinfo_collector.rs` уже содержит cpu_usage, mem_usage, disk_total_gb, disk_free_gb. Go принимает эти форматы, но новый enrollment обязателен: в register_new нужно явно передавать одноразовый X-Enrollment-Token и удалить его из локальной конфигурации после регистрации. Старые агенты с мигрированными id/token_hash потенциально сохранят авторизацию (bcrypt); нужно подтвердить интеграционным тестом. Go пока не отправляет execute, не обрабатывает command_result и не реализует file upload/download. UI Flask/Jinja, refresh JWT и пакетирование агентов не перенесены.

## Миграция данных

1. Сделайте резервную копию существующего PostgreSQL и зафиксируйте commit исходника.
2. Разверните Go на отдельной БД rmm_go. Не запускайте bootstrap migrations поверх Flask БД: таблицы называются аналогично, но схема отличается.
3. В тестовой среде перенесите users.id/username/password_hash/role/is_active -> users.id/username/password_hash/role/active. UUID в исходнике строковые, в новой схеме UUID. Аналогично agents.id/hostname/token_hash/os_info/last_seen/registered_at -> agents (active=true, protocol_version=1). Проверьте null и некорректные UUID, роли. Старые timestamps без TZ согласовать с UTC. Не копируйте Redis presence, а восстановите heartbeat. Избегайте попадания хешей в логи.
4. Старые commands, audit_logs и file_transfers архивируйте отдельно; не переносите pending команды в новую очередь автоматически. Новые задачи имеют другие семантику и идентификаторы. Автоматический миграционный скрипт не создан: для него требуется полный дамп схемы и проверка данных.
5. Новые JWT выдаются заново, старые JWT не принимаются. Обновите frontend API и SSE, агент registration и v2 jobs. Переведите сервер на доверенный TLS. Прогоните реальные E2E тесты на собственных тестовых устройствах до переключения.

Исходные файлы: https://github.com/Ch3z2z/Remote-PC-managment/tree/code — README.md, server/app/models.py, command_queue.py, websocket.py, auth.py, api/agents.py, api/auth_routes.py, agent/src/auth.rs, websocket_client.rs, sysinfo_collector.rs.
