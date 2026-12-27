// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func trText(lang, ru, en string) string {
	if lang == "ru" {
		return ru
	}
	return en
}

func detectDefaultLang(flagLang string) string {
	l := strings.ToLower(strings.TrimSpace(flagLang))
	if l == "ru" || l == "en" {
		return l
	}
	for _, env := range []string{"LC_ALL", "LANG"} {
		if strings.HasPrefix(strings.ToLower(os.Getenv(env)), "ru") {
			return "ru"
		}
	}
	return "en"
}

func isInteractiveInput(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && (info.Mode()&os.ModeCharDevice != 0)
}

func promptLine(br *bufio.Reader, out io.Writer, label, def string) string {
	if def != "" {
		_, _ = fmt.Fprintf(out, "  %s [%s]: ", label, def)
	} else {
		_, _ = fmt.Fprintf(out, "  %s: ", label)
	}
	line, err := br.ReadString('\n')
	if err != nil && line == "" {
		return def
	}
	ans := strings.TrimSpace(line)
	if ans == "" {
		return def
	}
	return ans
}

func runInteractiveWizard(opts *BootstrapOptions, probe *LocalProbe, in io.Reader, out io.Writer) error {
	br := bufio.NewReader(in)
	p := NewPrinter(out)

	if opts.Lang == "" {
		defChoice := "2"
		if detectDefaultLang("") == "ru" {
			defChoice = "1"
		}
		_, _ = fmt.Fprintln(out, "\n  Language / Язык:")
		_, _ = fmt.Fprintln(out, "    [1] Русский")
		_, _ = fmt.Fprintln(out, "    [2] English")
		if promptLine(br, out, "Choice / Выбор", defChoice) == "1" {
			opts.Lang = "ru"
		} else {
			opts.Lang = "en"
		}
	}
	lang := detectDefaultLang(opts.Lang)
	opts.Lang = lang

	printProbeSummary(p, probe, lang)

	// Step 1: Full Control Plane vs Agent-Only.
	p.Step("%s", trText(lang, "Шаг 1: Что устанавливаем на этот сервер?", "Step 1: What are we installing on this server?"))
	_, _ = fmt.Fprintf(out, "    [1] %s\n", trText(lang,
		"Полный сервер: Панель управления + VPN (основной сервер с WebUI и Telegram-ботом)",
		"Full Server: Control Plane + VPN (standalone/main server with WebUI & Telegram Bot)"))
	_, _ = fmt.Fprintf(out, "    [2] %s\n", trText(lang,
		"Только агент (подключить этот VDS к уже существующей панели Nezia на другом сервере)",
		"Agent-Only (connect this VDS to an existing Nezia Control Plane on another server)"))
	if promptLine(br, out, trText(lang, "Ваш выбор", "Choice"), "1") == "2" {
		opts.AgentOnly = true
		opts.CPURL = promptLine(br, out, trText(lang, "URL панели Control Plane (например https://198.51.100.1:8443)", "Control Plane URL (e.g. https://198.51.100.1:8443)"), opts.CPURL)
		opts.Token = promptLine(br, out, trText(lang, "Токен агента NEZIA_AGENT_TOKEN из WebUI", "NEZIA_AGENT_TOKEN from WebUI"), opts.Token)
		if strings.TrimSpace(opts.CPURL) == "" || strings.TrimSpace(opts.Token) == "" {
			return errors.New(trText(lang, "для режима Agent-Only обязательны URL панели и токен", "Control Plane URL and token are required for Agent-Only mode"))
		}
		return nil
	}

	// Step 2: Role with plain-language RU<->NL guidance.
	p.Step("%s", trText(lang, "Шаг 2: Роль этого сервера (для новичков выбирайте [1])", "Step 2: Server role (choose [1] if unsure)"))
	_, _ = fmt.Fprintf(out, "    [1] %s\n", trText(lang,
		"Обычный VPN-сервер (standalone) — один сервер для всех устройств. Проще всего.",
		"Standard VPN Server (standalone) — single server for all devices. Simplest option."))
	_, _ = fmt.Fprintf(out, "    [2] %s\n", trText(lang,
		"Зарубежный выходной сервер (exit) — для связки RU→NL. Ставьте панель сюда, а RU-мост добавите в WebUI.",
		"Foreign Exit Server (exit) — for a 2-server bridge. Put Control Plane here, then add your entry/relay in WebUI."))
	_, _ = fmt.Fprintf(out, "    [3] %s\n", trText(lang,
		"Входной сервер с умным сплитом (entry) — RU-сторона связки (RU сайты напрямую, остальные через Exit в WebUI).",
		"Smart Entry Server (entry) — front node with split routing (local traffic direct, rest via Exit added in WebUI)."))
	_, _ = fmt.Fprintf(out, "    [4] %s\n", trText(lang,
		"Прозрачный L4-мост (relay) — простая пересылка UDP на ваш Exit-сервер (без VPN на этом хосте).",
		"Transparent L4 Bridge (relay) — forwards UDP traffic directly to your Exit server (no VPN engine here)."))
	switch promptLine(br, out, trText(lang, "Роль сервера", "Server role"), "1") {
	case "2":
		opts.Role = "exit"
	case "3":
		opts.Role = "entry"
	case "4":
		opts.Role = "relay"
	default:
		opts.Role = "standalone"
	}

	// Step 3: Dataplane mode / engine matrix filtered by probe.
	if opts.Role != "relay" {
		if err := promptEngineChoice(br, p, out, opts, probe, lang); err != nil {
			return err
		}
	}

	// Step 4: AWG 3.1+ port & CPS mimicry when deploying fresh VPN.
	if opts.SetupAWG {
		defPort := strconv.Itoa(vpn.RandomAWGPort(nil))
		portStr := promptLine(br, out, trText(lang,
			"UDP-порт AmneziaWG 3.1+ (443 для QUIC или случайный 1024–65535 для DTLS/STUN)",
			"AmneziaWG 3.1+ UDP port (443 for QUIC or random 1024–65535 for DTLS/STUN)"), defPort)
		if pv, err := strconv.Atoi(portStr); err == nil && (pv == 443 || (pv >= 1024 && pv <= 65535)) {
			opts.Port = pv
		} else {
			opts.Port, _ = strconv.Atoi(defPort)
		}
		recPreset := vpn.RecommendCPSPresetForPort(opts.Port)
		defCPS := "1"
		_, _ = fmt.Fprintf(out, "  %s\n", trText(lang,
			"Мимикрия CPS I1 (UDP 443 → QUIC 1200+ Б; высокий порт → DTLS/STUN):",
			"CPS I1 packet mimicry (UDP 443 → QUIC 1200+ B; random high port → DTLS/STUN):"))
		_, _ = fmt.Fprintf(out, "    [1] Auto (%s, %s)  [2] QUIC v1  [3] DTLS 1.2  [4] STUN  [5] DNS  [6] %s\n",
			strings.ToUpper(string(recPreset)), trText(lang, "рекомендуется", "recommended"), trText(lang, "без I1", "none"))
		switch promptLine(br, out, "CPS I1", defCPS) {
		case "2":
			opts.I1 = "quic"
		case "3":
			opts.I1 = "dtls"
		case "4":
			opts.I1 = "stun"
		case "5":
			opts.I1 = "dns"
		case "6":
			opts.I1 = "none"
		default:
			opts.I1 = "auto"
		}
	}

	hardenAns := strings.ToLower(promptLine(br, out, trText(lang, "Включить базовую защиту хоста D-47 (BBR, Swap, Fail2Ban)? (y/n)", "Enable baseline D-47 host hardening (BBR, Swap, Fail2Ban)? (y/n)"), "y"))
	opts.Harden = hardenAns == "y" || hardenAns == "yes" || hardenAns == "д" || hardenAns == "да"

	opts.Domain = promptLine(br, out, trText(lang, "Домен для HTTPS (Enter — пропустить, вход только по VPN)", "Public HTTPS domain (Enter to skip — VPN-only panel)"), opts.Domain)
	if !probe.HasNezia {
		adminUser := promptLine(br, out, trText(lang, "Логин администратора WebUI (Enter — настроить позже через /setup)", "WebUI admin username (Enter to configure later via /setup)"), "")
		if adminUser != "" {
			opts.AdminUser = adminUser
			opts.AdminPass = promptLine(br, out, trText(lang, "Пароль администратора (минимум 8 символов)", "Admin password (min 8 chars)"), "")
		}
	}
	return nil
}
