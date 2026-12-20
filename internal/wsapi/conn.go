package wsapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/runs"
)

// Transport is the minimal duplex byte-message stream a conn serves RPC
// dispatch over: receive one message, send one message, close. A real
// gorilla WebSocket (wrapped by wsTransport, see server.go) and a relay
// *client.DataConn (internal/relay/client, whose Send/Receive/Close already
// match this shape exactly) both satisfy it, so the same conn/dispatch code
// serves a browser tab and a relay-bridged mobile session identically.
type Transport interface {
	// Receive blocks for and returns the next message's raw bytes.
	Receive() ([]byte, error)
	// Send writes one message.
	Send([]byte) error
	// Close closes the underlying connection.
	Close() error
}

// handlerFunc handles one client request's params, returning either a
// result to marshal into the response or an error. ctx is cancelled when
// the connection closes or a matching task.cancel arrives for this
// request's id. A handler that wants to stream events before its terminal
// response (e.g. task.prompt) does so via rc.Emit.
type handlerFunc func(ctx context.Context, rc *requestContext, params json.RawMessage) (any, error)

// requestContext is the per-request handle a handlerFunc gets for emitting
// events correlated to its own request id.
type requestContext struct {
	// connectionContext outlives an individual response; async clone work dies with its owner.
	connectionContext context.Context
	afterResponse     func()
	conn              *conn
	id                string
	// runScoped is true when the caller is an agent run rather than a
	// user surface; see conn.runScoped.
	runScoped bool
	// ident is the run identity of a run-scoped caller (zero otherwise).
	ident runIdentity
	// local is true when the caller holds the daemon token on /ws, false for
	// a relay-served (paired-device) session; see conn.local.
	local bool
	// deviceID is the verified relay device id of this session, "" for the
	// local /ws connection and for legacy relay clients; see conn.deviceID.
	deviceID string
	// channel is how the connection reached the daemon; see conn.channel.
	channel Channel
	// strictLocal is true only for a loopback peer whose Host header names the
	// machine and that carries no proxy marks (auth.IsTrueLoopback). A
	// same-host reverse proxy is a loopback peer too (channel loopback), so
	// channel alone cannot tell the person at the machine from a remote login
	// behind a proxy; config.set and the server.* rows of config.get need this
	// stricter fact (ADR-0062, ADR-0031 D8).
	strictLocal bool
	// sendGrantID is set by admission when a run-scoped run.start is
	// authorized by a human-issued chat send grant (Issue #1203).
	sendGrantID int64
	// principal is the authenticated user or service account when optional
	// users and roles are enabled (Issue #1299); zero when roles are off.
	principal auth.Principal
}

// atMachine reports a direct local connection by the person at the daemon's
// machine: token-authenticated, loopback, not forwarded by a proxy.
func (rc *requestContext) atMachine() bool {
	return rc != nil && rc.local && rc.channel == ChannelLoopback && rc.strictLocal
}

// Emit sends a server -> client event carrying params, correlated to this
// request's id.
func (rc *requestContext) Emit(event string, params any) {
	rc.conn.writeEnvelope(envelope{ID: rc.id, Event: event, Params: marshalOrNull(params)})
}

// inflightRequest tracks one in-progress request: cancel lets task.cancel
// abort it, terminated (guarded by conn.mu, same as the map itself) records
// whether its terminal response has already been sent.
type inflightRequest struct {
	cancel     context.CancelFunc
	terminated bool
}

