// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/dataplane/agentv1"
)

// ApplyBaselineD47 applies safe host-level D-47 hardening with default options.
func ApplyBaselineD47(ctx context.Context, dockerSafe bool, log *slog.Logger) []string {
	return ApplyBaselineD47WithOptions(ctx, &D47Options{DockerSafe: dockerSafe}, log)
}

// ApplyBaselineD47WithOptions applies persistent D-47 hardening (sysctl baseline, journald cap,
// persistent CVE-2026-98432 input+forward nftables table, fail-closed default-deny input on
// clean non-Docker VDS hosts, low-RAM 1G swapfile, and Fail2Ban).
func ApplyBaselineD47WithOptions(ctx context.Context, opts *D47Options, log *slog.Logger) []string {
	if opts == nil {
		opts = &D47Options{}
	}
	applied := applyD47SysctlAndJournald(ctx)

	nftDoc := RenderD47NFT()
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(nftDoc)
	if err := cmd.Run(); err == nil {
		persistNFTAndBootRestore(ctx, d47NFTPath, nftDoc)
		if opts.DockerSafe {
			applied = append(applied, "nft:d47-docker-safe")
		} else {
			applied = append(applied, "nft:d47-cve-2026-98432")
		}
	} else if log != nil {
		log.Warn("d47 nftables baseline skipped", "docker_safe", opts.DockerSafe, "error", err)
	}

	if !opts.DockerSafe && !hasBin("docker") && hasBin("nft") {
		sshPorts := CollectSSHPorts(ctx)
		udpPorts := append(collectLocalVPNPorts(), opts.ExtraUDPPorts...)
		inCfg := &InputFirewallConfig{
			SSHPorts:  sshPorts,
			UDPPorts:  udpPorts,
			TCPPorts:  opts.ExtraTCPPorts,
			PortACLs:  opts.PortACLs,
			AllowHTTP: strings.TrimSpace(opts.PublicDomain) != "",
			HasMTLS:   opts.HasMTLS,
		}
		if inDoc, err := RenderDefaultDenyInputNFT(inCfg); err == nil {
			inCmd := exec.CommandContext(ctx, "nft", "-f", "-")
			inCmd.Stdin = strings.NewReader(inDoc)
			if runErr := inCmd.Run(); runErr == nil {
				persistNFTAndBootRestore(ctx, inputNFTPath, inDoc)
				applied = append(applied, "nft:default-deny-input")
			} else if log != nil {
				log.Warn("d47 default-deny input skipped", "error", runErr)
			}
		} else if log != nil {
			log.Warn("d47 default-deny input refused (fail-closed)", "reason", err)
		}
	}

	if ok, reason := ensureLowRAMSwap(ctx, log); ok {
		applied = append(applied, "swap:1G")
	} else if reason != "" {
		applied = append(applied, "swap:err("+reason+")")
	}
	if ok, reason := ensureFail2ban(ctx, log); ok {
		applied = append(applied, "fail2ban:active")
	} else if reason != "" {
		applied = append(applied, "fail2ban:err("+reason+")")
	}
	return applied
}

func ensureLowRAMSwap(ctx context.Context, log *slog.Logger) (enabled bool, errMsg string) {
	var sa agentv1.SystemAudit
	fillHostResources(&sa)
	if sa.RAMTotalMB == 0 || sa.RAMTotalMB > 1024 || sa.SwapTotalMB > 0 {
		return false, ""
	}
	if sa.DiskFreeGB < 3.0 {
		return false, "low-disk"
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	created := false
	if _, err := os.Stat("/swapfile"); os.IsNotExist(err) {
		if err := exec.CommandContext(cctx, "fallocate", "-l", "1G", "/swapfile").Run(); err != nil {
			if ddErr := runShortErr(exec.CommandContext(cctx, "dd", "if=/dev/zero", "of=/swapfile", "bs=1M", "count=1024", "status=none")); ddErr != "" {
				if log != nil {
					log.Warn("low-ram swapfile allocation failed", "error", ddErr)
				}
				return false, ddErr
			}
		}
		_ = os.Chmod("/swapfile", 0o600)
		if mkErr := runShortErr(exec.CommandContext(cctx, "mkswap", "/swapfile")); mkErr != "" {
			_ = os.Remove("/swapfile")
			return false, mkErr
		}
		created = true
	}
	if swErr := runShortErr(exec.CommandContext(cctx, "swapon", "/swapfile")); swErr != "" {
		if created {
			_ = os.Remove("/swapfile")
		}
		if log != nil {
			log.Warn("low-ram swapon failed", "error", swErr)
		}
		return false, swErr
	}
	if fstab, err := os.ReadFile("/etc/fstab"); err == nil && !strings.Contains(string(fstab), "/swapfile") {
		if f, openErr := os.OpenFile("/etc/fstab", os.O_APPEND|os.O_WRONLY, 0o644); openErr == nil {
			_, _ = f.WriteString("\n/swapfile none swap sw 0 0\n")
			_ = f.Close()
		}
	}
	return true, ""
}

func ensureFail2ban(ctx context.Context, log *slog.Logger) (enabled bool, errMsg string) {
	if exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "fail2ban").Run() == nil {
		return false, ""
	}
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if _, err := exec.LookPath("fail2ban-client"); err != nil {
		switch {
		case hasBin("apt-get"):
			_ = exec.CommandContext(cctx, "apt-get", "update", "-qq").Run()
			icmd := exec.CommandContext(cctx, "apt-get", "install", "-y", "-qq", "fail2ban")
			icmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
			if iErr := runShortErr(icmd); iErr != "" {
				if log != nil {
					log.Warn("fail2ban install failed", "error", iErr)
				}
				return false, iErr
			}
		case hasBin("dnf"):
			if iErr := runShortErr(exec.CommandContext(cctx, "dnf", "install", "-y", "-q", "fail2ban")); iErr != "" {
				return false, iErr
			}
		default:
			return false, "no-pkg-mgr"
		}
	}
	if stErr := runShortErr(exec.CommandContext(cctx, "systemctl", "enable", "--now", "fail2ban")); stErr != "" {
		if log != nil {
			log.Warn("fail2ban start failed", "error", stErr)
		}
		return false, stErr
	}
	return true, ""
}

func runShortErr(cmd *exec.Cmd) string {
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(out.String())
	if msg == "" {
		msg = err.Error()
	}
	msg = strings.ReplaceAll(msg, "\n", " ")
	msg = strings.ReplaceAll(msg, ";", " ")
	msg = strings.ReplaceAll(msg, ",", " ")
	if len(msg) > 90 {
		msg = msg[len(msg)-90:]
	}
	return msg
}

func hasBin(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}
