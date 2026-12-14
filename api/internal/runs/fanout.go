package runs

import (
	"log"
	"sync"
)

// fanout delivers steps to in-process subscribers. It is shared by every Store.
type fanout struct {
	mu   sync.Mutex
	subs map[string]map[chan Step]struct{}
}

func newFanout() *fanout {
	return &fanout{subs: map[string]map[chan Step]struct{}{}}
}

func (f *fanout) subscribe(id string) (<-chan Step, func()) {
	ch := make(chan Step, 64)
	f.mu.Lock()
	if f.subs[id] == nil {
		f.subs[id] = map[chan Step]struct{}{}
	}
	f.subs[id][ch] = struct{}{}
	f.mu.Unlock()
	return ch, func() {
		f.mu.Lock()
		delete(f.subs[id], ch)
		if len(f.subs[id]) == 0 {
			delete(f.subs, id)
		}
		f.mu.Unlock()
	}
}

func (f *fanout) publish(id string, s Step) {
	f.mu.Lock()
	subs := make([]chan Step, 0, len(f.subs[id]))
	for ch := range f.subs[id] {
		subs = append(subs, ch)
	}
	f.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- s:
		default: // slow subscriber: drop rather than block ingest
			log.Printf("dropped step for slow subscriber: run %s seq %d", id, s.Seq)
		}
	}
}
