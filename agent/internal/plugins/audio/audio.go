// Package audio controls the system volume, mute and default devices through pactl
// (works with PipeWire's pulse compatibility and with PulseAudio).
package audio

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/execx"
)

const maxVolume = 1.5

type Plugin struct {
	pb.UnimplementedAudioServer
	Run execx.Func
}

func New() *Plugin { return &Plugin{Run: execx.Run} }

func (p *Plugin) Name() string                     { return "audio" }
func (p *Plugin) Permission() string               { return "media" }
func (p *Plugin) Register(s grpc.ServiceRegistrar) { pb.RegisterAudioServer(s, p) }

type pactlDevice struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Mute        bool   `json:"mute"`
	Volume      map[string]struct {
		Percent string `json:"value_percent"`
	} `json:"volume"`
}

// avgVolume averages the channels' percentages ("45%") into 0..1.5.
func (d pactlDevice) avgVolume() float64 {
	var sum float64
	n := 0
	for _, c := range d.Volume {
		v, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(c.Percent), "%"), 64)
		if err == nil {
			sum += v
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n) / 100
}

func kind(input bool) (list, def string) {
	if input {
		return "sources", "source"
	}
	return "sinks", "sink"
}

func (p *Plugin) devices(ctx context.Context, input bool) ([]*pb.AudioDevice, error) {
	list, def := kind(input)
	out, err := p.Run(ctx, "", "pactl", "--format=json", "list", list)
	if err != nil {
		return nil, fmt.Errorf("pactl: %v %s", err, strings.TrimSpace(string(out)))
	}
	var raw []pactlDevice
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("cannot read pactl output: %v", err)
	}
	defName := ""
	if d, err := p.Run(ctx, "", "pactl", "get-default-"+def); err == nil {
		defName = strings.TrimSpace(string(d))
	}
	var res []*pb.AudioDevice
	for _, d := range raw {
		if input && strings.HasSuffix(d.Name, ".monitor") { // "what you hear" loopbacks are not microphones
			continue
		}
		res = append(res, &pb.AudioDevice{Name: d.Name, Description: d.Description, Volume: d.avgVolume(), Muted: d.Mute, IsDefault: d.Name == defName})
	}
	return res, nil
}

func (p *Plugin) state(ctx context.Context) (*pb.AudioState, error) {
	outs, err := p.devices(ctx, false)
	if err != nil {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	ins, _ := p.devices(ctx, true) // a laptop without a microphone is fine
	return &pb.AudioState{Outputs: outs, Inputs: ins}, nil
}

func (p *Plugin) GetState(ctx context.Context, _ *pb.Empty) (*pb.AudioState, error) {
	return p.state(ctx)
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9._:+@=-]{1,200}$`)

// target returns the pactl device argument: the default alias, or a name that exists.
func (p *Plugin) target(ctx context.Context, input bool, name string) (string, error) {
	_, def := kind(input)
	if name == "" {
		return "@DEFAULT_" + strings.ToUpper(def) + "@", nil
	}
	if !nameRe.MatchString(name) || strings.HasPrefix(name, "-") {
		return "", status.Error(codes.InvalidArgument, "bad device name")
	}
	devs, err := p.devices(ctx, input)
	if err != nil {
		return "", status.Error(codes.FailedPrecondition, err.Error())
	}
	for _, d := range devs {
		if d.Name == name {
			return name, nil
		}
	}
	return "", status.Error(codes.NotFound, "no such device")
}

func (p *Plugin) pactl(ctx context.Context, args ...string) error {
	if out, err := p.Run(ctx, "", "pactl", args...); err != nil {
		return status.Errorf(codes.FailedPrecondition, "pactl: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (p *Plugin) SetVolume(ctx context.Context, r *pb.AudioVolume) (*pb.AudioState, error) {
	v := r.GetVolume()
	if v < 0 || v > maxVolume || v != v {
		return nil, status.Error(codes.InvalidArgument, "volume must be between 0 and 1.5")
	}
	t, err := p.target(ctx, r.GetInput(), r.GetName())
	if err != nil {
		return nil, err
	}
	_, def := kind(r.GetInput())
	if err := p.pactl(ctx, "set-"+def+"-volume", t, fmt.Sprintf("%d%%", int(v*100+0.5))); err != nil {
		return nil, err
	}
	return p.state(ctx)
}

func (p *Plugin) SetMute(ctx context.Context, r *pb.AudioMute) (*pb.AudioState, error) {
	t, err := p.target(ctx, r.GetInput(), r.GetName())
	if err != nil {
		return nil, err
	}
	_, def := kind(r.GetInput())
	val := "0"
	if r.GetMuted() {
		val = "1"
	}
	if err := p.pactl(ctx, "set-"+def+"-mute", t, val); err != nil {
		return nil, err
	}
	return p.state(ctx)
}

// SetDefault makes a device the default and moves running streams onto it.
func (p *Plugin) SetDefault(ctx context.Context, r *pb.AudioDefault) (*pb.AudioState, error) {
	if r.GetName() == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}
	t, err := p.target(ctx, r.GetInput(), r.GetName())
	if err != nil {
		return nil, err
	}
	_, def := kind(r.GetInput())
	if err := p.pactl(ctx, "set-default-"+def, t); err != nil {
		return nil, err
	}
	streams, move := "sink-inputs", "move-sink-input"
	if r.GetInput() {
		streams, move = "source-outputs", "move-source-output"
	}
	if out, err := p.Run(ctx, "", "pactl", "list", "short", streams); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if f := strings.Fields(line); len(f) > 0 {
				if _, err := strconv.Atoi(f[0]); err == nil {
					p.Run(ctx, "", "pactl", move, f[0], t) // best effort
				}
			}
		}
	}
	return p.state(ctx)
}