// conn is the RPC engine for one WebSocket connection: it serializes writes
// (gorilla connections aren't safe for concurrent writers), dispatches each
// inbound request to its handler in its own goroutine so one connection can
// have many requests in flight at once, and guarantees exactly one terminal
// response is ever sent per request id.
//
// task.cancel racing against a handler's own natural completion is the one
// concurrency risk this package shares with internal/acp's conn (a single
// connection carrying concurrent request/response/event traffic), though
// the shape of the fix differs: acp's issue was a channel close racing a
// send; here it's "don't emit two terminal messages for the same id".
// cancel only ever calls the stored context.CancelFunc (safe to call any
// number of times, from any goroutine); the terminal write itself always
// goes through terminate, which -- guarded by the same mutex that protects
// the inflight map -- allows exactly one of sendResult/sendError to
// actually write for a given id, so a cancel landing concurrently with a
// handler's own response can never produce a duplicate or out-of-order
// message.
type conn struct {
	tr       Transport
	handlers map[string]handlerFunc

	writeMu sync.Mutex

	mu       sync.Mutex
	inflight map[string]*inflightRequest

	// Heavy-read caps (issue #1374): heavySem bounds how many heavy read
	// handlers run at once for this connection, and heavy joins identical
	// (method, params) reads that are already in flight to one computation.
	// heavyLimit is the semaphore size (0 = DefaultHeavyReadLimit); the
	// semaphore is created lazily under heavyMu so a test can set the limit
	// after newConn.
	heavyMu    sync.Mutex
	heavy      map[string]*heavyCall
	heavySem   chan struct{}
	heavyLimit int

	// eventsSub/eventsBus, when non-nil, arm this connection's ADR-0005
	// event subscription: serve registers the subscriber on the shared
	// bus, layers the per-connection events.subscribe/events.unsubscribe
	// handlers over the shared handler map, and runs pumpEvents until the
	// connection closes.
	eventsSub *subscriber
	eventsBus *eventBus
	// eventsJournal answers events.subscribe's afterSeq (client resume, E2).
	eventsJournal *journalBus

	// runScoped marks a connection that identified itself as an agent run
	// through session.identify (ADR-0041 S2b; see runIdentity): its forced
	// usage refreshes are downgraded to touches, only RunScopedMethods are
	// served, and it dies with its run. ident holds the run's ids. Both are
	// guarded by identMu (set by a request goroutine, read by all).
	runScoped bool
	ident     runIdentity
	identMu   sync.Mutex

	// fleetNonceC is the pending single-use fleet.challenge nonce and host
	// the fleet host principal a verified fleet.hello established (ADR-0048
	// F1b); onClose, set with host, deregisters it. All guarded by identMu.
	fleetNonceC []byte
	host        *hostPrincipal
	onClose     func()

	// runs answers the per-request "is my run still running" check for a
	// run-scoped connection; nil disables it.
	runs *runs.Registry

	// admit applies the ADR-0041 S3 seat policy to a run-scoped
	// connection's requests; nil disables it.
	admit *seatAdmission

	// guard checks a run-scoped connection's results with the run's content
	// guardrail (#1155); nil disables it.
	guard *toolGuard

	// local marks the token-authenticated /ws connection. A relay-served
	// session (ServeTransport) is not local, so handlers that administer the
	// daemon itself (relay.device.*) refuse it.
	local bool

	// deviceID is the verified relay device id of this session, "" for the
	// local /ws connection and for legacy relay clients.
	deviceID string

	// channel is the connection's transport class (loopback, tls, e2ee,
	// plain); the zero value is treated as plain.
	channel Channel

	// strictLocal: see requestContext.strictLocal.
	strictLocal bool

	// focus, when non-nil, is the daemon-wide task.gitFocus registry; this
	// connection's entry is dropped when serve returns.
	focus *focusRegistry

	// prFocus is the task.prDetailsFocus registry (the PR tab is open and
	// focused); dropped on disconnect like focus.
	prFocus *focusRegistry

	// maxMessage is the largest message this connection's transport carries
	// (DirectMaxMessage on /ws, RelayMaxMessage over a relay); 0 = relay's.
	maxMessage int

	// reqLog records one line per dispatched call; nil disables logging.
	reqLog *RequestLog

	// rolesEnabled and principal enforce optional users & roles (Issue #1299).
	// When rolesEnabled is false (default), single-user behaviour is unchanged.
	rolesEnabled bool
	principal    auth.Principal
}

func newConn(tr Transport, handlers map[string]handlerFunc) *conn {
	return &conn{
		tr:       tr,
		handlers: handlers,
		inflight: make(map[string]*inflightRequest),
		heavy:    make(map[string]*heavyCall),
	}
}

// serve reads and dispatches messages from the connection until it closes
// or errors, then returns. Every in-flight request's context is a child of
// ctx, so returning here (via the deferred cancel) aborts every
// still-running handler -- this is how a client disconnect stops an
// in-progress task.prompt turn.
func (c *conn) serve(ctx context.Context) {
	connCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer func() {
		c.identMu.Lock()
		onClose := c.onClose
		c.identMu.Unlock()
		if onClose != nil {
			onClose()
		}
	}()
	if c.focus != nil {
		defer c.focus.drop(c)
	}
	if c.prFocus != nil {
		defer c.prFocus.drop(c)
	}

	if c.eventsSub != nil {
		hs := make(map[string]handlerFunc, len(c.handlers)+2)
		for k, v := range c.handlers {
			hs[k] = v
		}
		hs["events.subscribe"] = handleEventsSubscribe(c.eventsSub, c.eventsJournal)
		hs["events.unsubscribe"] = handleEventsUnsubscribe(c.eventsSub)
		c.handlers = hs

		c.eventsBus.register(c.eventsSub)
		defer func() {
			c.eventsBus.unregister(c.eventsSub)
			c.eventsSub.close()
		}()
		// If the event pump panics this connection's event stream would silently
		// stop while the socket stays open: record it and close the connection, so
		// the client sees the drop and reconnects (re-syncing from scratch).
		crash.GoThen("wsapi.pumpEvents", func() { c.pumpEvents(connCtx, c.eventsSub) }, func() { _ = c.tr.Close() })
	}

	for {
		data, err := c.tr.Receive()
		if err != nil {
			return
		}
		var env envelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		c.handleEnvelope(connCtx, env)
	}
}

