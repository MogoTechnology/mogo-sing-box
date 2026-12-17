package daemon

// Plato hook (//Plato): lets plato-go reach the running box's context-scoped services (outbound
// manager, traffic manager) without a change in hiddify-core.

import (
	"context"
	"sync"
)

// InstanceHook is called with the context of an instance that has started. It returns a function
// called before that instance closes anything, or nil.
//
// Both are called while the service's lifecycle lock is held: they must not start, reload or stop
// the service. The hook must return at once; closing waits for the returned function.
type InstanceHook func(ctx context.Context) (closing func())

var instanceHooks struct {
	access sync.Mutex
	hooks  []InstanceHook
}

// RegisterInstanceHook adds a hook for every instance started from now on. A hot reload keeps the
// instance and calls no hook.
func RegisterInstanceHook(hook InstanceHook) {
	instanceHooks.access.Lock()
	defer instanceHooks.access.Unlock()
	instanceHooks.hooks = append(instanceHooks.hooks, hook)
}

func (i *Instance) runStartedHooks() {
	instanceHooks.access.Lock()
	hooks := instanceHooks.hooks
	instanceHooks.access.Unlock()
	for _, hook := range hooks {
		if closing := hook(i.ctx); closing != nil {
			i.closingHooks = append(i.closingHooks, closing)
		}
	}
}

func (i *Instance) runClosingHooks() {
	for _, closing := range i.closingHooks {
		closing()
	}
	i.closingHooks = nil
}
