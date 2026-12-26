// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"fmt"
	"strings"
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
	b.WriteString("    apt-get install -y -qq dkms build-essential git pkg-config iproute2 iptables\n")
	b.WriteString("  else\n")
	b.WriteString("    apt-get install -y -qq \"linux-headers-$(uname -r)\" dkms build-essential git pkg-config iproute2 iptables\n")
	b.WriteString("  fi\n")
	b.WriteString("  if ! command -v awg >/dev/null 2>&1; then\n")
	b.WriteString("    rm -rf /tmp/awg-tools && git clone --depth 1 https://github.com/amnezia-vpn/amneziawg-tools.git /tmp/awg-tools\n")
	b.WriteString("    make -C /tmp/awg-tools/src WITH_WGQUICK=yes WITH_SYSTEMDUNITS=yes -j\"$(nproc)\" && make -C /tmp/awg-tools/src WITH_WGQUICK=yes WITH_SYSTEMDUNITS=yes install\n")
	b.WriteString("    rm -rf /tmp/awg-tools\n")
	b.WriteString("  fi\n")
	b.WriteString("  if ! modprobe amneziawg 2>/dev/null; then\n")
	b.WriteString("    rm -rf /tmp/awg-kmod && git clone --depth 1 https://github.com/amnezia-vpn/amneziawg-linux-kernel-module.git /tmp/awg-kmod\n")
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
	b.WriteString("  apt-get install -y -qq ca-certificates curl git build-essential iproute2 iptables\n")
	b.WriteString("fi\n")
	b.WriteString("if ! command -v awg >/dev/null 2>&1 || ! command -v awg-quick >/dev/null 2>&1; then\n")
	b.WriteString("  rm -rf /tmp/awg-tools && git clone --depth 1 https://github.com/amnezia-vpn/amneziawg-tools.git /tmp/awg-tools\n")
	b.WriteString("  make -C /tmp/awg-tools/src WITH_WGQUICK=yes WITH_SYSTEMDUNITS=yes -j\"$(nproc)\" && make -C /tmp/awg-tools/src WITH_WGQUICK=yes WITH_SYSTEMDUNITS=yes install\n")
	b.WriteString("  rm -rf /tmp/awg-tools\n")
	b.WriteString("fi\n")
	b.WriteString("if ! command -v amneziawg-go >/dev/null 2>&1; then\n")
	b.WriteString("  GOARCH=$(uname -m | sed -e 's/x86_64/amd64/' -e 's/aarch64/arm64/')\n")
	b.WriteString("  GOVER=$(curl -fsSL 'https://go.dev/VERSION?m=text' | head -n1 | tr -d '\\r\\n')\n")
	b.WriteString("  rm -rf /tmp/nezia-go /tmp/awg-go && mkdir -p /tmp/nezia-go\n")
	b.WriteString("  curl -fsSL \"https://go.dev/dl/${GOVER}.linux-${GOARCH}.tar.gz\" | tar -xz -C /tmp/nezia-go\n")
	b.WriteString("  git clone --depth 1 https://github.com/amnezia-vpn/amneziawg-go.git /tmp/awg-go\n")
	b.WriteString("  (cd /tmp/awg-go && CGO_ENABLED=0 GOTOOLCHAIN=local PATH=\"/tmp/nezia-go/go/bin:${PATH}\" go build -trimpath -ldflags='-s -w' -o /usr/local/bin/amneziawg-go .)\n")
	b.WriteString("  chmod 0755 /usr/local/bin/amneziawg-go\n")
	b.WriteString("  rm -rf /tmp/nezia-go /tmp/awg-go\n")
	b.WriteString("fi\n")
	b.WriteString("mkdir -p /etc/systemd/system/awg-quick@.service.d\n")
	b.WriteString("cat > /etc/systemd/system/awg-quick@.service.d/nezia-userspace.conf <<'DROPIN'\n")
	b.WriteString("[Service]\n")
	b.WriteString("Environment=WG_QUICK_USERSPACE_IMPLEMENTATION=amneziawg-go\n")
	b.WriteString("Environment=PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n")
	b.WriteString("DROPIN\n")
	b.WriteString("systemctl daemon-reload\n")
}

func writeAWGConfAndStart(b *strings.Builder, mode, engine, iface, subnet string, listenPort int, hpk, i1 string) {
	var i1Line string
	if i1 != "" {
		i1Line = fmt.Sprintf("I1 = %s\n", i1)
	}
	b.WriteString("mkdir -p /etc/amnezia/amneziawg && chmod 700 /etc/amnezia/amneziawg\n")
	fmt.Fprintf(b, "CONF=\"/etc/amnezia/amneziawg/%s.conf\"\n", iface)
	if mode == "inplace" {
		fmt.Fprintf(b, "systemctl stop awg-quick@%s 2>/dev/null || true\n", iface)
		b.WriteString("[ -f \"$CONF\" ] && cp -a \"$CONF\" \"${CONF}.legacy.$(date +%s).bak\"\n")
	} else {
		b.WriteString("[ -f \"$CONF\" ] && { echo \"$CONF already exists — choose another interface name\"; exit 1; }\n")
	}
	b.WriteString("PRIV=$(awg genkey)\n")
	b.WriteString("WAN=$(ip route show default | awk '/default/ {print $5; exit}')\n")
	b.WriteString("cat > \"$CONF\" <<EOF\n[Interface]\n")
	b.WriteString("PrivateKey = ${PRIV}\n")
	fmt.Fprintf(b, "Address = %s.1/24\n", subnet)
	fmt.Fprintf(b, "ListenPort = %d\n", listenPort)
	b.WriteString("Jc = 6\nJmin = 10\nJmax = 50\n")
	b.WriteString("S1 = 12\nS2 = 12\nS3 = 12\nS4 = 12\n")
	b.WriteString("H1 = 1\nH2 = 2\nH3 = 3\nH4 = 4\n")
	b.WriteString("HeaderProtectionKey = " + hpk + "\n")
	b.WriteString("RekeyAfterTime = 100-120\nRekeyTimeout = 3-7\nRejectAfterTime = 150-180\n")
	b.WriteString("KeepaliveTimeout = 5-15\nMaxHandshakeAttempts = 15-20\n")
	b.WriteString("RandomTrailers = on\nDisableCookies = on\n")
	b.WriteString(i1Line)
	fmt.Fprintf(b, "PostUp = iptables -A FORWARD -i %%i -j ACCEPT; iptables -A FORWARD -o %%i -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT; iptables -t nat -A POSTROUTING -s %s.0/24 -o ${WAN} -j MASQUERADE\n", subnet)
	fmt.Fprintf(b, "PostDown = iptables -D FORWARD -i %%i -j ACCEPT; iptables -D FORWARD -o %%i -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT; iptables -t nat -D POSTROUTING -s %s.0/24 -o ${WAN} -j MASQUERADE\n", subnet)
	b.WriteString("EOF\nchmod 600 \"$CONF\"\n")
	b.WriteString("sysctl -w net.ipv4.ip_forward=1 >/dev/null\n")
	fmt.Fprintf(b, "systemctl enable --now awg-quick@%s\n", iface)
	b.WriteString("[ \"${NEZIA_AGENT_SELF_EXEC:-0}\" = \"1\" ] || systemctl restart nezia-agent 2>/dev/null || true\n")
	fmt.Fprintf(b, "echo 'OK: AWG 3.1+ Mode A (%s) interface %s is up on UDP/%d.'\n", engine, iface, listenPort)
}
