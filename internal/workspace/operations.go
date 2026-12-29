package workspace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

const maxRetainedOperations = 20

type OperationInfo struct {
	ID          string `json:"id"`
	HostID      string `json:"hostId"`
	Kind        string `json:"kind"`
	Target      string `json:"target"`
	Action      string `json:"action"`
	Destructive bool   `json:"destructive"`
	Status      string `json:"status"`
	Message     string `json:"message"`
	StartedAt   string `json:"startedAt"`
	FinishedAt  string `json:"finishedAt"`
}

type trackedOperation struct {
	info   OperationInfo
	cancel context.CancelFunc
}

type operationTracker struct {
	mu      sync.Mutex
	items   map[string]*trackedOperation
	order   []string
	closing bool
}

func newOperationTracker() *operationTracker {
	return &operationTracker{items: map[string]*trackedOperation{}}
}

func (o *operationTracker) begin(parent context.Context, hostID, kind, target, action string, destructive bool) (string, context.Context, func(error, string), error) {
	if parent == nil {
		parent = context.Background()
	}
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", nil, nil, err
	}
	id := hex.EncodeToString(raw[:])

	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closing {
		return "", nil, nil, errors.New("application is closing")
	}
	for _, existing := range o.items {
		if existing.info.Status == "running" &&
			existing.info.HostID == hostID &&
			existing.info.Kind == kind &&
			existing.info.Target == target &&
			(destructive || existing.info.Destructive || kind == "compose") {
			return "", nil, nil, fmt.Errorf("operation %q is already running for %s (%s); wait or cancel it first", existing.info.Action, target, kind)
		}
	}

	ctx, cancel := context.WithCancel(parent)
	entry := &trackedOperation{
		info: OperationInfo{
			ID:          id,
			HostID:      hostID,
			Kind:        kind,
			Target:      target,
			Action:      action,
			Destructive: destructive,
			Status:      "running",
			StartedAt:   time.Now().UTC().Format(time.RFC3339),
		},
		cancel: cancel,
	}
	o.items[id] = entry
	o.order = append(o.order, id)
	o.pruneLocked()

	var once sync.Once
	finish := func(err error, message string) {
		once.Do(func() {
			cancel()
			o.mu.Lock()
			defer o.mu.Unlock()
			cur := o.items[id]
			if cur == nil {
				return
			}
			cur.info.FinishedAt = time.Now().UTC().Format(time.RFC3339)
			switch {
			case cur.info.Status == "cancelled" || errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled):
				cur.info.Status = "cancelled"
				if cur.info.Message == "" {
					cur.info.Message = "Cancelled by user; note remote Docker daemon tasks may still finish server-side."
				}
			case err != nil:
				cur.info.Status = "failed"
				cur.info.Message = truncateUTF8(err.Error(), 1024)
			default:
				cur.info.Status = "completed"
				cur.info.Message = truncateUTF8(message, 512)
			}
			o.pruneLocked()
		})
	}
	return id, ctx, finish, nil
}

func (o *operationTracker) pruneLocked() {
	completed := 0
	for i := len(o.order) - 1; i >= 0; i-- {
		id := o.order[i]
		entry := o.items[id]
		if entry == nil {
			continue
		}
		if entry.info.Status != "running" {
			completed++
			if completed > maxRetainedOperations {
				delete(o.items, id)
			}
		}
	}
	filtered := o.order[:0]
	for _, id := range o.order {
		if o.items[id] != nil {
			filtered = append(filtered, id)
		}
	}
	o.order = filtered
}

func (o *operationTracker) cancel(id string) error {
	o.mu.Lock()
	entry := o.items[id]
	if entry == nil {
		o.mu.Unlock()
		return errors.New("operation not found")
	}
	if entry.info.Status != "running" {
		o.mu.Unlock()
		return errors.New("operation is no longer running")
	}
	entry.info.Status = "cancelled"
	entry.info.Message = "Cancelling…"
	cancel := entry.cancel
	o.mu.Unlock()
	cancel()
	return nil
}

func (o *operationTracker) cancelHost(hostID string) {
	o.mu.Lock()
	var cancels []context.CancelFunc
	for _, entry := range o.items {
		if entry.info.HostID == hostID && entry.info.Status == "running" {
			entry.info.Status = "cancelled"
			entry.info.Message = "Host disconnected"
			cancels = append(cancels, entry.cancel)
		}
	}
	o.mu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

func (o *operationTracker) closeAll() {
	o.mu.Lock()
	o.closing = true
	var cancels []context.CancelFunc
	for _, entry := range o.items {
		if entry.info.Status == "running" {
			entry.info.Status = "cancelled"
			entry.info.Message = "Application closing"
			cancels = append(cancels, entry.cancel)
		}
	}
	o.mu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

func (o *operationTracker) list() []OperationInfo {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]OperationInfo, 0, len(o.order))
	for i := len(o.order) - 1; i >= 0; i-- {
		if entry := o.items[o.order[i]]; entry != nil {
			out = append(out, entry.info)
		}
	}
	return out
}

func (o *operationTracker) clearCompleted() {
	o.mu.Lock()
	defer o.mu.Unlock()
	filtered := o.order[:0]
	for _, id := range o.order {
		entry := o.items[id]
		if entry != nil && entry.info.Status == "running" {
			filtered = append(filtered, id)
		} else {
			delete(o.items, id)
		}
	}
	o.order = filtered
}

func (s *Service) ActiveOperations() []OperationInfo {
	return s.ops.list()
}

func (s *Service) CancelOperation(id string) error {
	return s.ops.cancel(id)
}

func (s *Service) ClearCompletedOperations() {
	s.ops.clearCompleted()
}
