// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"fmt"
	"strings"
)

// Pinned tested upstream refs and Go toolchain SHA-256 checksums (H-09, overridable via env).
const (
	PinnedAWGToolsRef   = "v3.1.20260812"
	PinnedAWGKmodRef    = "v3.1.20261113"
	PinnedAWGGoRef      = "v3.1.20261221"
	PinnedGoVersion     = "go1.27.5"
	PinnedGoSHA256AMD64 = "174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91"
	PinnedGoSHA256ARM64 = "6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb"
)

func writeKernelInstallScript(b *strings.Builder, upgradeKernelAndReboot bool) {
	b.WriteString("if ! command -v awg >/dev/null 2>&1 || ! modprobe amneziawg 2>/dev/null; then\n")
	b.WriteString("  if [ \"$(awk '/MemTotal:/ {print int($2/1024)}' /proc/meminfo 2>/dev/null || echo 2048)\" -le 1536 ] && [ \"$(awk '/SwapTotal:/ {print int($2/1024)}' /proc/meminfo 2>/dev/null || echo 1)\" -eq 0 ] && [ ! -f /swapfile ]; then\n")
	b.WriteString("    echo '==> Adding 1G swapfile for low-RAM DKMS build...'\n")
	b.WriteString("    (fallocate -l 1G /swapfile || dd if=/dev/zero of=/swapfile bs=1M count=1024 status=none) && chmod 600 /swapfile && mkswap /swapfile >/dev/null && swapon /swapfile || true\n")
	b.WriteString("  fi\n")
	b.WriteString("  echo '==> Installing native amneziawg-tools and amneziawg DKMS module...'\n")
	b.WriteString("  export DEBIAN_FRONTEND=noninteractive\n")
	b.WriteString("  apt-get update -qq\n")
	b.WriteString("  if [ ! -d \"/lib/modules/$(uname -r)/build\" ] && ! apt-cache show \"linux-headers-$(uname -r)\" >/dev/null 2>&1; then\n")
	if upgradeKernelAndReboot {
		b.WriteString("    echo '==> Running kernel headers unavailable; installing latest kernel image & headers (user-approved)...'\n")
		b.WriteString("    ARCH=$(dpkg --print-architecture 2>/dev/null || echo amd64)\n")
		b.WriteString("    apt-get install -y -qq \"linux-image-${ARCH}\" \"linux-headers-${ARCH}\"\n")
		b.WriteString("    echo 'NEZIA_REBOOT_REQUIRED: kernel upgraded, rebooting into new kernel to build DKMS.'\n")
		fmt.Fprintf(b, "    exit %d\n", AWGSetupRebootExitCode)
	} else {
		b.WriteString("    echo 'Kernel headers for running kernel are unavailable in apt repositories. Either choose Userspace (amneziawg-go, no reboot) or approve Kernel Upgrade + Reboot.'\n")
		b.WriteString("    exit 1\n")
	}
	b.WriteString("  fi\n")
	b.WriteString("  if [ -d \"/lib/modules/$(uname -r)/build\" ]; then\n")
	b.WriteString("    apt-get install -y -qq dkms build-essential git pkg-config iproute2 nftables iptables\n")
	b.WriteString("  else\n")
	b.WriteString("    apt-get install -y -qq \"linux-headers-$(uname -r)\" dkms build-essential git pkg-config iproute2 nftables iptables\n")
	b.WriteString("  fi\n")
	b.WriteString("  if ! command -v awg >/dev/null 2>&1; then\n")
	fmt.Fprintf(b, "    AWG_TOOLS_REF=\"${NEZIA_AWG_TOOLS_REF:-%s}\"\n", PinnedAWGToolsRef)
	b.WriteString("    rm -rf /tmp/awg-tools && git clone --depth 1 --branch \"${AWG_TOOLS_REF}\" https://github.com/amnezia-vpn/amneziawg-tools.git /tmp/awg-tools\n")
	b.WriteString("    make -C /tmp/awg-tools/src WITH_WGQUICK=yes WITH_SYSTEMDUNITS=yes -j\"$(nproc)\" && make -C /tmp/awg-tools/src WITH_WGQUICK=yes WITH_SYSTEMDUNITS=yes install\n")
	b.WriteString("    rm -rf /tmp/awg-tools\n")
	b.WriteString("  fi\n")
	b.WriteString("  if ! modprobe amneziawg 2>/dev/null; then\n")
	fmt.Fprintf(b, "    AWG_KMOD_REF=\"${NEZIA_AWG_KMOD_REF:-%s}\"\n", PinnedAWGKmodRef)
	b.WriteString("    rm -rf /tmp/awg-kmod && git clone --depth 1 --branch \"${AWG_KMOD_REF}\" https://github.com/amnezia-vpn/amneziawg-linux-kernel-module.git /tmp/awg-kmod\n")
	b.WriteString("    mkdir -p /usr/src/amneziawg-1.0.0 && cp -r /tmp/awg-kmod/src/* /usr/src/amneziawg-1.0.0/\n")
	b.WriteString("    ln -sfn \"/lib/modules/$(uname -r)/build\" /usr/src/amneziawg-1.0.0/kernel\n")
	b.WriteString("    dkms remove -m amneziawg -v 1.0.0 --all 2>/dev/null || true\n")
	b.WriteString("    dkms add -m amneziawg -v 1.0.0 && dkms build -m amneziawg -v 1.0.0 && dkms install -m amneziawg -v 1.0.0\n")
	b.WriteString("    rm -rf /tmp/awg-kmod\n")
	b.WriteString("    modprobe amneziawg\n")
	b.WriteString("  fi\n")
	b.WriteString("fi\n")
	b.WriteString("rm -f /etc/systemd/system/awg-quick@.service.d/nezia-userspace.conf 2>/dev/null || true\n")
	b.WriteString("systemctl daemon-reload 2>/dev/null || true\n")
}

