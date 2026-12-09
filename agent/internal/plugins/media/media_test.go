package media

import (
	"context"
	"errors"
	"strings"
	"testing"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
)

func TestParseState(t *testing.T) {
	s := ParseState("spotify\x1fPlaying\x1fSong\x1fArtist\x1fAlbum\n", 0.5)
	if !s.HasPlayer || s.Player != "spotify" || s.Status != "Playing" || s.Title != "Song" || s.Volume != 0.5 {
		t.Fatalf("%+v", s)
	}
	s = ParseState("p\x1fPlaying\x1ft\x1fa\x1fb\x1f30500000\x1f240000000\n", 0)
	if s.PositionSeconds != 30.5 || s.LengthSeconds != 240 {
		t.Fatalf("%+v", s)
	}
	if ParseState("garbage", 0).HasPlayer {
		t.Fatal("garbage parsed")
	}
}

func TestControlAndVolume(t *testing.T) {
	var calls []string
	p := &Plugin{Run: func(ctx context.Context, stdin, name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		if len(args) > 0 && args[0] == "metadata" {
			return []byte("p\x1fPaused\x1ft\x1fa\x1fb"), nil
		}
		return nil, nil
	}}
	st, err := p.Control(context.Background(), &pb.MediaCommand{Action: pb.MediaCommand_NEXT})
	if err != nil || st.Status != "Paused" || calls[0] != "playerctl next" {
		t.Fatalf("%v %+v %v", err, st, calls)
	}
	if _, err := p.Control(context.Background(), &pb.MediaCommand{}); err == nil {
		t.Fatal("unspecified action accepted")
	}
	if _, err := p.SetVolume(context.Background(), &pb.VolumeRequest{Volume: 1.5}); err == nil {
		t.Fatal("bad volume accepted")
	}
	if _, err := p.SetVolume(context.Background(), &pb.VolumeRequest{Volume: 0.3}); err != nil {
		t.Fatal(err)
	}
	p.Run = func(context.Context, string, string, ...string) ([]byte, error) { return nil, errors.New("no players") }
	if st, _ := p.GetState(context.Background(), &pb.Empty{}); st.HasPlayer {
		t.Fatal("no player expected")
	}
}
