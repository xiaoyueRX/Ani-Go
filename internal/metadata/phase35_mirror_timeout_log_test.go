package metadata

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
)

func TestPhase35C_RecordMirrorFailureTimeoutLog(t *testing.T) {
	p := NewBGMTVProvider("", nil)
	p.mirrorFailThreshold = 3

	var buf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(origOut)

	p.recordMirrorFailure("mirror.timeout.test", context.DeadlineExceeded)
	got := buf.String()
	if !strings.Contains(got, "超时，已直接冷却") {
		t.Fatalf("expected timeout direct-cooldown log, got: %s", got)
	}

	buf.Reset()
	p.recordMirrorFailure("mirror.err.test", errors.New("connection refused"))
	got2 := buf.String()
	if !strings.Contains(got2, "(1/3)") {
		t.Fatalf("expected progress (1/3) on non-timeout failure, got: %s", got2)
	}
}
