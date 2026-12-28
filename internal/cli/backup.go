// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/NeziaProject/nezia/internal/buildinfo"
	"github.com/NeziaProject/nezia/internal/platform/backup"
	"github.com/NeziaProject/nezia/internal/platform/sqlite"
)

// RunBackup implements `nezia backup <export|verify|restore>`.
func RunBackup(args []string, stdout, stderr io.Writer) int {
	p := NewPrinter(stdout)
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "Usage: nezia backup <export|verify|restore> [flags]")
		return 2
	}
	if isHelpArg(args[0]) {
		_, _ = fmt.Fprintln(stdout, "Usage: nezia backup <export|verify|restore> [flags]")
		return 0
	}
	switch args[0] {
	case "export":
		return runBackupExport(args[1:], p, stderr)
	case "verify":
		return runBackupVerify(args[1:], p, stderr)
	case "restore":
		return runBackupRestore(args[1:], p, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "nezia backup: unknown subcommand %q (expected export|verify|restore)\n", args[0])
		return 2
	}
}

func runBackupExport(args []string, p *Printer, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia backup export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data-dir", envDefault("NEZIA_DATA_DIR", "/var/lib/nezia"), "Persistent data directory")
	outPath := fs.String("out", "", "Output bundle file path (default: <data-dir>/backups/<timestamp>)")
	pass := fs.String("passphrase", envDefault("NEZIA_BACKUP_PASSPHRASE", ""), "Optional Argon2id+AES-256-GCM passphrase")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	p.Banner("Full Control Plane Backup Export", *dataDir)
	db, err := sqlite.Open(ctx, filepath.Join(*dataDir, "nezia.db"))
	if err != nil {
		p.Err("open sqlite: %v", err)
		return 1
	}
	defer func() { _ = db.Close() }()

	backupDir := filepath.Join(*dataDir, "backups")
	if strings.TrimSpace(*outPath) != "" {
		backupDir = ""
	}
	res, err := backup.Export(ctx, &backup.ExportInput{
		DataDir:      *dataDir,
		BackupDir:    backupDir,
		NeziaVersion: buildinfo.Version,
		Passphrase:   *pass,
		SnapshotDB:   db.Backup,
	})
	if err != nil {
		p.Err("export failed: %v", err)
		return 1
	}
	dest := res.SavedPath
	if strings.TrimSpace(*outPath) != "" {
		if err := os.WriteFile(*outPath, res.Bytes, 0o600); err != nil {
			p.Err("write %s: %v", *outPath, err)
			return 1
		}
		dest = *outPath
	}
	p.OK("Exported %s (%d bytes, files=%d, encrypted=%v)", dest, len(res.Bytes), len(res.Manifest.Files), res.Manifest.Encrypted)
	return 0
}

func runBackupVerify(args []string, p *Printer, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia backup verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	inPath := fs.String("in", "", "Backup bundle path to verify")
	pass := fs.String("passphrase", os.Getenv("NEZIA_BACKUP_PASSPHRASE"), "Passphrase for encrypted .enc bundles")
	if err := fs.Parse(args); err != nil || strings.TrimSpace(*inPath) == "" {
		_, _ = fmt.Fprintln(stderr, "Usage: nezia backup verify -in <bundle> [-passphrase <secret>]")
		return 2
	}
	raw, err := os.ReadFile(*inPath)
	if err != nil {
		p.Err("read %s: %v", *inPath, err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	man, err := backup.Verify(ctx, raw, *pass)
	if err != nil {
		p.Err("verification failed: %v", err)
		return 1
	}
	p.Banner("Backup Verification Passed", *inPath)
	p.OK("SHA-256 manifest + SQLite integrity_check OK")
	p.KV("Created", man.CreatedAt.Format(time.RFC3339))
	p.KV("Version", man.NeziaVersion)
	p.KV("Encrypted", strconv.FormatBool(man.Encrypted))
	p.KV("Files", strconv.Itoa(len(man.Files)))
	return 0
}

func runBackupRestore(args []string, p *Printer, stderr io.Writer) int {
	fs := flag.NewFlagSet("nezia backup restore", flag.ContinueOnError)
	fs.SetOutput(stderr)
	inPath := fs.String("in", "", "Backup bundle path to restore")
	dataDir := fs.String("data-dir", envDefault("NEZIA_DATA_DIR", "/var/lib/nezia"), "Target data directory")
	pass := fs.String("passphrase", os.Getenv("NEZIA_BACKUP_PASSPHRASE"), "Passphrase for encrypted .enc bundles")
	promoteCP := fs.Bool("promote-cp", false, "Promote this host as the new Control Plane (clear cp_ota_node_id & rotate leaf mTLS cert)")
	mtlsAddr := fs.String("mtls-addr", "", "Optional Fleet mTLS address to persist when --promote-cp is set (e.g. :8443)")
	enrolLocal := fs.Bool("enrol-local", true, "Re-enrol local nezia-agent when --promote-cp is set and agent.env exists")
	noRestart := fs.Bool("no-restart", false, "Do not restart nezia.service after restore")
	if err := fs.Parse(args); err != nil || strings.TrimSpace(*inPath) == "" {
		_, _ = fmt.Fprintln(stderr, "Usage: nezia backup restore -in <bundle> [-data-dir /var/lib/nezia] [-passphrase <secret>] [-promote-cp] [-mtls-addr :8443] [-enrol-local=true]")
		return 2
	}
	raw, err := os.ReadFile(*inPath)
	if err != nil {
		p.Err("read %s: %v", *inPath, err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	p.Banner("Atomic Control Plane Restore", *dataDir)
	stoppedCP := false
	if !*noRestart && os.Geteuid() == 0 {
		if exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "nezia.service").Run() == nil {
			_ = exec.CommandContext(ctx, "systemctl", "stop", "nezia.service").Run()
			stoppedCP = true
		}
	}
	man, err := backup.Restore(ctx, *dataDir, filepath.Join(*dataDir, "backups"), raw, *pass)
	if err != nil {
		if stoppedCP {
			_ = exec.CommandContext(ctx, "systemctl", "start", "nezia.service").Run()
		}
		p.Err("restore aborted (live state untouched): %v", err)
		return 1
	}
	p.OK("Restored %d files from %s (version=%s)", len(man.Files), man.CreatedAt.Format(time.RFC3339), man.NeziaVersion)
	var promoted *PromoteResult
	if *promoteCP {
		res, pErr := PromoteControlPlaneWithOptions(ctx, *dataDir, &PromoteOptions{
			MTLSAddr:           strings.TrimSpace(*mtlsAddr),
			EnrolLocal:         *enrolLocal,
			EnsureServiceToken: true,
		})
		if pErr != nil {
			p.Err("promote-cp failed after restore: %v", pErr)
			return 1
		}
		promoted = res
		printPromoteSummary(p, res)
	}
	fixDataDirOwnerIfRoot(ctx, *dataDir)
	if !*noRestart && os.Geteuid() == 0 {
		if stoppedCP {
			_ = exec.CommandContext(ctx, "systemctl", "start", "nezia.service").Run()
		} else {
			_ = exec.CommandContext(ctx, "systemctl", "try-restart", "nezia.service").Run()
		}
		p.OK("Restarted nezia.service")
		if promoted != nil && promoted.EnrolledLocalAgent {
			_ = exec.CommandContext(ctx, "systemctl", "try-restart", "nezia-agent.service").Run()
			p.OK("Restarted nezia-agent.service")
		}
	}
	return 0
}

func envDefault(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}
