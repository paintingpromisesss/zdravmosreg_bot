# Эксплуатация и диагностика

## CLI

Перед запуском диагностических или изменяющих команд остановите фоновый сервис, чтобы не использовать одну сессию параллельно:

```bash
docker compose stop watcher
docker compose run --rm watcher -check
docker compose run --rm watcher -auth-check
docker compose run --rm watcher -appointments
docker compose start watcher
```

| Флаг | Назначение |
| --- | --- |
| `-check` | Однократная проверка точных слотов, без уведомления и изменения снимка. |
| `-auth-check` | Проверка refresh и чтения записей. Требует refresh-токен. |
| `-appointments` | Чтение списка записей за диапазон 30 дней и проверка возможности бронирования по настроенной специальности. |
| `-book YYYY-MM-DDTHH:MM` | Реальное бронирование указанного свободного талона. |
| `-cancel ID` | Предпросмотр конкретной активной записи. |
| `-cancel ID -confirm-cancel` | Реальная отмена выбранной записи. |

CLI использует московское время. Для отмены должны совпасть `DOCTOR_NAME` и `DEPARTMENT_ID` с выбранной записью. ID берётся из локального вывода `-appointments`, не публикуйте его. Не создавайте ненужные медицинские записи для тестов.

Однократная проверка другого врача без изменения `.env`:

```bash
docker compose stop watcher
docker compose run --rm \
  -e 'DOCTOR_NAME=Фамилия Имя Отчество' \
  -e 'DEPARTMENT_ID=17' \
  -e 'APPOINTMENT_TYPE=Прием по очереди' \
  watcher -check
docker compose start watcher
```

Значения специальности и типа приёма приведены как пример.

## Типичные ошибки

| Ошибка | Действие |
| --- | --- |
| doctor not found | Проверьте ФИО, специальность и доступ к расписанию. |
| ambiguous doctor match | Укажите LPU_CODE. |
| appointment type not found | Используйте один из типов приёма, перечисленных API. |
| HTTP 400/401/403 при чтении записей | Проверьте полис и дату рождения, обновите собственный refresh-токен. |
| HTTP 429/503 | Дождитесь окончания backoff, не увеличивайте частоту запросов. |
| active booking already exists | Есть активная запись по специальности; отмена автоматически не производится. |
| booking lock exists | Ранее уже была попытка бронирования; проверьте реальный результат в личном кабинете. |
| Telegram polling failed | Проверьте сеть, токен, отсутствие другого getUpdates-потребителя или webhook. |
| Устаревшая кнопка | Откройте /menu и выберите талон заново. |

## Блокировка записи

Перед POST создаётся `/data/state.json.booking-lock`. При успешном ручном бронировании маркер снимается только после проверки точной активной записи через GET. Неопределённый исход, legacy auto или старая блокировка требуют ручной проверки. Не повторяйте POST вслепую.

Если результат предыдущей операции точно установлен и нужно разрешить следующую запись, сначала убедитесь, что `BOOK_MODE=notify`, остановите сервис, прочитайте маркер:

```bash
docker compose stop watcher
docker compose run --rm --entrypoint sh watcher -c 'cat /data/state.json.booking-lock'
```

Только после проверки личного кабинета и осознанного решения о снятии блокировки:

```bash
docker compose run --rm --entrypoint sh watcher -c 'rm -f /data/state.json.booking-lock'
docker compose start watcher
```

Не удаляйте весь том: в нём настройки, история и секреты сессии.
