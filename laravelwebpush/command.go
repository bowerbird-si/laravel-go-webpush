package laravelwebpush

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
)

// VapidKeysGenerateCommand implements the laravel-notification-channels/webpush webpush:vapid command.
type VapidKeysGenerateCommand struct {
	show    bool
	force   bool
	envPath string
}

// Name returns the laravel-notification-channels/webpush Artisan command name.
func (*VapidKeysGenerateCommand) Name() string { return "webpush:vapid" }

// Description describes the laravel-notification-channels/webpush webpush:vapid command.
func (*VapidKeysGenerateCommand) Description() string { return "Generate VAPID keys." }

// Flags declares the laravel-notification-channels/webpush webpush:vapid options and the Go env-file path.
func (g *VapidKeysGenerateCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&g.show, "show", false, "Display the keys")
	flags.BoolVar(&g.force, "force", false, "Allow replacing existing keys in production")
	flags.StringVar(&g.envPath, "env", ".env", "Path to the environment file")
}

// Run generates keys and writes or displays them as laravel-notification-channels/webpush webpush:vapid does.
func (g *VapidKeysGenerateCommand) Run(ctx context.Context, c *console.Console) error {
	keys, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return err
	}
	if g.show {
		c.Line("VAPID_PUBLIC_KEY=" + keys.PublicKey)
		c.Line("VAPID_PRIVATE_KEY=" + keys.PrivateKey)
		return nil
	}
	path := g.envPath
	if path == "" {
		path = ".env"
	}
	unlock, err := lockEnvFile(ctx, path)
	if err != nil {
		return err
	}
	defer unlock()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("laravelwebpush: could not read the environment file")
	}
	defer clear(data)
	updated, exists := replaceVAPIDKeys(string(data), keys)
	if exists && !g.force && config.From(ctx).App.Env == config.Production {
		ok, err := c.Confirm(ctx, "Replace existing VAPID keys?", false)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("laravelwebpush: existing VAPID keys were preserved")
		}
	}
	return writeEnvFile(path, updated)
}

func lockEnvFile(ctx context.Context, path string) (func(), error) {
	// Bound contention so a lock left by an interrupted process fails with
	// an error even when the caller supplied a context with no deadline.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	lock := path + ".lock"
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		file, err := os.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			_ = file.Close()
			return func() { _ = os.Remove(lock) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, errors.New("laravelwebpush: could not lock the environment file")
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("laravelwebpush: could not lock the environment file: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func replaceVAPIDKeys(data string, keys webpush.VAPIDKeyPair) (string, bool) {
	ending := "\n"
	if strings.Contains(data, "\r\n") {
		ending = "\r\n"
	}
	var out strings.Builder
	public, private, populated := false, false, false
	for line := range strings.Lines(data) {
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		name, value, found := strings.Cut(strings.TrimSpace(line), "=")
		name = strings.TrimSpace(strings.TrimPrefix(name, "export "))
		if found {
			switch name {
			case "VAPID_PUBLIC_KEY":
				populated = populated || nonemptyEnvValue(value)
				line = "VAPID_PUBLIC_KEY=" + keys.PublicKey
				public = true
			case "VAPID_PRIVATE_KEY":
				populated = populated || nonemptyEnvValue(value)
				line = "VAPID_PRIVATE_KEY=" + keys.PrivateKey
				private = true
			}
		}
		out.WriteString(line)
		out.WriteString(ending)
	}
	if !public {
		out.WriteString("VAPID_PUBLIC_KEY=" + keys.PublicKey + ending)
	}
	if !private {
		out.WriteString("VAPID_PRIVATE_KEY=" + keys.PrivateKey + ending)
	}
	return out.String(), populated
}

func nonemptyEnvValue(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && value != "\"\"" && value != "''" && !strings.HasPrefix(value, "#")
}

func writeEnvFile(path, data string) error {
	failure := errors.New("laravelwebpush: could not write the environment file")
	file, err := os.CreateTemp(filepath.Dir(path), ".webpush-env-*")
	if err != nil {
		return failure
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := file.WriteString(data); err != nil {
		return failure
	}
	if err := file.Sync(); err != nil {
		return failure
	}
	if err := file.Close(); err != nil {
		return failure
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return failure
	}
	return nil
}

var _ laravel.Command = (*VapidKeysGenerateCommand)(nil)
