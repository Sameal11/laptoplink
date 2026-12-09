// Package media controls MPRIS players through playerctl.
package media

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
	"github.com/Sameal11/laptoplink/agent/internal/plugins/execx"
)

const sep = "\x1f"

type Plugin struct {
	pb.UnimplementedMediaServer
	Run execx.Func
}

func New() *Plugin { return &Plugin{Run: execx.Run} }

func (p *Plugin) Name() string                     { return "media" }
func (p *Plugin) Permission() string               { return "media" }
func (p *Plugin) Register(s grpc.ServiceRegistrar) { pb.RegisterMediaServer(s, p) }

func (p *Plugin) state(ctx context.Context) (*pb.MediaState, error) {
	out, err := p.Run(ctx, "", "playerctl", "metadata", "--format",
		"{{playerName}}"+sep+"{{status}}"+sep+"{{title}}"+sep+"{{artist}}"+sep+"{{album}}"+sep+"{{position}}"+sep+"{{mpris:length}}")
	if err != nil {
		return &pb.MediaState{}, nil // no player running
	}
	return ParseState(string(out), p.volume(ctx)), nil
}

func (p *Plugin) volume(ctx context.Context) float64 {
	out, err := p.Run(ctx, "", "playerctl", "volume")
	if err != nil {
		return 0
	}
	v, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	return v
}

// ParseState parses the playerctl format string used above.
func ParseState(out string, volume float64) *pb.MediaState {
	f := strings.Split(strings.TrimRight(out, "\r\n"), sep)
	if len(f) < 5 {
		return &pb.MediaState{}
	}
	s := &pb.MediaState{HasPlayer: true, Player: f[0], Status: f[1], Title: f[2], Artist: f[3], Album: f[4], Volume: volume}
	if len(f) >= 7 { // position and length come in microseconds
		if v, err := strconv.ParseFloat(strings.TrimSpace(f[5]), 64); err == nil && v >= 0 {
			s.PositionSeconds = v / 1e6
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(f[6]), 64); err == nil && v >= 0 {
			s.LengthSeconds = v / 1e6
		}
	}
	return s
}

// Seek jumps to an absolute position in the current track.
func (p *Plugin) Seek(ctx context.Context, r *pb.SeekRequest) (*pb.MediaState, error) {
	pos := r.GetPositionSeconds()
	if pos < 0 || pos > 86400 || pos != pos {
		return nil, status.Error(codes.InvalidArgument, "position out of range")
	}
	if out, err := p.Run(ctx, "", "playerctl", "position", fmt.Sprintf("%.1f", pos)); err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "playerctl: %v %s", err, strings.TrimSpace(string(out)))
	}
	return p.state(ctx)
}

func (p *Plugin) GetState(ctx context.Context, _ *pb.Empty) (*pb.MediaState, error) {
	return p.state(ctx)
}

var actions = map[pb.MediaCommand_Action]string{
	pb.MediaCommand_PLAY_PAUSE: "play-pause",
	pb.MediaCommand_PLAY:       "play",
	pb.MediaCommand_PAUSE:      "pause",
	pb.MediaCommand_NEXT:       "next",
	pb.MediaCommand_PREVIOUS:   "previous",
	pb.MediaCommand_STOP:       "stop",
}

func (p *Plugin) Control(ctx context.Context, c *pb.MediaCommand) (*pb.MediaState, error) {
	verb, ok := actions[c.GetAction()]
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "unknown media action")
	}
	if out, err := p.Run(ctx, "", "playerctl", verb); err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "playerctl: %v %s", err, strings.TrimSpace(string(out)))
	}
	return p.state(ctx)
}

func (p *Plugin) SetVolume(ctx context.Context, v *pb.VolumeRequest) (*pb.MediaState, error) {
	vol := v.GetVolume()
	if vol < 0 || vol > 1 || vol != vol {
		return nil, status.Error(codes.InvalidArgument, "volume must be between 0 and 1")
	}
	if out, err := p.Run(ctx, "", "playerctl", "volume", fmt.Sprintf("%.2f", vol)); err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "playerctl: %v %s", err, strings.TrimSpace(string(out)))
	}
	return p.state(ctx)
}
