// Package plugins defines the plugin interface used by the agent's gRPC server.
package plugins

import "google.golang.org/grpc"

// Plugin attaches one gRPC service. The server's interceptor checks Permission()
// for every method of that service that has no explicit entry in the policy table.
type Plugin interface {
	Name() string       // "media", "clipboard", ...
	Permission() string // permission string checked by the interceptor
	Register(srv grpc.ServiceRegistrar)
}

// Recorder wraps a registrar and remembers which service each plugin registered.
type Recorder struct {
	grpc.ServiceRegistrar
	Services map[string]string // service name -> permission
	current  string
}

func NewRecorder(r grpc.ServiceRegistrar) *Recorder {
	return &Recorder{ServiceRegistrar: r, Services: map[string]string{}}
}

func (r *Recorder) Add(p Plugin) {
	r.current = p.Permission()
	p.Register(r)
}

func (r *Recorder) RegisterService(d *grpc.ServiceDesc, impl any) {
	r.Services[d.ServiceName] = r.current
	r.ServiceRegistrar.RegisterService(d, impl)
}
