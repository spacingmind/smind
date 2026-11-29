package runs

import (
	"encoding/json"
	"testing"
)

func Test_FolderBusyError_carries_a_wire_code_and_data(t *testing.T) {
	err := &FolderBusyError{TaskID: 7, Title: "Fix login"}
	if got := err.RPCCode(); got != "folder_busy" {
		t.Fatalf("RPCCode() = %q", got)
	}
	data, marshalErr := json.Marshal(err.RPCData())
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	if string(data) != `{"taskId":7,"title":"Fix login"}` {
		t.Fatalf("RPCData() = %s", data)
	}
	if got := err.Error(); got != "Waiting for Fix login, which is using this folder." {
		t.Fatalf("Error() = %q", got)
	}
}
