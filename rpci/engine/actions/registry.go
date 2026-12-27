package actions

import (
	"context"
	"fmt"
	"sync"

	lf "lighthouse-flow-go/protos"
)

// ActionType distinguishes how the engine calls an action each loop tick.
type ActionType string

const (
	// ActionTypeTrigger — execute once and return outputs immediately.
	ActionTypeTrigger ActionType = "TRIGGER"
	// ActionTypeCollect — poll for an async result; return nil outputs while still waiting.
	ActionTypeCollect ActionType = "COLLECT"
)

// ActionFunc is the contract every action must implement.
// COLLECT actions signal "still waiting" by returning (nil, nil).
type ActionFunc func(ctx context.Context, inputs map[string]any, flow *lf.WorkflowDetail) (map[string]any, error)

type registration struct {
	fn         ActionFunc
	actionType ActionType
}

var (
	mu       sync.RWMutex
	registry = map[string]registration{}
)

// RegisterAction registers an action by name. Intended to be called from init() in driver packages.
// Panics on duplicate registration to surface wiring mistakes at startup.
func RegisterAction(name string, actionType ActionType, fn ActionFunc) {
	mu.Lock()
	defer mu.Unlock()
	if _, exists := registry[name]; exists {
		panic(fmt.Sprintf("actions: duplicate registration for %q", name))
	}
	registry[name] = registration{fn: fn, actionType: actionType}
}

// GetAction returns the registered function and type for name.
func GetAction(name string) (ActionFunc, ActionType, error) {
	mu.RLock()
	defer mu.RUnlock()
	r, ok := registry[name]
	if !ok {
		return nil, "", fmt.Errorf("actions: no action registered for %q", name)
	}
	return r.fn, r.actionType, nil
}

// ListRegistered returns all registered action names (useful for debugging/startup logs).
func ListRegistered() []string {
	mu.RLock()
	defer mu.RUnlock()
	names := make([]string, 0, len(registry))
	for k := range registry {
		names = append(names, k)
	}
	return names
}
