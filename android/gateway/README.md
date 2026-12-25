# VFF Smart TV Gateway для Android

Экспериментальное Android-приложение. Смартфон становится локальным шлюзом: телевизор получает HTTPS выбранных доменов через VPN for Friends.

Это не готовый продукт для массового использования. Сквозная работоспособность на Smart TV подтверждается только физической приёмкой.

**Статус:** готов к физической приёмке. Сквозная работоспособность Android Gateway на Smart TV пока не подтверждена.

Диагностический APK остаётся отдельным: [Compatibility Test](../compatibility-test/README.md).

## Требования

- Физическое устройство с ABI `arm64-v8a`, на котором обычное приложение может открыть TCP/443.
- Совместимость проверяет само приложение. Номер версии Android сам по себе недостаточен.
- Смартфон и Smart TV в одной домашней сети.
- Действующая HTTPS-подписка VFF.
- Для первой проверки — временный экспериментальный DNS. Постоянный Cloud DNS в этом этапе не используется.

Root, разблокировка загрузчика, Termux, Happ, ADB и изменение роутера для повседневной работы не нужны.

Недоступность UDP/53 не считается ошибкой совместимости.

## Установка

1. Скачайте [`vff-smart-tv-gateway-android-v0.1.0-alpha.1-arm64.apk`](https://github.com/vpnforfriends/vff-smart-tv-gateway/releases/download/android-gateway-v0.1.0-alpha.1/vff-smart-tv-gateway-android-v0.1.0-alpha.1-arm64.apk) и [`SHA256SUMS`](https://github.com/vpnforfriends/vff-smart-tv-gateway/releases/download/android-gateway-v0.1.0-alpha.1/SHA256SUMS) со [страницы pre-release](https://github.com/vpnforfriends/vff-smart-tv-gateway/releases/tag/android-gateway-v0.1.0-alpha.1).
2. Сверьте SHA-256: `513aa6c6bbca4a753209a40e7539f5d402f8d9c9c51959057d5745b9bb1e92a0`.
3. Разрешите установку из этого источника, если Android запросит подтверждение.
4. Установите APK.

Приложение ставится отдельно от Compatibility Test.

## Запуск

1. Подключите смартфон к Wi-Fi.
2. Откройте **VFF Smart TV Gateway**.
3. Дождитесь проверки совместимости. Если TCP/443 запрещён системой, устройство несовместимо. Если порт занят, освободите его и повторите проверку.
4. Вставьте HTTPS URL подписки и нажмите **Импорт**.
5. Выберите VPN-сервер.
6. Нажмите **Запустить**. Дождитесь состояния «работает».
7. На Smart TV укажите экспериментальный внешний DNS.
8. Откройте YouTube.

Успешный запуск VPN-ядра не означает, что YouTube уже воспроизводится.

Остановка: кнопка **Остановить** в приложении или в уведомлении. После остановки верните штатный DNS телевизора.

Автозапуск после перезагрузки смартфона не выполняется.

## Экспериментальный DNS

На компьютере или временном хосте, не на сервере мониторинга:

```bash
go run ./cmd/extdns --allow-ip PUBLIC_IPV4 --gateway-ip ANDROID_LAN_IPV4 --listen 0.0.0.0 --port 53 --upstream 1.1.1.1 --timeout 2h
```

Подставьте публичный IPv4 тестовой домашней сети и текущий Wi-Fi IPv4 смартфона. Сервер отвечает только указанному публичному IP. Для доменов из `profiles/youtube.json` возвращается LAN-адрес шлюза; AAAA/HTTPS/SVCB получают NODATA. Остальные запросы уходят на upstream.

Остановка: `Ctrl+C` или истечение `--timeout`. Постоянные правила firewall и Production DNS не создаются.

На телевизоре укажите адрес этого временного DNS, не LAN-адрес смартфона: локальный DNS на UDP/53 в Android MVP не слушается.

## Сборка

Требования:

- Go 1.27.5;
- JDK 17;
- Android SDK Platform 37.0;
- Build Tools 36.0.0;
- NDK 28.2.13676358.

```bash
cd android/gateway
./build-core.sh
./gradlew testDebugUnitTest assembleDebug
```

Подписанный release:

```bash
export ANDROID_KEYSTORE_PATH=/path/to/release.jks
export ANDROID_KEYSTORE_PASSWORD=...
export ANDROID_KEY_ALIAS=...
export ANDROID_KEY_PASSWORD=...
./gradlew assembleRelease
```

Keystore и пароли в Git не входят. Release workflow переиспользует существующие секреты Android-подписи репозитория.

## Результаты инженерных проверок 26.12.2026

- Unit-тесты Go-ядра, Compatibility Test и Android Gateway.
- Эмулятор Android 17: установка, совместимость, импорт, VLESS xHTTP, Hysteria2, TCP/443, контрольный HTTPS через SNI-прокси, остановка, повторный запуск, Foreground Service.
- Эмулятор Android 15: понятное сообщение о несовместимости TCP/443, без аварийного завершения.
- Физическая приёмка YouTube на Smart TV через Android не выполнялась.

ADB и локальные проверки эмулятора не подтверждают доступность шлюза из физической домашней сети.

## Ограничения

- Физическая приёмка YouTube на Smart TV через Android ещё не выполнена.
- Фоновая работа при выключенном экране подтверждается только физическим тестом.
- Поддерживается TCP/TLS выбранных доменов. QUIC/UDP не проксируется.
- Минимальная версия Android и точный механизм выборочного доступа к TCP/443 окончательно не установлены.
- Xiaomi 14 / Android 16 открыл TCP/443. Redmi S2 / Android 9 получил EACCES.
- Особенности MIUI/HyperOS фиксируются только по фактическим физическим тестам.
