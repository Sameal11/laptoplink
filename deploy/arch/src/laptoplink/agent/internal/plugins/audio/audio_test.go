package audio

import (
	"context"
	"strings"
	"testing"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
)

const sinks = `[{"name":"alsa_output.speaker","description":"Speakers","mute":false,"volume":{"front-left":{"value_percent":"40%"},"front-right":{"value_percent":"60%"}}},
{"name":"alsa_output.hdmi","description":"HDMI","mute":true,"volume":{"mono":{"value_percent":"100%"}}}]`
const sources = `[{"name":"alsa_input.mic","description":"Mic","mute":false,"volume":{"mono":{"value_percent":"75%"}}},
{"name":"alsa_output.speaker.monitor","description":"Monitor of Speakers","mute":false,"volume":{"mono":{"value_percent":"100%"}}}]`

func fake(calls *[]string) *Plugin {
	return &Plugin{Run: func(_ context.Context, _ string, name string, args ...string) ([]byte, error) {
		*calls = append(*calls, name+" "+strings.Join(args, " "))
		j := strings.Join(args, " ")
		switch {
		case j == "--format=json list sinks":
			return []byte(sinks), nil
		case j == "--format=json list sources":
			return []byte(sources), nil
		case j == "get-default-sink":
			return []byte("alsa_output.speaker\n"), nil
		case j == "get-default-source":
			return []byte("alsa_input.mic\n"), nil
		case j == "list short sink-inputs":
			return []byte("57\tx\ty\n58\tx\ty\n"), nil
		}
		return nil, nil
	}}
}

func TestState(t *testing.T) {
	var calls []string
	st, err := fake(&calls).GetState(context.Background(), &pb.Empty{})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Outputs) != 2 || st.Outputs[0].Volume != 0.5 || !st.Outputs[0].IsDefault || !st.Outputs[1].Muted {
		t.Fatalf("%+v", st.Outputs)
	}
	if len(st.Inputs) != 1 || st.Inputs[0].Name != "alsa_input.mic" { // the .monitor source is hidden
		t.Fatalf("%+v", st.Inputs)
	}
}

func TestSetVolumeAndMute(t *testing.T) {
	var calls []string
	p := fake(&calls)
	ctx := context.Background()
	if _, err := p.SetVolume(ctx, &pb.AudioVolume{Volume: 0.35}); err != nil {
		t.Fatal(err)
	}
	if calls[0] != "pactl set-sink-volume @DEFAULT_SINK@ 35%" {
		t.Fatalf("%v", calls)
	}
	for _, bad := range []float64{-0.1, 1.6} {
		if _, err := p.SetVolume(ctx, &pb.AudioVolume{Volume: bad}); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	calls = nil
	if _, err := p.SetMute(ctx, &pb.AudioMute{Input: true, Muted: true}); err != nil {
		t.Fatal(err)
	}
	if calls[0] != "pactl set-source-mute @DEFAULT_SOURCE@ 1" {
		t.Fatalf("%v", calls)
	}
	for _, bad := range []string{"--help", "no/such", "ghost"} {
		if _, err := p.SetVolume(ctx, &pb.AudioVolume{Name: bad, Volume: 0.5}); err == nil {
			t.Errorf("accepted device %q", bad)
		}
	}
}

func TestSetDefaultMovesStreams(t *testing.T) {
	var calls []string
	p := fake(&calls)
	if _, err := p.SetDefault(context.Background(), &pb.AudioDefault{Name: "alsa_output.hdmi"}); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(calls, "|")
	for _, want := range []string{"pactl set-default-sink alsa_output.hdmi", "pactl move-sink-input 57 alsa_output.hdmi", "pactl move-sink-input 58 alsa_output.hdmi"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in %s", want, all)
		}
	}
	if _, err := p.SetDefault(context.Background(), &pb.AudioDefault{}); err == nil {
		t.Error("empty name accepted")
	}
}