func writeUserspaceInstallScript(b *strings.Builder) {
	b.WriteString("echo '==> Installing AmneziaWG 3.1+ Userspace (amneziawg-go, zero kernel headers, zero reboot)...'\n")
	b.WriteString("export DEBIAN_FRONTEND=noninteractive\n")
	b.WriteString("if [ ! -c /dev/net/tun ]; then\n")
	b.WriteString("  modprobe tun 2>/dev/null || true\n")
	b.WriteString("  [ -c /dev/net/tun ] || { echo '/dev/net/tun is unavailable on this host'; exit 1; }\n")
	b.WriteString("fi\n")
	b.WriteString("if ! command -v awg >/dev/null 2>&1 || ! command -v amneziawg-go >/dev/null 2>&1; then\n")
	b.WriteString("  if [ \"$(awk '/MemTotal:/ {print int($2/1024)}' /proc/meminfo 2>/dev/null || echo 2048)\" -le 1536 ] && [ \"$(awk '/SwapTotal:/ {print int($2/1024)}' /proc/meminfo 2>/dev/null || echo 1)\" -eq 0 ] && [ ! -f /swapfile ]; then\n")
	b.WriteString("    echo '==> Adding 1G swapfile for low-RAM userspace build...'\n")
	b.WriteString("    (fallocate -l 1G /swapfile || dd if=/dev/zero of=/swapfile bs=1M count=1024 status=none) && chmod 600 /swapfile && mkswap /swapfile >/dev/null && swapon /swapfile || true\n")
	b.WriteString("  fi\n")
	b.WriteString("  apt-get update -qq\n")
	b.WriteString("  apt-get install -y -qq --no-install-recommends ca-certificates curl iproute2 nftables iptables\n")
	b.WriteString("fi\n")
	b.WriteString("if ! command -v awg >/dev/null 2>&1 || ! command -v awg-quick >/dev/null 2>&1; then\n")
	b.WriteString("  apt-get install -y -qq --no-install-recommends git gcc make libc6-dev\n")
	fmt.Fprintf(b, "  AWG_TOOLS_REF=\"${NEZIA_AWG_TOOLS_REF:-%s}\"\n", PinnedAWGToolsRef)
	b.WriteString("  rm -rf /tmp/awg-tools && git clone --depth 1 --branch \"${AWG_TOOLS_REF}\" https://github.com/amnezia-vpn/amneziawg-tools.git /tmp/awg-tools\n")
	b.WriteString("  make -C /tmp/awg-tools/src WITH_WGQUICK=yes WITH_SYSTEMDUNITS=yes -j\"$(nproc)\" && make -C /tmp/awg-tools/src WITH_WGQUICK=yes WITH_SYSTEMDUNITS=yes install\n")
	b.WriteString("  rm -rf /tmp/awg-tools\n")
	b.WriteString("fi\n")
	b.WriteString("if ! command -v amneziawg-go >/dev/null 2>&1; then\n")
	b.WriteString("  GOARCH=$(uname -m | sed -e 's/x86_64/amd64/' -e 's/aarch64/arm64/')\n")
	b.WriteString("  PREBUILT_BASE=\"${NEZIA_AWG_PREBUILT_BASE:-https://github.com/NeziaProject/nezia/releases/latest/download}\"\n")
	b.WriteString("  PREBUILT_ASSET=\"amneziawg-go_linux_${GOARCH}.tar.gz\"\n")
	b.WriteString("  if rm -rf /tmp/nezia-awg-pre && mkdir -p /tmp/nezia-awg-pre && \\\n")
	b.WriteString("     curl --proto '=https' --tlsv1.2 -fsSL \"${PREBUILT_BASE}/amneziawg-go-checksums.txt\" -o /tmp/nezia-awg-pre/sums.txt && \\\n")
	b.WriteString("     curl --proto '=https' --tlsv1.2 -fsSL \"${PREBUILT_BASE}/${PREBUILT_ASSET}\" -o \"/tmp/nezia-awg-pre/${PREBUILT_ASSET}\" && \\\n")
	b.WriteString("     (cd /tmp/nezia-awg-pre && grep \" ${PREBUILT_ASSET}$\" sums.txt | sha256sum -c - >/dev/null) && \\\n")
	b.WriteString("     tar -xzf \"/tmp/nezia-awg-pre/${PREBUILT_ASSET}\" -C /usr/local/bin amneziawg-go && \\\n")
	b.WriteString("     chmod 0755 /usr/local/bin/amneziawg-go; then\n")
	b.WriteString("    echo '==> Installed SHA-256 verified prebuilt amneziawg-go binary.'\n")
	b.WriteString("  else\n")
	b.WriteString("    echo '==> Prebuilt amneziawg-go unavailable; falling back to pinned source build...'\n")
	b.WriteString("    apt-get install -y -qq --no-install-recommends git\n")
	fmt.Fprintf(b, "    GOVER=\"${NEZIA_GO_VERSION:-%s}\"\n", PinnedGoVersion)
	fmt.Fprintf(b, "    case \"$GOARCH\" in amd64) GOSHA=\"${NEZIA_GO_SHA256:-%s}\" ;; arm64) GOSHA=\"${NEZIA_GO_SHA256:-%s}\" ;; *) echo \"unsupported arch: $GOARCH\" >&2; exit 1 ;; esac\n", PinnedGoSHA256AMD64, PinnedGoSHA256ARM64)
	b.WriteString("    rm -rf /tmp/nezia-go /tmp/awg-go && mkdir -p /tmp/nezia-go\n")
	b.WriteString("    curl --proto '=https' --tlsv1.2 -fsSL \"https://go.dev/dl/${GOVER}.linux-${GOARCH}.tar.gz\" -o /tmp/nezia-go/go.tgz\n")
	b.WriteString("    printf '%s  /tmp/nezia-go/go.tgz\\n' \"$GOSHA\" | sha256sum -c -\n")
	b.WriteString("    tar -xzf /tmp/nezia-go/go.tgz -C /tmp/nezia-go && rm -f /tmp/nezia-go/go.tgz\n")
	fmt.Fprintf(b, "    AWG_GO_REF=\"${NEZIA_AWG_GO_REF:-%s}\"\n", PinnedAWGGoRef)
	b.WriteString("    git clone --depth 1 --branch \"${AWG_GO_REF}\" https://github.com/amnezia-vpn/amneziawg-go.git /tmp/awg-go\n")
	b.WriteString("    (cd /tmp/awg-go && CGO_ENABLED=0 GOTOOLCHAIN=local PATH=\"/tmp/nezia-go/go/bin:${PATH}\" go build -trimpath -ldflags='-s -w' -o /usr/local/bin/amneziawg-go .)\n")
	b.WriteString("    chmod 0755 /usr/local/bin/amneziawg-go\n")
	b.WriteString("    rm -rf /tmp/nezia-go /tmp/awg-go\n")
	b.WriteString("  fi\n")
	b.WriteString("  rm -rf /tmp/nezia-awg-pre\n")
	b.WriteString("fi\n")
	b.WriteString("apt-get clean >/dev/null 2>&1 || true\n")
	b.WriteString("mkdir -p /etc/systemd/system/awg-quick@.service.d\n")
	b.WriteString("cat > /etc/systemd/system/awg-quick@.service.d/nezia-userspace.conf <<'DROPIN'\n")
	b.WriteString("[Service]\n")
	b.WriteString("Environment=WG_QUICK_USERSPACE_IMPLEMENTATION=amneziawg-go\n")
	b.WriteString("Environment=PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n")
	b.WriteString("DROPIN\n")
	b.WriteString("systemctl daemon-reload\n")
}
