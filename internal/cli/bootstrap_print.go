// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/skip2/go-qrcode"

	"github.com/NeziaProject/nezia/internal/core/vpn"
)

func formatSSHTunnelCmd(probe *LocalProbe) string {
	host := ""
	port := 22
	if probe != nil {
		host = probe.PublicIP
		if probe.SSHPort > 0 {
			port = probe.SSHPort
		}
	}
	return formatSSHTunnelCmdFor(host, port, defaultLoopback)
}

func printTerminalQR(out io.Writer, title, payload string) {
	qr, err := qrcode.New(payload, qrcode.Low)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(out, "\n  %s\n%s\n", title, qr.ToSmallString(false))
}

func printDay1Handoff(out io.Writer, opts *BootstrapOptions, probe *LocalProbe, setupTok string, peerInfo *day1PeerInfo, adminCreated, rebootQueued bool) {
	p := NewPrinter(out)
	lang := detectDefaultLang(opts.Lang)
	if rebootQueued {
		p.Banner(
			trText(lang, "Ядро обновлено — перезагрузка VDS", "Kernel Upgraded — Rebooting VDS"),
			trText(lang, "После перезагрузки nezia-agent автоматически соберёт DKMS и поднимет AWG 3.1+", "After reboot, nezia-agent will automatically build DKMS and start AWG 3.1+"),
		)
		p.KV(trText(lang, "SSH-туннель", "SSH Tunnel"), formatSSHTunnelCmd(probe))
		if !adminCreated && setupTok != "" {
			p.KV("Setup URL", "http://"+defaultLoopback+"/setup?token="+setupTok)
		}
		return
	}

	p.Banner(
		trText(lang, "Готово! Подключение без ssh -L", "Ready! Zero-SSH Day-1 Access"),
		trText(lang, "Сохраните ключ и откройте Web-панель", "Save your key and open the Web Panel"),
	)

	webURL := ""
	switch {
	case opts.Domain != "":
		webURL = "https://" + opts.Domain
	case peerInfo != nil && peerInfo.Gateway != "":
		webURL = "https://" + peerInfo.Gateway
	case opts.VPNAddr != "":
		h, _, _ := strings.Cut(opts.VPNAddr, ":")
		if h != "" {
			webURL = "https://" + h
		}
	}
	openURL := webURL
	if openURL != "" && !adminCreated && setupTok != "" {
		openURL += "/setup?token=" + setupTok
	}

	if peerInfo != nil {
		p.KV(trText(lang, "Конфиг (.conf)", "Config (.conf)"), peerInfo.ConfPath)
		p.KV("VPN URI", peerInfo.VPNURI)
		if len(peerInfo.VPNURI) <= vpn.MaxSingleQRBytes {
			printTerminalQR(out, trText(lang, "Шаг 1) Отсканируйте или импортируйте vpn:// в DefaultVPN / AmneziaVPN и включите VPN:", "Step 1) Scan or import vpn:// in DefaultVPN / AmneziaVPN and turn VPN on:"), peerInfo.VPNURI)
		} else {
			p.OK("%s", trText(lang,
				"Шаг 1) Скопируйте строку VPN URI выше (или `cat "+peerInfo.ConfPath+"`), импортируйте в DefaultVPN / AmneziaVPN и включите VPN (RFC 9000 QUIC I1 ~1.2 КБ превышает 1 QR; 2-частевой Multi-QR доступен в Web-панели)",
				"Step 1) Copy the VPN URI above (or `cat "+peerInfo.ConfPath+"`), import into DefaultVPN / AmneziaVPN, and turn VPN on (RFC 9000 QUIC I1 ~1.2 KB exceeds 1 QR; 2-part Multi-QR is inside WebUI)"))
		}
	} else if opts.Lite || opts.SafeMerge {
		p.Warn("%s", trText(lang,
			"Режим Safe-Merge / Nezia Lite: ваши существующие клиенты VPN сохранены.",
			"Safe-Merge / Nezia Lite mode: your existing VPN clients were preserved."))
		if openURL != "" {
			_, _ = fmt.Fprintf(out, "  %s\n", trText(lang, "1. Сначала подключитесь к вашему существующему VPN на этот сервер.", "1. Connect to your existing VPN on this server first."))
			_, _ = fmt.Fprintf(out, "  %s %s\n", trText(lang, "2. Затем откройте панель в браузере:", "2. Then open the panel in your browser:"), openURL)
			_, _ = fmt.Fprintf(out, "  %s\n", trText(lang, "   (Без активного VPN используйте резервный SSH-туннель ниже.)", "   (Without VPN active, use the emergency SSH tunnel below.)"))
		} else {
			_, _ = fmt.Fprintf(out, "  %s\n", trText(lang,
				"Для Xray-only нет локального VPN-шлюза — откройте панель через SSH-туннель ниже (или укажите --domain / добавьте AWG 3.1+ в панели).",
				"Xray-only has no local VPN gateway IP — open the panel via the SSH tunnel below (or pass --domain / deploy AWG 3.1+ inside the panel)."))
		}
	}

	if openURL != "" {
		p.KV(trText(lang, "Web-панель", "Web Panel"), openURL)
		if opts.Domain == "" {
			gwHost := ""
			if peerInfo != nil && peerInfo.Gateway != "" {
				gwHost = peerInfo.Gateway
			} else if _, h := formatVPNWebURL(opts.VPNAddr); h != "" {
				gwHost = h
			}
			p.OK("%s", trText(lang,
				"Шаг 2) С включённым VPN откройте "+openURL+" в браузере и примите самоподписанный сертификат"+func() string {
					if gwHost != "" {
						return " (если в приложении включён Split Tunneling — добавьте " + gwHost + " в VPN)."
					}
					return "."
				}(),
				"Step 2) With VPN connected, open "+openURL+" in your browser and accept the self-signed certificate"+func() string {
					if gwHost != "" {
						return " (if client Split Tunneling is enabled, add " + gwHost + " to VPN)."
					}
					return "."
				}()))
		}
		printTerminalQR(out, trText(lang, "QR Web-панели (откройте после подключения к VPN):", "Web Panel QR (open after connecting to VPN):"), openURL)
	}
	if adminCreated {
		p.KV(trText(lang, "Логин админа", "Admin User"), opts.AdminUser)
	}
	p.KV(trText(lang, "Без VPN (SSH)", "Without VPN (SSH)"), formatSSHTunnelCmd(probe))
	if !adminCreated && setupTok != "" {
		p.KV("Setup URL (SSH)", "http://"+defaultLoopback+"/setup?token="+setupTok)
	} else {
		p.KV(trText(lang, "Затем откройте", "Then open"), "http://"+defaultLoopback)
	}
	p.KV(trText(lang, "Новый токен", "Fresh Token"), "nezia setup-token")
	p.KV(trText(lang, "Статус и доступ", "Status & Access"), "nezia status")
	if probe != nil && probe.CandidateKernel != "" && !rebootQueued {
		p.Warn("%s", trText(lang,
			fmt.Sprintf("Доступно более новое ядро ОС (%s вместо %s) — рекомендуется `apt-get upgrade -y && reboot`", probe.CandidateKernel, probe.Kernel),
			fmt.Sprintf("Newer OS kernel available (%s vs running %s) — consider `apt-get upgrade -y && reboot`", probe.CandidateKernel, probe.Kernel)))
	}
}
