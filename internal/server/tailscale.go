package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/crash"
	listenerfiles "github.com/spacingmind/smind/internal/listeners"
	"github.com/spacingmind/smind/internal/tailnet"
)

// TailscaleStatus is the shared listener/RPC status shape.
type TailscaleStatus = tailnet.Status

var (
	ErrTailscaleUnavailable = tailnet.ErrUnavailable
	ErrTailscaleMain        = tailnet.ErrMain
	ErrTailscaleStopped     = errors.New("the tailnet listener manager has stopped")
)

// TailscaleOptions supplies daemon services; detection is injectable for tests.
type TailscaleOptions struct {
	Serve        func(net.Listener) error
	Host         string
	Port         int
	Detect       func() tailnet.Net
	ListenersDir string
	Enabled      func() bool
	HasPassword  func() bool
	OnOpen       func(string)
}

// TailscaleManager owns exactly one extra listener and all its connections.
type TailscaleManager struct {
	mu               sync.Mutex
	opts             TailscaleOptions
	enabled, stopped bool
	detected         tailnet.Net
	ln               *tailnetListener
	remove           func()
	ip               net.IP
	once             sync.Once
	done             chan struct{}
	stopOnce         sync.Once
	wake             chan struct{}
}

func NewTailscaleManager(opts TailscaleOptions) *TailscaleManager {
	if opts.Detect == nil {
		opts.Detect = func() tailnet.Net { return tailnet.Detect(nil, nil) }
	}
	if opts.HasPassword == nil {
		opts.HasPassword = func() bool { return false }
	}
	return &TailscaleManager{opts: opts, wake: make(chan struct{}, 1), done: make(chan struct{})}
}

func (m *TailscaleManager) covered() bool {
	ip := net.ParseIP(m.opts.Host)
	if m.opts.Host == "" || ip != nil && ip.IsUnspecified() {
		return true
	}
	// server.listen already names the tailnet address itself (the manual setup): a second bind could only fail.
	d := detectedIP(m.detected)
	return ip != nil && d != nil && ip.Equal(d)
}

func detectedIP(n tailnet.Net) net.IP {
	for _, ips := range [][]net.IP{n.IPv4, n.IPv6} {
		for _, ip := range ips {
			if ip != nil && !ip.IsUnspecified() {
				return ip
			}
		}
	}
	return nil
}

// Start applies the persisted switch synchronously before starting the poller.
func (m *TailscaleManager) Start(ctx context.Context) {
	m.once.Do(func() {
		m.mu.Lock()
		if !m.stopped {
			if m.opts.Enabled != nil {
				m.enabled = m.opts.Enabled()
			}
			m.reconcileLocked()
		}
		m.mu.Unlock()
		crash.Go("server.tailscaleReconcile", func() {
			defer m.Close()
			for {
				m.mu.Lock()
				interval := 30 * time.Second
				if m.enabled && m.ln == nil {
					interval = 2 * time.Second
				}
				m.mu.Unlock()
				timer := time.NewTimer(interval)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-m.done:
					timer.Stop()
					return
				case <-m.wake:
					timer.Stop()
				case <-timer.C:
					m.mu.Lock()
					if !m.stopped {
						m.reconcileLocked()
					}
					m.mu.Unlock()
				}
			}
		})
	})
}

func (m *TailscaleManager) reconcileLocked() {
	m.detected = m.opts.Detect()
	if !m.enabled || m.covered() {
		return
	}
	ip := detectedIP(m.detected)
	if m.ln != nil && m.ip.Equal(ip) {
		return
	}
	if mainIP := net.ParseIP(m.opts.Host); mainIP != nil && mainIP.Equal(ip) {
		// The main listener already binds this exact address (the manual setup): nothing to add, nothing to retry.
		m.closeLocked()
		return
	}
	m.closeLocked()
	if ip == nil {
		return
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(ip.String(), strconv.Itoa(m.opts.Port)))
	if err != nil {
		log.Printf("tailnet listener: %v", err)
		return
	}
	m.openLocked(ln, ip)
}

func (m *TailscaleManager) openLocked(ln net.Listener, ip net.IP) {
	tracked := &tailnetListener{Listener: ln, conns: make(map[*tailnetConn]struct{})}
	m.ln = tracked
	m.ip = append(net.IP(nil), ip...)
	rm, err := listenerfiles.Register(m.opts.ListenersDir, "daemon", ln.Addr().String())
	m.remove = rm
	if err != nil {
		log.Printf("tailnet listener file: %v", err)
	}
	if m.opts.OnOpen != nil {
		m.opts.OnOpen(ln.Addr().String())
	}
	crash.Go("server.tailscaleServe", func() {
		err := m.opts.Serve(tracked)
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.ln == tracked {
			m.closeLocked()
			if err != nil && !errors.Is(err, net.ErrClosed) {
				log.Printf("tailnet serve: %v", err)
			}
		}
	})
}

