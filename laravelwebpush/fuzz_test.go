package laravelwebpush

import (
	"encoding/json"
	"fmt"
	"testing"
)

func FuzzRouteUnmarshal(f *testing.F) {
	f.Fuzz(func(t *testing.T, data []byte) {
		var route Route
		if err := json.Unmarshal(data, &route); err != nil {
			return
		}
		canonical, err := json.Marshal(route)
		if err != nil {
			t.Fatal(err)
		}
		var again Route
		if err := json.Unmarshal(canonical, &again); err != nil || route != again {
			t.Fatalf("route changed on round trip: %v", err)
		}
		subs := route.Subscriptions()
		if route.IsZero() != (len(subs) == 0) || fmt.Sprintf("%#v", route) != fmt.Sprintf("webpush(%d subscriptions)", len(subs)) {
			t.Fatal("route count or safe formatting changed")
		}
	})
}
