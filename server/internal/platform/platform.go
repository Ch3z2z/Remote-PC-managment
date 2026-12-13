package platform

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"net/http"
	"os"
	"time"
)

var ErrInvalid = errors.New("invalid input")
var ErrUnauthorized = errors.New("unauthorized")
var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")

func Secret() (string, error) {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return hex.EncodeToString(b), nil
}
func Digest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func Env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func Ready(db *pgxpool.Pool, r *redis.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, q *http.Request) {
		ctx, c := context.WithTimeout(q.Context(), 2*time.Second)
		defer c()
		if db.Ping(ctx) != nil || r.Ping(ctx).Err() != nil {
			http.Error(w, "not ready", 503)
			return
		}
		w.Write([]byte("ok"))
	}
}
