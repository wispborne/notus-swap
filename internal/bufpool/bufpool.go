// Package bufpool shares the copy buffers of notus-swap's reverse proxies.
package bufpool

import (
	"net/http/httputil"
	"sync"
)

// Proxy is a buffer pool for httputil.ReverseProxy. Without one, the proxy
// makes a new 32 kB buffer for each request it passes on, and the peer status
// polls alone pass one on every 2 s for each open page.
var Proxy httputil.BufferPool = pool{}

const size = 32 << 10

var buffers = sync.Pool{New: func() any {
	b := make([]byte, size)
	return &b
}}

type pool struct{}

func (pool) Get() []byte { return *buffers.Get().(*[]byte) }

func (pool) Put(b []byte) {
	if cap(b) == size {
		b = b[:size]
		buffers.Put(&b)
	}
}
