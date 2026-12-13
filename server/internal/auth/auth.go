package auth

import (
	"context"
	"errors"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
	"rmm.local/server/internal/platform"
	"time"
)

type Claims struct {
	Role string `json:"role"`
	jwt.RegisteredClaims
}
type Service struct {
	DB    *pgxpool.Pool
	Redis *redis.Client
	Key   []byte
	TTL   time.Duration
}

func (s Service) Bootstrap(ctx context.Context, user, pass string) error {
	if len(pass) < 14 || len(pass) > 72 {
		return platform.ErrInvalid
	}
	h, e := bcrypt.GenerateFromPassword([]byte(pass), 12)
	if e != nil {
		return e
	}
	_, e = s.DB.Exec(ctx, `INSERT INTO users(username,password_hash,role) VALUES($1,$2,'admin') ON CONFLICT(username) DO NOTHING`, user, string(h))
	return e
}
func (s Service) Login(ctx context.Context, user, pass string) (string, error) {
	var id, h, role string
	var active bool
	e := s.DB.QueryRow(ctx, `SELECT id::text,password_hash,role,active FROM users WHERE username=$1`, user).Scan(&id, &h, &role, &active)
	if errors.Is(e, pgx.ErrNoRows) {
		return "", platform.ErrUnauthorized
	}
	if e != nil {
		return "", e
	}
	if !active || bcrypt.CompareHashAndPassword([]byte(h), []byte(pass)) != nil {
		return "", platform.ErrUnauthorized
	}
	jti, e := platform.Secret()
	if e != nil {
		return "", e
	}
	now := time.Now()
	c := Claims{role, jwt.RegisteredClaims{Issuer: "rmm-go", Subject: id, Audience: jwt.ClaimStrings{"rmm-api"}, ID: jti, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(s.TTL))}}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(s.Key)
}
func (s Service) Verify(ctx context.Context, raw string) (*Claims, error) {
	c := new(Claims)
	t, e := jwt.ParseWithClaims(raw, c, func(*jwt.Token) (any, error) { return s.Key, nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("rmm-go"), jwt.WithAudience("rmm-api"), jwt.WithExpirationRequired())
	if e != nil || !t.Valid || c.ID == "" || c.Subject == "" {
		return nil, platform.ErrUnauthorized
	}
	n, e := s.Redis.Exists(ctx, "rmm:revoked:"+c.ID).Result()
	if e != nil {
		return nil, e
	}
	if n != 0 {
		return nil, platform.ErrUnauthorized
	}
	var active bool
	e = s.DB.QueryRow(ctx, `SELECT role,active FROM users WHERE id=$1`, c.Subject).Scan(&c.Role, &active)
	if errors.Is(e, pgx.ErrNoRows) || e == nil && !active {
		return nil, platform.ErrUnauthorized
	}
	if e != nil {
		return nil, e
	}
	return c, nil
}
func (s Service) Logout(ctx context.Context, c *Claims) error {
	ttl := time.Until(c.ExpiresAt.Time)
	if ttl <= 0 {
		return nil
	}
	return s.Redis.Set(ctx, "rmm:revoked:"+c.ID, "1", ttl).Err()
}

var limiter = redis.NewScript(`local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('PEXPIRE',KEYS[1],ARGV[1]) end; return n`)

func (s Service) Limit(ctx context.Context, key string, max int64, window time.Duration) (bool, error) {
	n, e := limiter.Run(ctx, s.Redis, []string{"rmm:rate:" + key}, window.Milliseconds()).Int64()
	return n <= max, e
}
func Allowed(role, need string) bool {
	levels := map[string]int{"viewer": 1, "operator": 2, "admin": 3}
	return levels[role] >= levels[need] && levels[need] > 0
}
