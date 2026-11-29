package client

import "sync"

// Gate is an API that opens later: an app whose node can't open its data runs with a closed one (every call is
// ErrKey), until the user gave the passphrase.
type Gate struct {
	mu  sync.Mutex
	api API // guarded by mu; nil while closed
}

// Open lets calls through to api from now on.
func (g *Gate) Open(api API) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.api = api
}

func (g *Gate) get() API {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.api
}

// Call implements API.
func (g *Gate) Call(method string, params, out any) error {
	if a := g.get(); a != nil {
		return a.Call(method, params, out)
	}
	return ErrKey
}

// CallLong is LongCall on the API behind the gate.
func (g *Gate) CallLong(method string, params, out any) error {
	if a := g.get(); a != nil {
		return LongCall(a, method, params, out)
	}
	return ErrKey
}
