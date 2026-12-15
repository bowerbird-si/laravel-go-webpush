package laravelwebpush

import (
	"fmt"
	"testing"
)

func FuzzRouteUnmarshal(f *testing.F) {
	f.Fuzz(func(t *testing.T, data []byte) {
		var route Route
		if err := route.UnmarshalQueueJSON(data); err != nil {
			return
		}
		canonical, err := route.MarshalQueueJSON()
		if err != nil {
			t.Fatal(err)
		}
		var again Route
		if err := again.UnmarshalQueueJSON(canonical); err != nil || route != again {
			t.Fatalf("route changed on round trip: %v", err)
		}
		subs := route.Subscriptions()
		if route.IsZero() != (len(subs) == 0) || fmt.Sprintf("%#v", route) != fmt.Sprintf("webpush(%d subscriptions)", len(subs)) {
			t.Fatal("route count or safe formatting changed")
		}
	})
}
