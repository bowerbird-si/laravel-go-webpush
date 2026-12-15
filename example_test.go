package webpush_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-webpush"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	fmt.Println(webpush.Version != "")
	// Output: true
}
