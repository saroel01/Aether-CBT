package server

import (
	"net"
	"sync"
	"time"

	"github.com/valyala/fasthttp"
)

// drainTimeout is how long a stopping server waits for requests that are still being sent or
// answered. A phone on a weak signal can hold a request open for minutes, and a school cannot
// wait that long: its page sends again once the server is back.
const drainTimeout = 3 * time.Second

// openConns follows every client connection, so that a stop never waits on a silent one.
type openConns struct {
	mu    sync.Mutex
	conns map[net.Conn]fasthttp.ConnState
}

func newOpenConns() *openConns {
	return &openConns{conns: make(map[net.Conn]fasthttp.ConnState)}
}

// track is the fasthttp ConnState hook.
func (o *openConns) track(conn net.Conn, state fasthttp.ConnState) {
	o.mu.Lock()
	defer o.mu.Unlock()
	switch state {
	case fasthttp.StateClosed, fasthttp.StateHijacked:
		delete(o.conns, conn)
	default:
		o.conns[conn] = state
	}
}

// drain closes connections without a request now and all others after drainTimeout.
// The returned function ends the wait early.
func (o *openConns) drain() (stop func()) {
	o.close(func(state fasthttp.ConnState) bool { return state != fasthttp.StateActive })
	timer := time.AfterFunc(drainTimeout, func() {
		o.close(func(fasthttp.ConnState) bool { return true })
	})
	return func() { timer.Stop() }
}

func (o *openConns) close(match func(fasthttp.ConnState) bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for conn, state := range o.conns {
		if match(state) {
			_ = conn.Close() // the server reports StateClosed itself
		}
	}
}
