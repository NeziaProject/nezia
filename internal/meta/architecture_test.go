// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package meta

import (
	"bufio"
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	maxProdLines  = 250
	moduleRoot    = "github.com/NeziaProject/nezia/"
	expectedSPDX  = "// SPDX-License-Identifier: AGPL-3.0-only"
	testutilSlash = "internal/testutil/"
)

func collectGoFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	err := filepath.Walk("../../", func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			switch info.Name() {
			case ".git", "vendor", "node_modules", "dist", "bin", "input", ".venv":
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
	return files
}

func TestGranularityConstraint(t *testing.T) {
	t.Parallel()
	for _, file := range collectGoFiles(t) {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("read %s: %v", file, err)
			continue
		}
		scanner := bufio.NewScanner(bytes.NewReader(raw))
		lines := 0
		inHeader := true
		for scanner.Scan() {
			txt := strings.TrimSpace(scanner.Text())
			if inHeader {
				if strings.HasPrefix(txt, "// Copyright") || strings.HasPrefix(txt, "// SPDX-License-Identifier:") || txt == "" {
					continue
				}
				inHeader = false
			}
			lines++
		}
		if err := scanner.Err(); err != nil {
			t.Errorf("scan %s: %v", file, err)
			continue
		}
		if lines > maxProdLines {
			t.Errorf("%s has %d lines, exceeding limit %d [GRANULARITY]", file, lines, maxProdLines)
		}
	}
}

func TestLicenseHeaders(t *testing.T) {
	t.Parallel()
	for _, file := range collectGoFiles(t) {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("read %s: %v", file, err)
			continue
		}
		head := string(raw)
		if len(head) > 256 {
			head = head[:256]
		}
		if !strings.Contains(head, expectedSPDX) {
			t.Errorf("%s is missing required header %q [SPDX_LICENSE]", file, expectedSPDX)
		}
	}
}

func TestDependencyInversion(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	forbiddenPrefixes := []string{
		moduleRoot + "internal/platform",
		moduleRoot + "internal/dataplane",
		moduleRoot + "internal/cli",
	}
	forbiddenExact := map[string]bool{
		"net/http":     true,
		"database/sql": true,
	}

	for _, file := range collectGoFiles(t) {
		clean := filepath.ToSlash(file)
		if !strings.Contains(clean, "internal/core/") || strings.HasSuffix(clean, "_test.go") {
			continue
		}
		node, err := parser.ParseFile(fset, file, nil, parser.ImportsOnly)
		if err != nil {
			t.Errorf("parse %s: %v", file, err)
			continue
		}
		for _, imp := range node.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			if forbiddenExact[impPath] {
				t.Errorf("%s violates DIP: core must not import %s", file, impPath)
			}
			for _, prefix := range forbiddenPrefixes {
				if impPath == prefix || strings.HasPrefix(impPath, prefix+"/") {
					t.Errorf("%s violates DIP: core must not import %s", file, impPath)
				}
			}
		}
	}
}

func TestLoggingFormatConstraint(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	for _, file := range collectGoFiles(t) {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		node, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Errorf("parse %s: %v", file, err)
			continue
		}
		ast.Inspect(node, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if ok && ident.Name == "slog" && sel.Sel.Name == "NewJSONHandler" {
				t.Errorf("%s uses prohibited slog.NewJSONHandler [LOGFMT_ONLY]", file)
			}
			return true
		})
	}
}

func TestNoProdMocksAndNolintReasons(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	for _, file := range collectGoFiles(t) {
		clean := filepath.ToSlash(file)
		if strings.HasSuffix(clean, "_test.go") || strings.Contains(clean, testutilSlash) {
			continue
		}
		node, err := parser.ParseFile(fset, file, nil, parser.ParseComments)
		if err != nil {
			t.Errorf("parse %s: %v", file, err)
			continue
		}
		for _, decl := range node.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				name := ts.Name.Name
				if strings.HasPrefix(name, "Mock") || strings.HasPrefix(name, "Fake") {
					t.Errorf("%s declares test double %s in production code [NO_PROD_MOCKS]", file, name)
				}
			}
		}
		for _, cg := range node.Comments {
			for _, c := range cg.List {
				idx := strings.Index(c.Text, "//nolint:")
				if idx < 0 {
					continue
				}
				rest := strings.TrimSpace(c.Text[idx+len("//nolint:"):])
				if !strings.Contains(rest, "//") {
					t.Errorf("%s has //nolint without inline '// reason': %s", file, c.Text)
				}
			}
		}
	}
}
