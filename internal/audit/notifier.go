package audit

import (
	"context"
	"sync"

	"go.uber.org/zap"

	"github.com/lebendig13/metrics/internal/logger"
)

type Listener interface {
	Notify(ctx context.Context, e Event) error
}

type Notifier struct {
	mu        sync.RWMutex
	listeners []Listener
}

func NewNotifier() *Notifier {
	return &Notifier{}
}

func (n *Notifier) Subscribe(l Listener) {
	if n == nil || l == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.listeners = append(n.listeners, l)
}

func (n *Notifier) Enabled() bool {
	if n == nil {
		return false
	}
	n.mu.RLock()
	defer n.mu.RUnlock()
	return len(n.listeners) > 0
}

func (n *Notifier) Notify(ctx context.Context, e Event) {
	if n == nil {
		return
	}

	n.mu.RLock()
	listeners := make([]Listener, len(n.listeners))
	copy(listeners, n.listeners)
	n.mu.RUnlock()

	for _, l := range listeners {
		if err := l.Notify(ctx, e); err != nil {
			logger.Log.Error("Audit notify failed", zap.Error(err))
		}
	}
}
