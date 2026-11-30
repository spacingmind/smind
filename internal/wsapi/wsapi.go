// Package wsapi implements smind's WebSocket RPC API: a single persistent
// connection multiplexing many concurrent request/response exchanges plus
// server-pushed streaming events, used by the web UI (and, later, the
// terminal feature) for anything that needs bidirectional or streamed
// traffic rather than a one-shot HTTP call.
//
// One JSON object is sent per WebSocket text message, in one of four
// shapes:
//
//   - client -> server request:  {"id": "...", "method": "...", "params": ...}
//   - server -> client response: {"id": "...", "result": ...} or {"id": "...", "error": {"message": "..."}}
//   - server -> client event:    {"id": "...", "event": "...", "params": ...}
//   - client -> server cancel:   {"method": "task.cancel", "params": {"id": "..."}}
//
// A response terminates the request with the matching id; zero or more
// events may arrive on that same id first, for methods that stream (e.g.
// task.prompt). task.cancel has no id of its own -- it's fire-and-forget,
// not a request awaiting a response -- and asks the server to cancel the
// still-in-flight request named in its params.
package wsapi

import (
	"encoding/json"
	"errors"

	"github.com/spacingmind/smind/internal/gitstate"
	"github.com/spacingmind/smind/internal/workspace"
)

// envelope is the wire shape of every message this package sends or
// receives; requests, responses, events, and cancellations all fit this one
// struct, distinguished by which fields are present.
type envelope struct {
	ID     string          `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *rpcError       `json:"error,omitempty"`
	Event  string          `json:"event,omitempty"`
}

// rpcError is the wire shape of a terminal error response: message always,
// plus a machine-readable code when the underlying error provides one
// (rpcCoder -- e.g. files.ConflictError's "conflict"/"conflict_deleted"),
// so clients can branch on error kind without string-matching.
type rpcError struct {
	Message string `json:"message"`
	Code    string `json:"code,omitempty"`
	// Data is optional structured detail for the code (e.g. the gate
	// findings of a gate_rejected error); see rpcDataer.
	Data any `json:"data,omitempty"`
}

// rpcCoder is implemented by typed errors that carry a machine-readable
// code for the wire.
type rpcCoder interface {
	RPCCode() string
}

// rpcDataer is implemented by typed errors that carry structured detail
// next to their code.
type rpcDataer interface {
	RPCData() any
}

// codedError builds a terminal error response for err, attaching err's
// RPCCode when it (or anything it wraps) implements rpcCoder.
func codedError(err error) *rpcError {
	if errors.Is(err, workspace.ErrNoVCS) || errors.Is(err, gitstate.ErrNotTracked) {
		return &rpcError{Code: "not_tracked", Message: workspace.ErrNoVCS.Error()}
	}
	r := &rpcError{Message: err.Error()}
	for err != nil {
		if c, ok := err.(rpcCoder); ok {
			r.Code = c.RPCCode()
			if d, ok := err.(rpcDataer); ok {
				r.Data = d.RPCData()
			}
			break
		}
		err = errors.Unwrap(err)
	}
	return r
}

// cancelParams is the params shape of a task.cancel message.
type cancelParams struct {
	ID string `json:"id"`
}

func marshalOrNull(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("null")
	}
	return raw
}
