// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"fmt"
	"html"
	"strings"
)

const (
	langEN = "en"
	langRU = "ru"
)

func normalizeLang(code string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	if strings.HasPrefix(c, "ru") {
		return langRU
	}
	return langEN
}

var messages = map[string]map[string]string{
	langEN: {
		"welcome":              "<b>Nezia VPN</b>\n\nManage your VPN configurations, submit access requests, or contact support.",
		"help":                 "<b>Available Commands</b>\n/start — Main menu\n/configs — Your VPN configs\n/request — Request a new VPN config\n/support — Support tickets\n/lang — Switch language (EN/RU)\n/admin — Admin panel (admins only)\n/backup — Export encrypted backup (admins)\n/weblogin &lt;code&gt; — Confirm Web Panel login",
		"btn_configs":          "🔐 My Configs",
		"btn_apps":             "📱 VPN Apps",
		"btn_request":          "➕ Request VPN",
		"btn_support":          "💬 Support",
		"btn_lang":             "🌐 Language: EN",
		"btn_admin":            "🛡 Admin Panel",
		"btn_back":             "⬅️ Back",
		"btn_cancel":           "✖️ Cancel",
		"btn_approve":          "✅ Approve",
		"btn_reject":           "❌ Reject",
		"btn_download_conf":    "📄 Download .conf",
		"btn_open_sub":         "🔗 Delivery Page",
		"btn_new_ticket":       "📝 New Ticket",
		"btn_reply":            "↩️ Reply",
		"btn_close_ticket":     "🔒 Close Ticket",
		"btn_dev_standard":     "📱 Phone / PC (Standard)",
		"btn_dev_router":       "📡 Amnis Router (Keenetic / OpenWrt)",
		"btn_fleet":            "🖥 Fleet Status",
		"btn_admin_peers":      "🔐 Configs / Transfer",
		"btn_transfer_peer":    "↪️ Transfer to User",
		"btn_inbox_reqs":       "📥 Pending Requests (%d)",
		"btn_inbox_tickets":    "🎫 Open Tickets (%d)",
		"lang_switched":        "Language switched to <b>English</b>.",
		"cancelled":            "Action cancelled.",
		"no_configs":           "You do not have any active VPN configurations yet. Tap <b>Request VPN</b> to submit a request.",
		"configs_title":        "<b>Your VPN Configurations</b>\nSelect a configuration to get your link or .conf file:",
		"config_detail":        "<b>%s</b> (%s · %s)\nStatus: <code>%s</code>\nTraffic: ↓ %s / ↑ %s\nHandshake: %s",
		"config_sub_link":      "\n\n🔗 <b>Delivery link:</b>\n<code>%s</code>",
		"config_uri":           "\n\n🔑 <b>vpn:// key:</b>\n<code>%s</code>",
		"config_ios_warn":      "\n\n⚠️ <i>iOS note:</i> this URI contains <code>--</code>; prefer the .conf file or Delivery link on iOS.",
		"config_no_file":       "No downloadable .conf file is available for this peer.",
		"request_pick_dev":     "<b>Request a VPN Configuration</b>\nChoose your device type:",
		"request_ask_label":    "Send a short device name (e.g. <i>Work Laptop</i> or <i>Home Router</i>):",
		"request_limit":        "You have reached your maximum configuration limit (%d).",
		"request_submitted":    "✅ Your request for <b>%s</b> has been submitted. You will be notified once an administrator reviews it.",
		"request_approved":     "✅ Your VPN request <b>%s</b> has been approved!\nOpen <b>My Configs</b> or use the details below.",
		"request_rejected":     "❌ Your VPN request <b>%s</b> was declined.%s",
		"tickets_title":        "<b>Support Tickets</b>",
		"tickets_empty":        "You have no support tickets yet.",
		"ticket_ask_cat":       "Select a ticket category:",
		"ticket_ask_text":      "Describe your issue in one message:",
		"ticket_created":       "✅ Ticket <code>%s</code> created. An administrator will reply here.",
		"ticket_ask_reply":     "Send your reply message for ticket <code>%s</code>:",
		"ticket_replied":       "💬 <b>Reply on ticket %s:</b>\n%s",
		"ticket_reply_sent":    "✅ Reply sent.",
		"ticket_closed":        "🔒 Ticket <code>%s</code> has been closed.",
		"admin_denied":         "⛔ Administrator access required.",
		"admin_menu":           "<b>Nezia Admin Panel</b>\nNodes: %d total (%d online)\nPending requests: %d · Open tickets: %d",
		"fleet_empty":          "No fleet nodes registered yet.",
		"fleet_title":          "<b>Fleet Status</b>",
		"reqs_empty":           "No pending VPN requests.",
		"reqs_title":           "<b>Pending VPN Requests</b>",
		"req_card_admin":       "📥 <b>New VPN Request</b>\nUser: %s\nDevice: <b>%s</b> (%s)",
		"req_approved_admin":   "✅ Request approved. Provisioned peer <b>%s</b>.",
		"req_ask_reason":       "Send a rejection reason (or <code>-</code> to skip):",
		"req_rejected_admin":   "❌ Request rejected.",
		"otp_usage":            "Usage: <code>/weblogin &lt;6-digit-code&gt;</code>",
		"otp_not_found":        "Login code not found, expired, or already used.",
		"otp_wrong_admin":      "⛔ This login challenge belongs to a different administrator account.",
		"otp_prompt":           "🔐 <b>Web Panel Login Request</b>\n\nCode: <code>%s</code>\nIP: <code>%s</code>\nClient: <code>%s</code>\n\nConfirm ONLY if you initiated this sign-in.",
		"otp_btn_confirm":      "✅ Confirm Login",
		"otp_btn_reject":       "❌ Reject Login",
		"otp_approved":         "✅ Web Panel login approved. Return to your browser.",
		"otp_rejected":         "❌ Web Panel login rejected.",
		"alert_fleet":          "%s <b>Fleet Alert</b>\n%s",
		"alert_update":         "🆕 <b>Nezia Update Available</b>\n%s",
		"apps_title":           "<b>Recommended VPN Apps (AmneziaWG 3.1+)</b>\n<i>DefaultVPN is the #1 choice for iOS (RU App Store).</i>",
		"admin_peers_title":    "<b>VPN Configs — Select to Transfer</b>",
		"admin_peer_card":      "<b>%s</b>\nOwner: %s\nIP: <code>%s</code> · Status: <code>%s</code>",
		"transfer_ask_tgid":    "Send the recipient's numeric <b>Telegram ID</b> (the previous /sub link will be revoked automatically):",
		"transfer_invalid_id":  "❌ Invalid ID. Send a positive numeric Telegram ID.",
		"transfer_done_admin":  "✅ Config <b>%s</b> transferred to Telegram ID <code>%d</code>.",
		"transfer_notify_user": "🎁 An administrator assigned VPN config <b>%s</b> to you!\nTap below to view your key or install DefaultVPN.",
		"never":                "never",
		"err_generic":          "Something went wrong. Please try again later.",
	},
	langRU: {
		"welcome":              "<b>Nezia VPN</b>\n\nУправляйте VPN-конфигурациями, отправляйте заявки на доступ и обращайтесь в поддержку.",
		"help":                 "<b>Доступные команды</b>\n/start — Главное меню\n/configs — Мои VPN-конфиги\n/request — Запросить новый VPN\n/support — Поддержка и тикеты\n/lang — Сменить язык (RU/EN)\n/admin — Админ-панель (для админов)\n/backup — Скачать зашифрованный бэкап (админы)\n/weblogin &lt;код&gt; — Подтвердить вход в Web-панель",
		"btn_configs":          "🔐 Мои конфиги",
		"btn_apps":             "📱 Приложения VPN",
		"btn_request":          "➕ Запросить VPN",
		"btn_support":          "💬 Поддержка",
		"btn_lang":             "🌐 Язык: RU",
		"btn_admin":            "🛡 Админ-панель",
		"btn_back":             "⬅️ Назад",
		"btn_cancel":           "✖️ Отмена",
		"btn_approve":          "✅ Одобрить",
		"btn_reject":           "❌ Отклонить",
		"btn_download_conf":    "📄 Скачать .conf",
		"btn_open_sub":         "🔗 Страница подключения",
		"btn_new_ticket":       "📝 Новый тикет",
		"btn_reply":            "↩️ Ответить",
		"btn_close_ticket":     "🔒 Закрыть тикет",
		"btn_dev_standard":     "📱 Телефон / ПК (Standard)",
		"btn_dev_router":       "📡 Роутер Amnis (Keenetic / OpenWrt)",
		"btn_fleet":            "🖥 Статус флота",
		"btn_admin_peers":      "🔐 Конфиги / Передать",
		"btn_transfer_peer":    "↪️ Передать пользователю",
		"btn_inbox_reqs":       "📥 Заявки (%d)",
		"btn_inbox_tickets":    "🎫 Открытые тикеты (%d)",
		"lang_switched":        "Язык переключён на <b>Русский</b>.",
		"cancelled":            "Действие отменено.",
		"no_configs":           "У вас пока нет активных VPN-конфигураций. Нажмите <b>Запросить VPN</b>, чтобы отправить заявку.",
		"configs_title":        "<b>Ваши VPN-конфигурации</b>\nВыберите конфигурацию для получения ссылки или .conf файла:",
		"config_detail":        "<b>%s</b> (%s · %s)\nСтатус: <code>%s</code>\nТрафик: ↓ %s / ↑ %s\nHandshake: %s",
		"config_sub_link":      "\n\n🔗 <b>Ссылка подключения:</b>\n<code>%s</code>",
		"config_uri":           "\n\n🔑 <b>Ключ vpn://:</b>\n<code>%s</code>",
		"config_ios_warn":      "\n\n⚠️ <i>Для iOS:</i> URI содержит <code>--</code>; на iOS используйте .conf файл или страницу подключения.",
		"config_no_file":       "Для этого пира недоступен файл .conf.",
		"request_pick_dev":     "<b>Запрос VPN-конфигурации</b>\nВыберите тип устройства:",
		"request_ask_label":    "Отправьте короткое название устройства (например, <i>Рабочий ноутбук</i> или <i>Домашний роутер</i>):",
		"request_limit":        "Достигнут лимит конфигураций (%d).",
		"request_submitted":    "✅ Заявка на <b>%s</b> отправлена. Вы получите уведомление после решения администратора.",
		"request_approved":     "✅ Ваша заявка на VPN <b>%s</b> одобрена!\nОткройте <b>Мои конфиги</b> или используйте данные ниже.",
		"request_rejected":     "❌ Ваша заявка на VPN <b>%s</b> отклонена.%s",
		"tickets_title":        "<b>Тикеты поддержки</b>",
		"tickets_empty":        "У вас пока нет тикетов.",
		"ticket_ask_cat":       "Выберите категорию обращения:",
		"ticket_ask_text":      "Опишите проблему одним сообщением:",
		"ticket_created":       "✅ Тикет <code>%s</code> создан. Администратор ответит вам в этом чате.",
		"ticket_ask_reply":     "Отправьте ответ по тикету <code>%s</code>:",
		"ticket_replied":       "💬 <b>Ответ по тикету %s:</b>\n%s",
		"ticket_reply_sent":    "✅ Ответ отправлен.",
		"ticket_closed":        "🔒 Тикет <code>%s</code> закрыт.",
		"admin_denied":         "⛔ Требуются права администратора.",
		"admin_menu":           "<b>Админ-панель Nezia</b>\nУзлов: %d всего (%d онлайн)\nОжидают заявки: %d · Открыто тикетов: %d",
		"fleet_empty":          "Узлы флота ещё не зарегистрированы.",
		"fleet_title":          "<b>Статус флота</b>",
		"reqs_empty":           "Нет ожидающих заявок.",
		"reqs_title":           "<b>Ожидающие заявки VPN</b>",
		"req_card_admin":       "📥 <b>Новая заявка VPN</b>\nПользователь: %s\nУстройство: <b>%s</b> (%s)",
		"req_approved_admin":   "✅ Заявка одобрена. Создан пир <b>%s</b>.",
		"req_ask_reason":       "Укажите причину отклонения (или <code>-</code> без причины):",
		"req_rejected_admin":   "❌ Заявка отклонена.",
		"otp_usage":            "Использование: <code>/weblogin &lt;6-значный-код&gt;</code>",
		"otp_not_found":        "Код входа не найден, истёк или уже использован.",
		"otp_wrong_admin":      "⛔ Этот запрос входа принадлежит другой учётной записи администратора.",
		"otp_prompt":           "🔐 <b>Запрос входа в Web-панель</b>\n\nКод: <code>%s</code>\nIP: <code>%s</code>\nКлиент: <code>%s</code>\n\nПодтверждайте ТОЛЬКО если вход инициировали вы.",
		"otp_btn_confirm":      "✅ Подтвердить вход",
		"otp_btn_reject":       "❌ Отклонить",
		"otp_approved":         "✅ Вход в Web-панель подтверждён. Вернитесь в браузер.",
		"otp_rejected":         "❌ Вход в Web-панель отклонён.",
		"alert_fleet":          "%s <b>Оповещение флота</b>\n%s",
		"alert_update":         "🆕 <b>Доступно обновление Nezia</b>\n%s",
		"apps_title":           "<b>Приложения для подключения (AmneziaWG 3.1+)</b>\n<i>DefaultVPN — приоритет #1 для iOS (AmneziaVPN заблокирован в РФ App Store).</i>",
		"admin_peers_title":    "<b>VPN-конфиги — выберите для передачи</b>",
		"admin_peer_card":      "<b>%s</b>\nВладелец: %s\nIP: <code>%s</code> · Статус: <code>%s</code>",
		"transfer_ask_tgid":    "Отправьте числовой <b>Telegram ID</b> получателя (старая /sub-ссылка будет отозвана автоматически):",
		"transfer_invalid_id":  "❌ Некорректный ID. Введите положительный числовой Telegram ID.",
		"transfer_done_admin":  "✅ Конфиг <b>%s</b> передан пользователю <code>%d</code>.",
		"transfer_notify_user": "🎁 Администратор выдал вам VPN-конфиг <b>%s</b>!\nНажмите ниже, чтобы получить ключ или установить DefaultVPN.",
		"never":                "нет",
		"err_generic":          "Произошла ошибка. Попробуйте позже.",
	},
}

func tr(lang, key string, args ...any) string {
	l := normalizeLang(lang)
	tpl, ok := messages[l][key]
	if !ok {
		tpl = messages[langEN][key]
	}
	if len(args) == 0 {
		return tpl
	}
	return fmt.Sprintf(tpl, args...)
}

func esc(s string) string {
	return html.EscapeString(s)
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit && exp < 4; n /= unit {
		div *= unit
		exp++
	}
	suffixes := []string{"KiB", "MiB", "GiB", "TiB", "PiB"}
	return fmt.Sprintf("%.1f %s", float64(b)/float64(div), suffixes[exp])
}
