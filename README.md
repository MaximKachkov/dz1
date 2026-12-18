# REST API пользователей

REST API на Go и Gin с PostgreSQL, миграциями Goose и Swagger. Поддерживает регистрацию, независимые сеансы, обновление токенов, поиск пользователей и управление своим профилем. [Спецификация](docs/spec.md)

## Запуск

Нужны Go 1.26 и запущенный Docker с Compose v2. Из корня проекта в Windows PowerShell выполните

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\start.ps1
```

При первом запуске скрипт создаёт `.env` из `.env.example` и генерирует пароль PostgreSQL и два ключа JWT для пустых полей. Git игнорирует `.env`. Затем скрипт поднимает PostgreSQL на `127.0.0.1:55432` и запускает API локально. Goose применяет ожидающие миграции перед запуском сервера на `127.0.0.1:8080`.

Чтобы задать свои параметры, скопируйте `.env.example` в `.env` перед запуском или отредактируйте уже созданный `.env`. Используйте строки `ИМЯ=значение` без кавычек и комментариев после значения. Переменные текущего процесса имеют приоритет. При пустом `DATABASE_URL` скрипт собирает адрес из параметров Compose. Для существующего тома укажите учётные данные, с которыми была настроена его PostgreSQL.

При прямом запуске `go run ./cmd/api` задайте в окружении `DATABASE_URL`, `JWT_ACCESS_SECRET` и `JWT_REFRESH_SECRET`. Секреты должны различаться. По умолчанию access действует 15 минут, refresh — 30 дней. `HTTP_ADDR` задаёт адрес сервера.

Чтобы остановить API, нажмите **Ctrl+C**. Для остановки PostgreSQL выполните `docker compose stop postgres`. Данные сохраняются в томе.

## Проверка регистрации

Откройте [Swagger UI](http://127.0.0.1:8080/swagger/), разверните `POST /auth/register` и нажмите **Try it out**, затем **Execute**. Первый запрос с новым логином и email возвращает `201` и JSON с `access_token` и `refresh_token`.

Из PowerShell можно отправить тот же запрос. Команда показывает статус, оставляя ответ с токенами в переменной `$response`.

```powershell
$body = @{
    login = 'alice_01'
    email = 'alice@example.com'
    password = 'secret 123'
    age = 25
} | ConvertTo-Json
$response = Invoke-WebRequest -UseBasicParsing -Method Post `
    -Uri http://127.0.0.1:8080/auth/register `
    -ContentType application/json -Body $body
$response.StatusCode
```

Ошибки полей возвращают `400`. Повторная регистрация с занятым логином или email возвращает `409` с полем `error.field`. Формат запроса и ответы описаны в [OpenAPI](docs/openapi.yaml).

## Тесты

`go test ./...` запускает модульные тесты. Чтобы запустить весь набор с PostgreSQL, выполните

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\start.ps1 -Test
```

Интеграционные тесты создают временные схемы и удаляют их после проверки. Чтобы выбрать отдельную тестовую БД, задайте `TEST_DATABASE_URL` в `.env`. Тестовому пользователю нужны права на создание схем.
