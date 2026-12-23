# ADR-0002: Windows GUI на Wails

**Статус:** принято для Windows GUI MVP. macOS и Catalina не входят в этот этап. Дата проверки: 23.12.2026.

## Контекст

CLI MVP принят на LG webOS. Нужен компактный Windows GUI, который использует ту же бизнес-логику, конфигурацию, HWID и хранилище подписки. GUI не должен запускать CLI и разбирать текстовый вывод.

## Решение

- GUI-фреймворк: [Wails v3.1.0](https://github.com/wailsapp/wails) (`github.com/wailsapp/wails/v3`), лицензия MIT.
- Toolchain: Go 1.27.5, `GOTOOLCHAIN=local`. Wails v3.1.0 требует Go 1.26+ и собирается текущим Go.
- Windows amd64 GUI собирается с `CGO_ENABLED=0` и `-tags production`. Пользователю не нужны Go, Node.js, Python или Happ.
- На машине пользователя нужен Microsoft Edge WebView2 Runtime. При его отсутствии приложение показывает понятную ошибку и не открывает пустое окно.
- Frontend — локальные HTML/CSS/JS без CDN, аналитики, телеметрии и удалённого исполняемого JavaScript. Runtime Wails отдаётся самим приложением по `/wails/runtime.js`.
- Общая логика вынесена в `internal/app`. CLI `gateway.exe` сохранён и Wails не импортирует. GUI — отдельный `gateway-gui.exe`.
- Секреты подписки и HWID остаются в локальном `secrets`. Frontend получает только статус, список серверов без outbound и сообщения об ошибках.
- Иконка приложения: исходник `assets/icon/icon.svg`, PNG/ICO и PE-ресурс `cmd/gui/rsrc_windows_amd64.syso`. Пересборка: `scripts/build-icon.sh`.

Wails не является зависимостью CLI и не меняет решение по Catalina из ADR-0001. Поддержка macOS GUI не заявляется.

Проверено 23.12.2026: `go get` и Windows-сборка Wails v3.1.0 с Go 1.27.5. Nightly-версии Wails не используются.

## Ограничения этапа

- Смена сервера — только после остановки шлюза.
- Совместная функциональная приёмка GUI выполнена на LG OLED65B9PLA и относится к более ранней сборке.
- Публичный стабильный релиз не выпускается до отдельного решения владельца.
