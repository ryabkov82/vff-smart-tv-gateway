# Сторонние компоненты

Собственный код распространяется по Apache-2.0. Сторонние лицензии сохраняются.

| Компонент | Роль в Windows MVP | Лицензия | Pin |
|---|---|---|---|
| Xray-core | Windows: управляемый дочерний процесс. Android: встроенное ядро через gomobile | MPL-2.0 | `v26.12.22`, commit `cb0b20ee851d7fd68a903756b0c6ae3cd6486349` |
| github.com/miekg/dns | Разбор и ответы DNS | BSD-3-Clause | `v1.1.62` |
| github.com/wailsapp/wails/v3 | Windows GUI | MIT | `v3.1.0` |
| github.com/go-ole/go-ole | Windows COM для Wails | MIT | `v1.3.0` |
| github.com/coder/websocket | Транспорт Wails | ISC | `v1.8.14` |
| github.com/ebitengine/purego | Транзитивная зависимость Wails | Apache-2.0 | `v0.11.1` |
| golang.org/x/sys | Windows ACL и GUI runtime | BSD-3-Clause | `v0.48.0` |
| Go standard library | Runtime приложения | BSD-3-Clause | Go 1.27.5 |
| Mozilla CA bundle | Проверка TLS подписки и diagnose | MPL-2.0 | bundle from curl.se |

`miekg/dns` закреплён на `v1.1.62`, потому что эта линия собирается Go 1.19+ и не закрывает будущую Catalina-сборку приложения. Более новые версии требуют Go 1.25 и для Catalina не подходят.

Wails входит только в `gateway-gui.exe`. CLI `gateway.exe` его не использует. Для GUI на компьютере пользователя нужен Microsoft Edge WebView2 Runtime.

Поставка Xray использует неизменённый официальный бинарник. Исходники Xray в этот репозиторий не входят. При распространении пакета нужно сохранить NOTICE и тексты лицензий из каталога `licenses/`.

Hysteria Core в Windows MVP не входит: Hysteria2 обслуживает Xray `v26.12.22`.
