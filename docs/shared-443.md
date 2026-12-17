# Общий TCP 443 для Fake-TLS, WEB и сайта

В мастере **Серверы → Добавить сервер → Прокси** выберите **telemt** и включите **Использовать общий порт 443 для WEB и Fake-TLS**. По умолчанию остаётся отдельный порт 8443.

| Где будет работать нода | Что ещё выбрать | Кто принимает внешний TCP 443 |
|---|---|---|
| Новый выделенный сервер, один сайт | Оставьте вторую галочку выключенной | Telemt |
| Сервер с действующими сайтами или подписками | **Использовать существующие HAProxy и Caddy** | HAProxy |

У каждой ноды своё доменное имя для Telegram. Его используют Fake-TLS, WEB и обычный сайт этой ноды. Прокси-сервер для выхода трафика в другую сеть настраивается отдельно.

## Установка из форка

1. Используйте исходники этой ветки для панели и агента. Стандартная команда из upstream скачивает оригинальную сборку. Подготовьте `deploy/.env` по [инструкции для Docker Compose](setup.ru.md#вручную-через-docker-compose), начиная с копирования `.env.example`.
2. На отдельном сервере панели из корня этой ветки соберите образ и запустите стек. Команда с сервисом `caddy` предполагает свободные порты 80 и 443 на **сервере панели**. Если HTTPS уже обслуживает другой веб-сервер, для него понадобится отдельная настройка. В таком случае запускать второй Caddy нельзя.

   ```sh
   cd deploy
   docker compose build --build-arg VERSION=2.17.6 panel
   docker compose up -d --no-build postgres panel caddy
   ```

3. Создайте администратора по инструкции в разделе установки панели. Для прокси-ноды нужен сервер Ubuntu 22.04+ или Debian 12+ на x86_64 с systemd. Создайте отдельное имя для Telegram с записью A на публичный IPv4 ноды. Обеспечьте доступ к TCP 80 для HTTP-01 и TCP 443 для клиентов.
4. Подготовьте один из вариантов ниже. Затем создайте ноду и выполните на ней выданную панелью команду. Установщик проверяет сертификат Caddy и внешний маршрут HTTPS до регистрации агента.
5. Создайте тестовый ключ и проверьте обе ссылки. Для автоматической проверки используйте [tgwp-probe](authenticated-probes.md) с портом 443 для обоих транспортов. Убедитесь, что оба статуса равны `ok`. Откройте домен в браузере извне и проверьте соединение на устройстве пользователя.

## Выделенный сервер

Освободите TCP 80 и 443. Установщик поставит Caddy и настроит сертификат. При обнаружении чужого `/etc/caddy/Caddyfile` установка остановится.

```text
TCP 443 → Telemt ┬─ Fake-TLS → Telegram
                 └─ HTTPS → Caddy (127.0.0.1:10443)
                            └─ Telemt WEB (127.0.0.1:18080) → WEB или сайт
TCP 80  → Caddy → проверка HTTP-01 и перенаправление на HTTPS
```

Порты 10443 и 18080 доступны только локально. Telemt передаёт адрес клиента в Caddy по PROXY v2. Для загрузки локального TLS-сертификата есть отдельный маршрут `fetch`, который сохраняется при смене выхода Telegram на SOCKS5.

## Сервер с другими сайтами

Пример рассчитан на HAProxy и Caddy в той же системе, что и Telemt. HAProxy передаёт поток TCP по имени из TLS ClientHello (SNI). Только точное имя Telegram попадает в Telemt.

```text
IP интерфейса:443 и 127.0.0.2:443 → HAProxy
  ├─ telegram.example.org → PROXY v2 → Telemt 127.0.0.1:18443
  │  ├─ Fake-TLS → Telegram
  │  └─ HTTPS → PROXY v2 → Caddy 127.0.0.1:11443
  │                       └─ Telemt 127.0.0.1:18080 → WEB или сайт
  └─ остальные имена → PROXY v2 → Caddy 127.0.0.1:443 → действующие сайты
TCP 80 → Caddy → проверка HTTP-01 и перенаправление на HTTPS
```

1. Сохраните действующие конфигурации и проверьте доступ к сайтам до переключения. Установите HAProxy, Caddy с поддержкой `proxy_protocol`, `curl`, `iproute2`, `tar` и `cmp` (пакет `diffutils`). Нужны права root. При таком варианте установщик ноды пропускает установку пакетов и настройку файрвола и ядра. Блокировка IP для всей машины из панели отключена.
2. Внесите правила из [Caddyfile](../deploy/behind-haproxy/Caddyfile) и [haproxy.cfg](../deploy/behind-haproxy/haproxy.cfg) в свою конфигурацию. Замените `telegram.example.org` на имя ноды и сохраните обработчики своих сайтов вместо примера `www.example.org`. Оставьте другие порты и внутренние сервисы без изменений. Проверьте конфигурации перед переключением.

   ```sh
   caddy validate --config /etc/caddy/Caddyfile
   haproxy -c -f /etc/haproxy/haproxy.cfg
   ```

3. Перенесите HTTPS существующих сайтов с общего адреса на `127.0.0.1:443` и передайте внешний TCP 443 HAProxy. Вместо `192.0.2.10` укажите адрес сетевого интерфейса ВМ. При NAT это может быть частный адрес. Привязка `*:443` заняла бы и локальные адреса. Оставьте `127.0.0.2:443` в том же frontend для проверки установщиком. Отдельно учтите IPv6 и UDP 443, если они используются. Пример охватывает TCP по IPv4.
4. Дождитесь выдачи сертификата для нового имени. До запуска Telemt запрос к Caddy может получить HTTP 502. Для этого шага важна успешная проверка сертификата. Снова проверьте существующие сайты извне.

   ```sh
   host=telegram.example.org
   curl --noproxy '*' -sS -o /dev/null --max-time 5 --haproxy-protocol \
     --connect-to "$host:443:127.0.0.1:11443" "https://$host/"
   ```

5. Создайте ноду с **обеими** галочками и запустите её установщик. Вызов с `TGWP_DRY_RUN=1` перед `bash` выполнит предварительные проверки. Для установки потребуются запущенные службы `haproxy` и `caddy`, корректный сертификат, доступ к Telegram и свободные порты Telemt. До регистрации установщик сравнит страницу через `127.0.0.2:443` с установленным `index.html`.
6. Проверьте снаружи оба транспорта, сайт ноды и каждый из прежних сайтов. Установщик и агент обращаются к тому же frontend через `127.0.0.2` с проверкой имени и сертификата. Так агент сможет обновлять сайт и на ВМ без обратного маршрута к собственному публичному адресу. Публичный DNS, NAT и правила сети требуют отдельной проверки.

Разрешите PROXY protocol только от доверенного локального источника. Закройте от внешнего доступа порты 18443, 11443, 18080, 9090 и 9091. Службы на этой машине должны быть доверенными, поскольку локальный процесс может подставить адрес через PROXY protocol. Настройте автозапуск HAProxy и Caddy отдельно.

**Отказ и откат.** При остановке Telemt остальные сайты продолжают работать через HAProxy. Отказ HAProxy затрагивает весь внешний TCP 443 на этом IP. Чтобы снять только Telegram, удалите его правило и backend из HAProxy, проверьте остальные сайты, затем остановите агент и Telemt на этой ноде. Для полного отката верните прежние привязки и конфигурации обоих сервисов в согласованном порядке. Проверьте каждый сайт извне после возврата.

## TCP MSS в Telemt

В настройках существующей ноды откройте «TCP MSS в Telemt». Для управления нужна обновлённая версия агента из этого форка. После подключения дождитесь, пока агент сообщит панели о поддержке настройки.

| Выбор | Значение `client_mss` в запросе PATCH | Что делает агент |
|---|---|---|
| Оставить без управления | `""` | Сохраняет текущее значение на сервере. Это исходный режим после обновления |
| По умолчанию в системе | `"off"` | Задаёт пустую строку для слушателя, отключая также наследование глобального MSS |
| tspu · 92 байта | `"tspu"` | Устанавливает одноимённый [профиль Telemt](https://github.com/telemt/telemt/blob/3.5.17/docs/Config_params/CONFIG_PARAMS.en.md#client_mss) |

Для изменения отправьте `PATCH /api/v1/nodes/{id}` с телом `{"client_mss":"tspu"}` или сохраните выбор в интерфейсе. Если пропустить поле, сохранённый выбор останется прежним. После синхронизации проверьте журнал применения. Изменение слушателя требует перезапуска Telemt и прерывает активные соединения. Ссылки и ключи остаются прежними.

Агент изменяет только слушатель Fake-TLS. Локальный WEB и параметр `client_mss_bulk` остаются без изменений. Если включён `client_mss_bulk`, начальный MSS на TCP задаёт именно он. На выделенном общем порту 443 через слушатель Fake-TLS проходят также HTTPS и WEB. Маленький MSS увеличивает количество пакетов и может снижать скорость.

При использовании HAProxy панель управляет только участком между HAProxy и Telemt. Внешний MSS задаёт HAProxy при установке TCP, до выбора сайта по SNI. Если все сайты должны использовать MSS 92, укажите `mss 92` в строке внешнего `bind` в HAProxy. Сохраните прежнюю конфигурацию, проверьте новую командой `haproxy -c -f /etc/haproxy/haproxy.cfg`, затем перечитайте её и проверьте новые соединения ко всем сайтам. Для отмены внешнего ограничения удалите этот параметр в HAProxy. Переключатель в панели его не снимает.

## API и ограничения

В `POST /api/v1/nodes` передайте обычные поля ноды, `engine=telemt`, `classic_port=443` и для второго варианта `behind_haproxy=true`. По умолчанию `behind_haproxy=false`. Можно пропустить `tls_domain` или указать имя ноды. Дополнительные домены в общем режиме недоступны. Внешний порт в ссылках остаётся 443 и после синхронизации ключей. Режим выбирается при создании. Для смены режима создайте новую ноду и проверьте её перед переключением пользователей.

От доступности Telemt зависят сайт ноды и WEB. На одно пересылаемое Telemt HTTPS-соединение действуют ограничения в 64 МиБ на направление, 300 секунд работы и 65 секунд простоя. Долгие сеансы могут потребовать переподключения. Эти лимиты не затрагивают другие сайты за HAProxy.

## Shared TCP 443

Build the panel and agent from this checkout using the commands above. Select **Share port 443 between WEB and Fake-TLS** at node creation. Shared mode uses a single hostname, public IPv4 and TCP 80 for HTTP-01. Use a fresh, dedicated node with TCP 80 and 443 free for the default shared mode.

When other HTTPS sites already use this IP, also select **Use existing HAProxy and Caddy**. First merge the example [HAProxy](../deploy/behind-haproxy/haproxy.cfg) and [Caddy](../deploy/behind-haproxy/Caddyfile) rules into your host configuration. Back up the current files, keep your current site handlers and use the actual VM interface address instead of `192.0.2.10`. Keep the second bind on `127.0.0.2:443` for installer checks. Route only the exact Telegram SNI to Telemt on loopback 18443. Other HTTPS sites go to the existing Caddy listener on loopback 443. Keep all backend ports private and restrict PROXY protocol to trusted sources.

Start both services and obtain the certificate on loopback 11443 before running the node command. The installer leaves the host firewall and those two services under operator control. Use `behind_haproxy=true` with `engine=telemt` and `classic_port=443` in the creation API. The mode is fixed at creation. Test both transports with the [authenticated probe](authenticated-probes.md) on 443, then verify every site from an external client. Stopping Telemt only affects its own hostname. Stopping HAProxy takes down all sites on this frontend.
