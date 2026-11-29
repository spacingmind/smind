package main

import (
	"errors"
	"fmt"

	"github.com/spacingmind/smind/internal/wsclient"
)

func folderBusyPrefix(err error) string {
	var rpc *wsclient.RPCError
	if errors.As(err, &rpc) && rpc.Code == "folder_busy" {
		return "folder_busy: "
	}
	return ""
}

func taskSendErrorLine(err error) string {
	return fmt.Sprintf("task send: %s%v\n", folderBusyPrefix(err), err)
}
