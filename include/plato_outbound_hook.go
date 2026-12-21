package include

// Plato hook (//Plato): lets plato-go add its own outbound types (mogohy, jigsaw). Every registry
// the core uses, to parse a config as well as to start it, comes from OutboundRegistry.

import (
	"sync"

	"github.com/sagernet/sing-box/adapter/outbound"
)

var (
	outboundHooksAccess sync.Mutex
	outboundHooks       []func(registry *outbound.Registry)
)

// RegisterOutboundHook adds a hook that OutboundRegistry runs on each registry it creates, after
// the built-in types. Call it from an init function: registries created earlier are not changed.
func RegisterOutboundHook(hook func(registry *outbound.Registry)) {
	outboundHooksAccess.Lock()
	defer outboundHooksAccess.Unlock()
	outboundHooks = append(outboundHooks, hook)
}

func runOutboundHooks(registry *outbound.Registry) {
	outboundHooksAccess.Lock()
	hooks := outboundHooks[:len(outboundHooks):len(outboundHooks)]
	outboundHooksAccess.Unlock()
	for _, hook := range hooks {
		hook(registry)
	}
}