func (c *conn) handleEnvelope(connCtx context.Context, env envelope) {
	switch {
	case env.Method == "task.cancel" && env.ID == "":
		c.handleCancel(env.Params)
	case env.Method != "" && env.ID != "":
		crash.Go("wsapi.dispatch", func() { c.dispatch(connCtx, env) })
	}
}

func (c *conn) handleCancel(params json.RawMessage) {
	var p cancelParams
	if err := json.Unmarshal(params, &p); err != nil || p.ID == "" {
		return
	}
	c.mu.Lock()
	req, ok := c.inflight[p.ID]
	c.mu.Unlock()
	if ok {
		req.cancel()
	}
}

func (c *conn) logRequest(method string, start time.Time, outcome string) {
	if c.reqLog == nil {
		return
	}
	runID := ""
	if id, scoped := c.identity(); scoped {
		runID = id.runID
	}
	c.reqLog.logDispatch(method, start, outcome, runID)
}

func (c *conn) dispatch(connCtx context.Context, env envelope) {
	start := time.Now()
	logged := false
	logOutcome := func(outcome string) {
		if logged {
			return
		}
		logged = true
		c.logRequest(env.Method, start, outcome)
	}
	// A panic in any method must not take the daemon down, nor leave the
	// caller waiting: record it (redacted, local only) and answer with a
	// generic internal error. This outer defer also guarantees one log line
	// even if a panic happens before the in-flight registration below.
	defer func() {
		if v := recover(); v != nil {
			crash.Default().Record("wsapi.dispatch", v, debug.Stack())
			alreadyLogged := logged
			if !alreadyLogged {
				logOutcome("panic")
			}
			if c.terminate(env.ID) {
				c.writeEnvelope(envelope{ID: env.ID, Error: codedError(errors.New("internal error"))})
				return
			}
			if !alreadyLogged {
				// Panic before the request was registered in flight: no terminal
				// slot exists, so answer directly.
				c.writeEnvelope(envelope{ID: env.ID, Error: codedError(errors.New("internal error"))})
			}
		}
	}()

	// Before the handler lookup: a run-scoped connection fails closed, so
	// even an unregistered method name gets "not available to agents".
	if err := c.gate(env.Method); err != nil {
		logOutcome("gated")
		c.writeEnvelope(envelope{ID: env.ID, Error: codedError(err)})
		return
	}
	if err := c.checkRole(env.Method); err != nil {
		logOutcome("forbidden")
		c.writeEnvelope(envelope{ID: env.ID, Error: codedError(err)})
		return
	}
	h, ok := c.handlers[env.Method]
	if !ok {
		// Answered directly, not through sendError: that only writes for a
		// request registered in flight (it exists to guarantee ONE terminal
		// response per in-flight id), and this request never is — routing it
		// through there silently dropped the answer, leaving the client waiting
		// forever for a "method not found". Not registering it also keeps a
		// stray duplicate id from clobbering a running request's entry.
		logOutcome("not_found")
		c.writeEnvelope(envelope{ID: env.ID, Error: codedError(fmt.Errorf("method not found: %s", env.Method))})
		return
	}

	reqCtx, cancel := context.WithCancel(connCtx)
	defer cancel()

	c.mu.Lock()
	c.inflight[env.ID] = &inflightRequest{cancel: cancel}
	c.mu.Unlock()

	ident, scoped := c.identity()
	rc := &requestContext{connectionContext: connCtx, conn: c, id: env.ID, runScoped: scoped, ident: ident, local: c.local, deviceID: c.deviceID, channel: c.channel, strictLocal: c.strictLocal, principal: c.principal}
	if scoped {
		if err := c.admit.admit(rc, env.Method, env.Params); err != nil {
			logOutcome("error")
			c.sendError(env.ID, err)
			return
		}
	}
	var result any
	var err error
	if _, heavy := heavyReadMethods[env.Method]; heavy {
		result, err = c.heavyRead(reqCtx, rc, h, env.Method, env.Params)
	} else {
		result, err = h(reqCtx, rc, env.Params)
	}
	if err == nil && scoped {
		result, err = c.guard.check(rc, env.Method, result)
	}
	if err != nil {
		logOutcome("error")
		c.sendError(env.ID, err)
		return
	}
	logOutcome("ok")
	c.sendResult(env.ID, result)
	if rc.afterResponse != nil {
		rc.afterResponse()
	}
}

