package laravelwebpush_test

import (
	"fmt"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	"github.com/bowerbird-si/laravel-go-webpush/laravelwebpush"
	laravel "go.laravel.com"
)

func Example() {
	options := laravel.Options{Packages: []laravel.Package{laravelwebpush.New()}}
	message, err := laravelwebpush.FromMessage(webpush.NewMessage().Title("Update available"))
	if err != nil {
		panic(err)
	}
	payload, _ := message.Payload()
	fmt.Println(len(options.Packages))
	fmt.Println(string(payload))
	// Output:
	// 1
	// {"title":"Update available"}
}
