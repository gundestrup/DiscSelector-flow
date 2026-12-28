package web

import (
	"io"
	"net/http"
	"sync"
	"time"
)

// Pages counts the pages that are open. Each keeps a request to /api/alive
// running, which ends when its window is closed. When the last one has been gone
// for Grace, longer than reloading takes, Gone is called.
type Pages struct {
	Grace time.Duration
	Gone  func()          // nil when closing the pages does not matter
	Done  <-chan struct{} // closed when the program stops, which must not wait for the pages

	mu    sync.Mutex
	open  int
	timer *time.Timer
}

func (p *Pages) add(n int) {
	if p.Gone == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.open += n
	if p.timer != nil {
		p.timer.Stop()
	}
	if p.open == 0 {
		p.timer = time.AfterFunc(p.Grace, p.Gone)
	}
}

// alive is answered until the page or the program goes.
func (p *Pages) alive(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(w, "retry: 1000\n\n")
	if err := http.NewResponseController(w).Flush(); err != nil {
		return
	}
	p.add(1)
	defer p.add(-1)
	select {
	case <-r.Context().Done():
	case <-p.Done:
	}
}
