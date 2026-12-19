// Copyright (c) 2026 Nezia Project
// SPDX-License-Identifier: AGPL-3.0-only

package logger

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestLoggerLogfmtAndCorrelation(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	log := New(&buf, "debug", "api")

	ctx := WithCorrelation(context.Background(), "req-42")
	FromContext(ctx, log).Info("boot complete", KeyVersion, "v2.0.0")

	out := buf.String()
	for _, want := range []string{
		`level=INFO`,
		`msg="boot complete"`,
		`component=api`,
		`correlation_id=req-42`,
		`version=v2.0.0`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log output %q missing %q", out, want)
		}
	}
}
