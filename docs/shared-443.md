# Общий TCP 443 для Fake-TLS, WEB и сайта

В мастере **Серверы → Добавить сервер → Прокси** выберите **telemt** и включите **Использовать общий порт 443 для WEB и Fake-TLS**. По умолчанию остаётся отдельный порт 8443.

## Установка из форка

1. Используйте исходники этой ветки для панели и агента. Стандартная команда из upstream скачивает оригинальную сборку. Подготовьте `deploy/.env` по [инструкции для Docker Compose](setup.ru.md#вручную-через-docker-compose), начиная с копирования `.env.example`.
2. На отдельном сервере панели из корня этой ветки соберите образ и запустите стек. Команда с сервисом `caddy` предполагает свободные порты 80 и 443 на **сервере панели**. Если HTTPS уже обслуживает другой веб-сервер, для него понадобится отдельная настройка. В таком случае запускать второй Caddy нельзя.

   ```sh
   cd deploy
   docker compose build --build-arg VERSION=2.17.6 panel
   docker compose up -d --no-build postgres panel caddy
   ```

3. Создайте администратора по инструкции в разделе установки панели. Для **прокси-ноды** нужен Linux x86_64 с отдельным доменом, A-записью на её IPv4 и свободными входящими TCP 80 и 443. Установщик откажется заменять чужой `/etc/caddy/Caddyfile`.
4. Создайте ноду в мастере и выполните на ней выданную панелью команду. Установщик сначала проверит сертификат локального Caddy, затем HTTPS через Telemt на 443. После этого нода зарегистрируется в панели.
5. Создайте тестовый ключ и проверьте обе ссылки. Для автоматической проверки используйте [tgwp-probe](authenticated-probes.md) с портом 443 для обоих транспортов. Убедитесь, что оба статуса равны `ok`. Дополнительно откройте домен в браузере.

## Как работает общий порт

```text
TCP 443 → Telemt ┬─ Fake-TLS → Telegram
                 └─ HTTPS → Caddy (127.0.0.1:10443)
                            └─ Telemt WEB (127.0.0.1:18080) → WEB или сайт
TCP 80  → Caddy → проверка HTTP-01 и перенаправление на HTTPS
```

Порты 10443 и 18080 доступны только локально. Telemt передаёт адрес клиента в Caddy по PROXY v2. Для загрузки локального TLS-сертификата есть отдельный маршрут `fetch`, который сохраняется при смене выхода Telegram на SOCKS5.

В API создания ноды укажите `engine=telemt` и `classic_port=443`. Можно пропустить `tls_domain` или указать имя ноды. Дополнительные домены в этом режиме недоступны. После создания сменить режим через PATCH нельзя, поскольку для этого пришлось бы переносить оба слушателя и менять порядок запуска. Для возврата к раздельным портам создайте отдельную ноду, проверьте ключи и переключите пользователей.

От доступности Telemt зависят и сайт, и WEB. На одно пересылаемое HTTPS-соединение действуют ограничения в 64 МиБ на направление, 300 секунд работы и 65 секунд простоя. Долгие сеансы могут потребовать переподключения.

## Shared TCP 443

Build the panel and agent from this checkout using the commands above. On a fresh, dedicated Telemt node choose **Share port 443** in the proxy step. The node needs a public IPv4 hostname and inbound TCP 80 for HTTP-01 and TCP 443 for all three services. Keep the two loopback ports private. The installer refuses to replace an unrelated Caddyfile. Shared mode uses a single hostname and is fixed at creation. Verify both transports with the [authenticated probe](authenticated-probes.md) and check the site over HTTPS.
