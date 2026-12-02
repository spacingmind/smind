package main

import (
 "encoding/json"
 "testing"
)

func TestGrokNativeRunUsageCell(t *testing.T) {
 var r runSummaryRow
 if err:=json.Unmarshal([]byte(`{"Provider":"grok-native","usage":{"inputTokens":30,"cachedInputTokens":60,"outputTokens":7}}`),&r);err!=nil {t.Fatal(err)}
 if got:=runUsageCell(r);got!="30/60/7 tok (in/cache/out)" {t.Fatalf("usage cell %q",got)}
}