// DropConnections closes every live connection on the tailnet listener (the listener stays open): used when a
// password is armed, so a peer admitted while none was set does not stay connected.
func (m *TailscaleManager) DropConnections() {
	m.mu.Lock()
	ln := m.ln
	m.mu.Unlock()
	if ln == nil {
		return
	}
	ln.mu.Lock()
	conns := make([]*tailnetConn, 0, len(ln.conns))
	for c := range ln.conns {
		conns = append(conns, c)
	}
	ln.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

func (m *TailscaleManager) closeLocked() {
	if m.ln != nil {
		_ = m.ln.Close()
		m.ln = nil
	}
	if m.remove != nil {
		m.remove()
		m.remove = nil
	}
	m.ip = nil
}

func (m *TailscaleManager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped = true
	m.stopOnce.Do(func() { close(m.done) })
	m.closeLocked()
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *TailscaleManager) statusLocked() TailscaleStatus {
	s := TailscaleStatus{Enabled: m.enabled, State: "off", Installed: m.detected.Installed, HasPassword: m.opts.HasPassword()}
	if m.covered() {
		lock := "main"
		s.Locked = &lock
		s.State = "on"
		return s
	}
	if m.ln != nil {
		s.State = "on"
		address, ip := m.ln.Addr().String(), m.ip.String()
		s.Address = &address
		s.IP = &ip
		s.Connections = m.ln.count()
	} else if m.enabled {
		s.State = "waiting"
	} else if detectedIP(m.detected) == nil {
		s.State = "unavailable"
	}
	return s
}

func (m *TailscaleManager) Status() TailscaleStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statusLocked()
}

// OpenAddress returns only the address of this manager's currently open listener.
func (m *TailscaleManager) OpenAddress() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ln == nil {
		return ""
	}
	return m.ln.Addr().String()
}

func (m *TailscaleManager) SetEnabled(enabled, confirmed bool) (bool, error) {
	return m.ApplyEnabled(enabled, confirmed, nil)
}

// ApplyEnabled serializes validation, confirmation, persistence and application.
// persist is called only for an applicable change, before publishing it live.
func (m *TailscaleManager) ApplyEnabled(enabled, confirmed bool, persist func() error) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return false, ErrTailscaleStopped
	}
	m.detected = m.opts.Detect()
	if m.covered() {
		return false, ErrTailscaleMain
	}
	if !enabled && m.ln != nil && m.ln.count() > 0 && !confirmed {
		return true, nil
	}
	var pending net.Listener
	var ip net.IP
	if enabled {
		m.detected = m.opts.Detect()
		ip = detectedIP(m.detected)
		if ip == nil {
			return false, ErrTailscaleUnavailable
		}
		if m.ln == nil || !m.ip.Equal(ip) {
			var err error
			pending, err = net.Listen("tcp", net.JoinHostPort(ip.String(), strconv.Itoa(m.opts.Port)))
			if err != nil {
				return false, fmt.Errorf("open tailnet listener: %w", err)
			}
		}
	}
	if persist != nil {
		if err := persist(); err != nil {
			if pending != nil {
				_ = pending.Close()
			}
			return false, err
		}
	}
	m.enabled = enabled
	if !enabled {
		m.closeLocked()
	} else if pending != nil {
		m.closeLocked()
		m.openLocked(pending, ip)
	}
	select {
	case m.wake <- struct{}{}:
	default:
	}
	return false, nil
}

type tailnetListener struct {
	net.Listener
	mu     sync.Mutex
	closed bool
	conns  map[*tailnetConn]struct{}
}

func (l *tailnetListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		_ = c.Close()
		return nil, net.ErrClosed
	}
	tracked := &tailnetConn{Conn: c, owner: l}
	l.conns[tracked] = struct{}{}
	return tracked, nil
}
func (l *tailnetListener) count() int { l.mu.Lock(); defer l.mu.Unlock(); return len(l.conns) }
func (l *tailnetListener) Close() error {
	err := l.Listener.Close()
	l.mu.Lock()
	l.closed = true
	conns := make([]*tailnetConn, 0, len(l.conns))
	for c := range l.conns {
		conns = append(conns, c)
	}
	l.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
	return err
}

type tailnetConn struct {
	net.Conn
	owner *tailnetListener
	once  sync.Once
}

func (c *tailnetConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { c.owner.mu.Lock(); delete(c.owner.conns, c); c.owner.mu.Unlock() })
	return err
}