// DefaultHeavyReadLimit is the per-connection cap on concurrently running
// heavy read handlers (issue #1374; the Human decided K=4). A heavy read is
// one that can allocate a lot or run long -- a diff, a log, a file read --
// so one connection cannot make the daemon allocate without bound by firing
// hundreds of them at once.
const DefaultHeavyReadLimit = 4

// heavyReadMethods is the set of methods subject to the per-connection
// heavy-read cap and in-flight coalescing (issue #1374).
var heavyReadMethods = map[string]struct{}{
	"task.fileDiff":    {},
	"task.diff":        {},
	"task.files":       {},
	"run.logs":         {},
	"task.searchIndex": {},
	"file.read":        {},
}

// heavyCall is one in-flight heavy read shared by every identical
// (method, params) request that arrived while it ran. waiters counts the
// requests still interested in it: when the last one cancels, the shared
// computation is cancelled too.
type heavyCall struct {
	done     chan struct{}
	result   any
	err      error
	cancel   context.CancelFunc
	waiters  int
	finished bool
}

// heavyRead runs one heavy read under the connection's semaphore, sharing
// the computation with identical requests already in flight. Identical means
// the same method and the exact same params bytes on the same connection --
// so two requests can never observe a different result than they would alone:
// everything a heavy handler may read from requestContext (identity, channel,
// message limit) is per-connection and identical too, only the request id
// differs, and each waiter writes its own response under its own id.
func (c *conn) heavyRead(ctx context.Context, rc *requestContext, h handlerFunc, method string, params json.RawMessage) (any, error) {
	key := method + "\x00" + string(params)

	c.heavyMu.Lock()
	call, joined := c.heavy[key]
	if joined {
		call.waiters++
		c.heavyMu.Unlock()
	} else {
		callCtx, cancel := context.WithCancel(rc.connectionContext)
		call = &heavyCall{done: make(chan struct{}), cancel: cancel, waiters: 1}
		c.heavy[key] = call
		c.heavyMu.Unlock()
		crash.Go("wsapi.heavyRead", func() { c.runHeavy(callCtx, key, call, rc, h, params) })
	}

	select {
	case <-call.done:
		return call.result, call.err
	case <-ctx.Done():
		// This request no longer wants the answer (cancel or disconnect).
		// The shared computation keeps going for the others; when nobody is
		// left it is cancelled, and a later request starts a fresh one.
		c.heavyMu.Lock()
		call.waiters--
		if call.waiters <= 0 && !call.finished {
			call.cancel()
			if c.heavy[key] == call {
				delete(c.heavy, key)
			}
		}
		c.heavyMu.Unlock()
		return nil, ctx.Err()
	}
}

// runHeavy acquires a heavy-read slot, runs the shared handler, publishes its
// result to every waiter and releases the slot. The handler runs on callCtx,
// not on any one request's context, so one waiter cancelling never aborts the
// answer the others are waiting for.
func (c *conn) runHeavy(ctx context.Context, key string, call *heavyCall, rc *requestContext, h handlerFunc, params json.RawMessage) {
	sem := c.heavySemaphore()
	var result any
	var err error
	select {
	case sem <- struct{}{}:
		result, err = h(ctx, rc, params)
		<-sem
	case <-ctx.Done():
		err = ctx.Err()
	}

	c.heavyMu.Lock()
	call.result, call.err, call.finished = result, err, true
	if c.heavy[key] == call {
		delete(c.heavy, key)
	}
	close(call.done)
	c.heavyMu.Unlock()
}

// heavySemaphore returns the connection's heavy-read semaphore, creating it
// from heavyLimit (default DefaultHeavyReadLimit) on first use.
func (c *conn) heavySemaphore() chan struct{} {
	c.heavyMu.Lock()
	defer c.heavyMu.Unlock()
	if c.heavySem == nil {
		limit := c.heavyLimit
		if limit <= 0 {
			limit = DefaultHeavyReadLimit
		}
		c.heavySem = make(chan struct{}, limit)
	}
	return c.heavySem
}

// terminate reports whether id's terminal response has not yet been sent,
// and if so atomically marks it sent and removes it from the inflight map
// -- see conn's doc comment for why this is the mechanism that keeps
// sendResult/sendError from ever writing twice for the same id.
func (c *conn) terminate(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	req, ok := c.inflight[id]
	if !ok || req.terminated {
		return false
	}
	req.terminated = true
	delete(c.inflight, id)
	return true
}

func (c *conn) sendResult(id string, result any) {
	if !c.terminate(id) {
		return
	}
	c.writeEnvelope(envelope{ID: id, Result: marshalOrNull(result)})
}

func (c *conn) sendError(id string, err error) {
	if !c.terminate(id) {
		return
	}
	c.writeEnvelope(envelope{ID: id, Error: codedError(err)})
}

func (c *conn) writeEnvelope(env envelope) {
	data, err := json.Marshal(env)
	if err != nil {
		return
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.tr.Send(data)
}
