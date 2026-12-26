// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

func promptEngineChoice(br *bufio.Reader, p *Printer, out io.Writer, opts *BootstrapOptions, probe *LocalProbe, lang string) error {
	p.Step("%s", trText(lang, "Шаг 3: Выберите режим и движок VPN", "Step 3: Choose VPN mode and engine"))
	type modeOpt struct {
		id    string
		label string
	}
	rec := probe.RecommendedMode()
	headersMissing := !probe.HasAWGKmod && probe.KernelHeadersAvailable != nil && !*probe.KernelHeadersAvailable
	var items []modeOpt
	if len(probe.DockerVPNs) > 0 || (probe.HasDocker && opts.Role == "standalone") {
		items = append(items, modeOpt{
			id: "docker",
			label: trText(lang,
				"Nezia Lite (Safe-Merge поверх Docker AmneziaVPN) — сохраняет существующих клиентов",
				"Nezia Lite (Safe-Merge over Docker AmneziaVPN) — preserves existing clients"),
		})
	}
	if len(probe.HostVPNs) > 0 {
		items = append(items, modeOpt{
			id: "host-merge",
			label: trText(lang,
				"Host Safe-Merge — подхватить существующие конфиги ("+strings.Join(probe.HostVPNs, ", ")+")",
				"Host Safe-Merge — adopt existing host configs ("+strings.Join(probe.HostVPNs, ", ")+")"),
		})
	}
	items = append(items, modeOpt{
		id: "userspace",
		label: trText(lang,
			"Userspace AmneziaWG 3.1+ (amneziawg-go) — без заголовков ядра и без перезагрузки (~30с)",
			"Userspace AmneziaWG 3.1+ (amneziawg-go) — zero kernel headers, zero reboot (~30s)"),
	})
	kernelNote := trText(lang,
		"Native Kernel AmneziaWG 3.1+ (DKMS) — модуль ядра Linux (сборка ~2–4 мин)",
		"Native Kernel AmneziaWG 3.1+ (DKMS) — Linux kernel module (builds in ~2–4 min)")
	if headersMissing {
		kernelNote = trText(lang,
			"Native Kernel AmneziaWG 3.1+ (DKMS) — ⚠ потребует обновления ядра и перезагрузки VDS (~30–60с)",
			"Native Kernel AmneziaWG 3.1+ (DKMS) — ⚠ requires kernel upgrade & VDS reboot (~30–60s)")
	}
	items = append(items, modeOpt{id: "kernel", label: kernelNote})

	defIdx := 1
	for i, it := range items {
		tag := ""
		if it.id == rec {
			defIdx = i + 1
			tag = trText(lang, " [Рекомендуется]", " [Recommended]")
		}
		_, _ = fmt.Fprintf(out, "    [%d] %s%s\n", i+1, it.label, tag)
	}
	ans := promptLine(br, out, trText(lang, "Режим VPN", "VPN mode"), strconv.Itoa(defIdx))
	idx, err := strconv.Atoi(ans)
	if err != nil || idx < 1 || idx > len(items) {
		idx = defIdx
	}
	switch items[idx-1].id {
	case "docker":
		opts.Engine = "docker"
		opts.Lite = true
		opts.SafeMerge = true
		opts.SetupAWG = false
	case "host-merge":
		opts.Engine = "auto"
		opts.SafeMerge = true
		opts.SetupAWG = false
	case "userspace":
		opts.Engine = "userspace"
		opts.SetupAWG = true
	case "kernel":
		opts.Engine = "kernel"
		opts.SetupAWG = true
		if headersMissing {
			p.Warn("%s", trText(lang,
				fmt.Sprintf("Заголовки для текущего ядра (%s) отсутствуют в репозиториях ОС.", probe.Kernel),
				fmt.Sprintf("Headers for running kernel (%s) are missing from apt mirrors.", probe.Kernel)))
			okReboot := strings.ToLower(promptLine(br, out, trText(lang,
				"Обновить ядро и перезагрузить этот VDS сейчас (~30–60с простоя)? (y/N — при N поставим Userspace без ребута)",
				"Upgrade kernel and reboot this VDS now (~30–60s downtime)? (y/N — N switches to Userspace without reboot)"), "n"))
			if okReboot == "y" || okReboot == "yes" || okReboot == "д" || okReboot == "да" {
				opts.UpgradeKernel = true
			} else {
				opts.Engine = "userspace"
				p.OK("%s", trText(lang, "Переключено на Userspace (amneziawg-go) без перезагрузки.", "Switched to Userspace (amneziawg-go) with zero reboot."))
			}
		}
	}
	return nil
}

func printProbeSummary(p *Printer, probe *LocalProbe, lang string) {
	p.Banner(
		trText(lang, "Интерактивная установка Nezia 2.0", "Nezia 2.0 Interactive Installer"),
		trText(lang, "Разведка сервера завершена", "Local server inspection complete"),
	)
	p.KV("OS", probe.OS)
	kInfo := probe.Kernel
	if probe.KernelHeadersAvailable != nil && !*probe.KernelHeadersAvailable && !probe.HasAWGKmod {
		kInfo += trText(lang, " (⚠ заголовки ядра недоступны в apt)", " (⚠ kernel headers unavailable in apt)")
	}
	p.KV(trText(lang, "Ядро", "Kernel"), kInfo)
	p.KV("RAM / Swap", fmt.Sprintf("%d MB / %d MB", probe.RAMMB, probe.SwapMB))
	if probe.PublicIP != "" {
		p.KV("IP / SSH", fmt.Sprintf("%s (port %d)", probe.PublicIP, probe.SSHPort))
	}
	if len(probe.DockerVPNs) > 0 {
		p.KV("Docker VPN", strings.Join(probe.DockerVPNs, ", "))
	}
	if len(probe.HostVPNs) > 0 {
		p.KV("Host VPN", strings.Join(probe.HostVPNs, ", "))
	}
	if probe.HasLegacyVPN {
		p.Warn("%s", trText(lang,
			"Обнаружен устаревший AWG < 3.1 / WireGuard (риск DPI). Nezia бережно подхватит клиентов и поможет без обрыва перейти на AWG 3.1+ в панели.",
			"Legacy AWG < 3.1 / WireGuard detected (DPI risk). Nezia will adopt safely and guide zero-downtime migration to AWG 3.1+ inside the panel."))
	}
	if probe.XrayOnly {
		p.Warn("%s", trText(lang,
			"Найден только Xray (без VPN-шлюза на хосте): после установки открывайте панель через SSH-туннель или укажите домен HTTPS.",
			"Xray-only detected (no host VPN gateway IP): open the panel via SSH tunnel or configure an HTTPS domain."))
	}
}
