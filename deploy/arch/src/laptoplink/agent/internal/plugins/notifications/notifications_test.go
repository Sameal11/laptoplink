package notifications

import (
	"strings"
	"testing"

	pb "github.com/Sameal11/laptoplink/agent/gen/laptoplink/v1"
)

const sample = `method call time=1700000000.1 sender=:1.5 -> destination=org.freedesktop.Notifications serial=12 path=/org/freedesktop/Notifications; interface=org.freedesktop.Notifications; member=Notify
   string "Firefox"
   uint32 0
   string "icon"
   string "New mail"
   string "Line one
Line two"
   array [
      string "default"
      string "Open"
   ]
   array [
   ]
   int32 -1
method call time=1700000001.1 sender=:1.6 -> destination=org.freedesktop.Notifications serial=13 path=/org/freedesktop/Notifications; interface=org.freedesktop.Notifications; member=GetCapabilities
   string "ignored"
method call time=1700000002.1 sender=:1.5 -> destination=org.freedesktop.Notifications serial=14 path=/org/freedesktop/Notifications; interface=org.freedesktop.Notifications; member=Notify
   string "Signal"
   uint32 0
   string ""
   string "Alice"
   string "hi"
`

func TestParse(t *testing.T) {
	var got []*pb.NotificationEvent
	if err := Parse(strings.NewReader(sample), func(e *pb.NotificationEvent) { got = append(got, e) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d events", len(got))
	}
	if got[0].App != "Firefox" || got[0].Summary != "New mail" || got[0].Body != "Line one\nLine two" {
		t.Fatalf("%+v", got[0])
	}
	if got[1].App != "Signal" || got[1].Summary != "Alice" || got[1].Body != "hi" {
		t.Fatalf("%+v", got[1])
	}
}
