package core

import (
	"bytes"
	"context"
	"log"
	"strings"
	"testing"
)

func TestUnregisterPlugin_OnlyLogsWhenRemoved(t *testing.T) {
	mgr := NewWaterfallHookManager()

	var buf bytes.Buffer
	origOut := log.Writer()
	origFlags := log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	defer func() {
		log.SetOutput(origOut)
		log.SetFlags(origFlags)
	}()

	// Unregistering a plugin that has no registered hooks should NOT log noise.
	mgr.UnregisterHooksByName("nonexistent-plugin")
	if strings.Contains(buf.String(), "已注销插件") {
		t.Fatalf("expected no unregister log when 0 hooks removed, got %q", buf.String())
	}

	// Register one naming hook and one filter hook, then unregister.
	mgr.RegisterNamingHook(PriorityNormal, "demo-plugin", func(ctx context.Context, input interface{}) (interface{}, error) {
		return input, nil
	})
	mgr.RegisterFilterHook(PriorityNormal, "demo-plugin", func(ctx context.Context, input interface{}) (interface{}, error) {
		return input, nil
	})
	buf.Reset()

	mgr.UnregisterHooksByName("demo-plugin")
	if !strings.Contains(buf.String(), "已注销插件 [demo-plugin]") {
		t.Fatalf("expected unregister log when hooks were removed, got %q", buf.String())
	}

	// Second unregister for the same plugin should be silent.
	buf.Reset()
	mgr.UnregisterHooksByName("demo-plugin")
	if strings.Contains(buf.String(), "已注销插件") {
		t.Fatalf("expected silent second unregister, got %q", buf.String())
	}
}
