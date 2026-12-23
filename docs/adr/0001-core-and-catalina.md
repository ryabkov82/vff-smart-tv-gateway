# ADR-0001: Go, VPN-ядра и macOS Catalina

**Статус:** принято для Windows CLI MVP; Catalina и современные macOS не приняты как поддерживаемые платформы. Дата проверки: 23.12.2026.

## Контекст

Нужны VLESS xHTTP, Hysteria2 и поддержка Windows/macOS 10.15 Catalina (Intel). Современный Xray предоставляет оба транспорта. Официальный sing-box не перечисляет XHTTP среди [V2Ray transports](https://sing-box.sagernet.org/configuration/shared/v2ray-transport/).

[Go 1.22](https://go.dev/doc/go1.22#darwin) — последняя официально совместимая ветка для Catalina; Go 1.23 требует macOS 11, 1.25–1.26 — macOS 12, 1.27 — macOS 13. Go 1.22 больше не получает штатных обновлений согласно [политике поддержки](https://go.dev/doc/devel/release).

| Xray tag | Директива go.mod |
|---|---|
| [v24.11.30](https://github.com/XTLS/Xray-core/blob/v24.11.30/go.mod) | 1.21.4 |
| [v25.1.30](https://github.com/XTLS/Xray-core/blob/v25.1.30/go.mod) | 1.23 |
| [v25.3.6](https://github.com/XTLS/Xray-core/blob/v25.3.6/go.mod) | 1.24 |
| [v26.10.31](https://github.com/XTLS/Xray-core/blob/v26.10.31/go.mod) | 1.27 |
| [v26.12.22](https://github.com/XTLS/Xray-core/blob/v26.12.22/go.mod) | 1.27 |

Xray v24.11.30 содержит XHTTP, но не Hysteria2. [Release workflow](https://github.com/XTLS/Xray-core/blob/v24.11.30/.github/workflows/release.yml) использовал Go 1.23 по умолчанию, поэтому готовый macOS бинарник нельзя считать Catalina-совместимым только по go.mod. Фактическая проверка 23.12.2026 это подтвердила: официальный macOS `xray` v24.11.30 собран Go 1.23.3 и имеет minos 11.0.

## Решение

Общая логика Gateway на Go, интерфейс Transport отделён от реализации ядра.

- Windows и современные macOS: единое ядро Xray `v26.12.22`, оба транспорта, toolchain Go 1.27. Живые HTTPS-проверки выполнены на Windows 11 и Linux. Современный Mac ещё не проверялся, поэтому поддержка macOS не объявляется.
- Catalina: современный Xray и официальные macOS-сборки непригодны. Возможный путь — собственная сборка `GOTOOLCHAIN=local` на Go 1.22.12: Xray `v24.11.30` для xHTTP и Hysteria `v2.6.1` для HY2. Сборка и Linux runtime этих кандидатов подтверждены; запуск на Intel Catalina не выполнялся.
- Поставка ядра в MVP: управляемый дочерний процесс внутри одного приложения. Встраивание Xray в Go проверено и остаётся возможным позже. Отдельный пользовательский runtime, Happ и Python не требуются.
- Конфиг ядра собирает Gateway. Подписка VFF используется без изменений Backend, но её JSON нельзя исполнять целиком: нужно извлечь поддерживаемый outbound, передать HWID и для современного Xray преобразовать VLESS `settings.vnext` в плоские поля.
- Лицензии зависимостей: Xray MPL-2.0, Hysteria MIT, miekg/dns BSD-3-Clause. Собственный код — Apache-2.0.

Catalina не снимается с требований без решения владельца. Публичная поставка Catalina-сборки недопустима, пока нет реального HTTPS на 10.15 и отдельного решения по известным уязвимостям Go 1.22.12 / legacy-зависимостей.

Подробности измерений: [отчёт о реализуемости](../FEASIBILITY.md).

## Приёмка

Реальный запуск и проверенное HTTPS-соединение через xHTTP и HY2 на каждой обязательной платформе, проверка лицензий и зависимостей. Кросс-компиляция и декларация версии Go не являются достаточным доказательством.

На 23.12.2026 Windows CLI MVP использует Xray `v26.12.22` как дочерний процесс. Живой HTTPS Gateway подтверждён для VLESS xHTTP. macOS и Catalina остаются открытыми и не объявляются поддерживаемыми.
