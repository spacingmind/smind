package inbox

import (
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// #1426: a plugin notice is a text-only row that names its plugin.
func TestPluginNoticeItem_TextOnly(t *testing.T) {
	at := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	it := pluginNoticeItem(store.PluginNotice{ID: 4, PluginID: "deploy-on-merge", Key: "merged:7:abc", Title: "PR #7 merged", Body: "Run smind update --from-source when you are ready.", CreatedAt: at})
	if it.Key != PluginNoticeKey(4) || it.Kind != KindPluginNotice || it.Title != "[plugin deploy-on-merge] PR #7 merged" {
		t.Fatalf("item = %+v", it)
	}
	if it.Links.PluginID != "deploy-on-merge" || it.Action != nil || it.Attention != "normal" || !it.CreatedAt.Equal(at) {
		t.Fatalf("item = %+v; want a normal, action-free row linked to its plugin", it)
	}
}
