package plugin

import "testing"

func TestPhase51PluginContextFallbackGetters(t *testing.T) {
	pctx := NewPluginContext("phase51-fallback", newTestBus(), nil)

	_ = pctx.GetPluginManager()
	_ = pctx.GetOrganizer()
	_ = pctx.GetDownloader()
	_ = pctx.GetSource()
	_ = pctx.GetMetadataProvider()
	_ = pctx.GetAIClassifier()
	_ = pctx.GetScheduler()
	_ = pctx.GetNotifier()
	_ = pctx.GetBackupManager()
	_ = pctx.GetTaskParser()
	_ = pctx.GetSearch()

	pctx.Dispose()
	called := false
	pctx.OnDispose(func() { called = true })
	if !called {
		t.Fatal("expected OnDispose to invoke callback immediately when already disposed")
	}
}
