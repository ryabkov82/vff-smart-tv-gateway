package app

import (
	"errors"
	"net"
	"strings"
)

func UserError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "subscription url must be https"):
		return "URL подписки должен начинаться с https://"
	case strings.Contains(low, "subscription fetch failed"):
		return "Не удалось загрузить подписку. Проверьте сеть и URL."
	case strings.Contains(low, "subscription http 404"):
		return "Сервер подписки отклонил запрос. Проверьте URL или лимит устройств."
	case strings.Contains(low, "device limit"):
		return "Достигнут лимит устройств подписки."
	case strings.Contains(low, "hwid"):
		return "Не удалось подтвердить устройство для подписки."
	case strings.Contains(low, "pinned xray binary not found"):
		return "Не найдено закреплённое ядро Xray. Положите xray.exe рядом с программой."
	case strings.Contains(low, "hash mismatch"):
		return "Проверка SHA-256 ядра Xray не пройдена."
	case strings.Contains(low, "subscription cache missing"), strings.Contains(low, "импортируйте подписку"):
		return "Сначала импортируйте подписку."
	case strings.Contains(low, "no supported profile"):
		return "Выберите поддерживаемый VPN-сервер."
	case strings.Contains(low, "lan interface unavailable"), strings.Contains(low, "dns listener unavailable"), strings.Contains(low, "sni listener unavailable"):
		return "LAN-интерфейс или слушатели шлюза недоступны. Шлюз остановлен."
	case strings.Contains(low, "lan_ip"):
		return "Укажите LAN IPv4-адрес этого компьютера."
	case strings.Contains(low, "tv_ips"), strings.Contains(low, "tv ip"):
		return "Укажите IP хотя бы одного телевизора."
	case strings.Contains(low, "upstream_dns"):
		return "Укажите штатный DNS, обычно адрес роутера."
	case strings.Contains(low, "port busy"):
		return "Порт уже занят: " + portBusyDetail(msg) + ". Закройте программу, которая его использует."
	case isPermissionError(err, low):
		return "Недостаточно прав для портов DNS и HTTPS. Запустите приложение от имени администратора. Firewall не отключайте."
	case strings.Contains(low, "dns start failed"):
		return "Не удалось запустить DNS-сервер. Проверьте LAN IP, права и занятость порта 53."
	case strings.Contains(low, "sni start failed"):
		return "Не удалось запустить SNI-прокси. Проверьте LAN IP, права и занятость порта 443."
	case strings.Contains(low, "xray socks is not ready"):
		return "VPN-ядро не запустилось."
	default:
		return sanitizeUserMessage(msg)
	}
}

func isPermissionError(err error, low string) bool {
	if strings.Contains(low, "access is denied") || strings.Contains(low, "permission denied") || strings.Contains(low, "forbidden by its access permissions") || strings.Contains(low, "a required privilege") {
		return true
	}
	var op *net.OpError
	if errors.As(err, &op) {
		return isPermissionError(op.Err, strings.ToLower(op.Err.Error()))
	}
	return false
}

func portBusyDetail(msg string) string {
	if i := strings.Index(msg, "port busy:"); i >= 0 {
		return strings.TrimSpace(msg[i+len("port busy:"):])
	}
	return "проверьте DNS 53 и HTTPS 443"
}

func sanitizeUserMessage(msg string) string {
	msg = strings.ReplaceAll(msg, "\n", " ")
	for {
		i := strings.Index(strings.ToLower(msg), "https://")
		if i < 0 {
			break
		}
		rest := msg[i+8:]
		end := len(rest)
		for j, r := range rest {
			if r == ' ' || r == '"' || r == '\'' {
				end = j
				break
			}
		}
		msg = msg[:i] + "<url>" + rest[end:]
	}
	if len(msg) > 240 {
		msg = msg[:240]
	}
	return msg
}
