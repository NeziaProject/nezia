// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package tgbot

import (
	"fmt"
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
	langEN: messagesEN,
	langRU: messagesRU,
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

// AllMessageMaps returns all locale translation maps for bot-identity contract tests.
func AllMessageMaps() map[string]map[string]string {
	return messages
}
