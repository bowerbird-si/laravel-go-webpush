package laravelwebpush

import (
	"context"
	"crypto/sha256"
	"fmt"

	webpush "github.com/bowerbird-si/laravel-go-webpush"
	"go.laravel.com/db"
)

// Migration creates the polymorphic table from laravel-notification-channels/webpush's
// push_subscriptions migration. For a named connection, run migrate --database
// with that connection's name.
func Migration(tableName string) db.Migration {
	hash := sha256.Sum256([]byte(tableName))
	prefix := fmt.Sprintf("webpush_%x", hash[:8])
	return db.Migration{
		Name: "2026_12_15_000000_create_" + prefix,
		Run: func(ctx context.Context) error {
			if !tableIdentifier.MatchString(tableName) {
				return ErrInvalidTableName
			}
			conn := db.From(ctx)
			return conn.Schema().Create(ctx, tableName, func(table *db.Blueprint) {
				table.ID()
				ownerType := table.String("subscribable_type")
				ownerID := table.String("subscribable_id")
				table.Index("subscribable_type", "subscribable_id").Name(prefix + "_owner")
				endpoint := table.String("endpoint").Length(webpush.MaxEndpointLength)
				if conn.Dialect() == db.MySQL || conn.Dialect() == db.MariaDB {
					ownerType.Charset("utf8mb4").Collation("utf8mb4_bin")
					ownerID.Charset("utf8mb4").Collation("utf8mb4_bin")
					endpoint.Charset("ascii").Collation("ascii_bin")
				}
				table.Unique("endpoint").Name(prefix + "_endpoint")
				table.String("public_key").Nullable()
				table.String("auth_token").Nullable()
				table.String("content_encoding").Nullable()
				table.Timestamps()
			})
		},
	}
}
