package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var pathSegment = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
var redisKeyPrefix = regexp.MustCompile(`^[A-Za-z0-9._:-]+$`)

type Config struct {
	Environment           string
	HTTP                  HTTP
	Database              Database
	Redis                 Redis
	JWT                   JWT
	Logging               Logging
	Snowflake             Snowflake
	PasswordHashWriteMode string
	SMTP                  SMTP
	Upload                Upload
	OutboxRetentionDays   int
	WorkerHealthPort      int
}

type Snowflake struct {
	DatacenterID int
	WorkerID     int
}

// Process selects distinct local node defaults. Explicit IDs always take precedence.
type Process int

const (
	API Process = iota + 1
	Worker
	Seed
)

type HTTP struct {
	SwaggerEnabled    bool
	Addr              string
	APIPrefix         string
	TrustedProxyCIDRs []string
	CORSOrigins       []string
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
}

type Database struct {
	URL              string
	PoolMax          int
	StatementTimeout time.Duration
}

type Redis struct {
	Addr     string
	Password string
	DB       int
	AsynqDB  int
	Prefix   string
}

type JWT struct {
	SingleSignOn     bool
	Secret           string
	RefreshSecret    string
	ExpiresIn        time.Duration
	RefreshExpiresIn time.Duration
	RefreshMode      string
}

type Logging struct {
	Level         string
	Format        string
	Directory     string
	MaxSizeBytes  int
	RetentionDays int
	Compress      bool
	Console       bool
}

func Load() (Config, error) { return LoadFor(API) }

func LoadFor(process Process) (Config, error) { return parseEnv(os.LookupEnv, process) }

// Parse accepts a lookup function so callers can validate configuration without
// changing process environment. Empty values use defaults except secrets.
func Parse(getenv func(string) string) (Config, error) {
	return parseFor(getenv, API)
}

func parseFor(getenv func(string) string, process Process) (Config, error) {
	if getenv == nil {
		return Config{}, fmt.Errorf("environment lookup is nil")
	}
	return parseEnv(func(key string) (string, bool) {
		value := getenv(key)
		return value, value != ""
	}, process)
}

func parseEnv(lookupEnv func(string) (string, bool), process Process) (Config, error) {
	if process != API && process != Worker && process != Seed {
		return Config{}, fmt.Errorf("unknown process")
	}
	getenv := func(key string) string {
		value, _ := lookupEnv(key)
		return value
	}
	env := lookup(getenv)
	value, intValue, boolValue := env.value, env.intValue, env.boolValue
	var c Config
	var err error
	c.Environment = value("APP_ENV", value("NODE_ENV", "development"))
	if c.Environment != "development" && c.Environment != "test" && c.Environment != "production" {
		return c, fmt.Errorf("APP_ENV must be development, test or production")
	}
	if c.HTTP.SwaggerEnabled, err = boolValue("SWAGGER_ENABLED", true); err != nil {
		return c, err
	}
	if c.OutboxRetentionDays, err = intValue("SCHEDULED_TASK_OUTBOX_RETENTION_DAYS", 30, 1, 3650); err != nil {
		return c, err
	}
	if c.WorkerHealthPort, err = intValue("WORKER_HEALTH_PORT", 0, 0, 65535); err != nil {
		return c, err
	}
	c.HTTP.Addr = value("HTTP_ADDR", "127.0.0.1:3000")
	_, port, err := net.SplitHostPort(c.HTTP.Addr)
	if err != nil {
		return c, fmt.Errorf("HTTP_ADDR must be host:port")
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return c, fmt.Errorf("HTTP_ADDR port must be between 1 and 65535")
	}
	c.HTTP.APIPrefix = strings.Trim(value("API_PREFIX", "api"), "/")
	if !pathSegment.MatchString(c.HTTP.APIPrefix) {
		return c, fmt.Errorf("API_PREFIX must be a single path segment")
	}
	// Only an absent variable grants wildcard access. An empty allowlist
	// must survive both dotenv and Compose interpolation.
	origins, set := lookupEnv("CORS_ORIGINS")
	if !set {
		origins = "*"
	}
	c.HTTP.CORSOrigins = splitCSV(origins)
	for _, origin := range c.HTTP.CORSOrigins {
		if origin == "*" {
			continue
		}
		u, e := url.Parse(origin)
		if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return c, fmt.Errorf("CORS_ORIGINS contains an invalid origin")
		}
	}
	c.HTTP.TrustedProxyCIDRs = splitCSV(getenv("TRUST_PROXY_CIDRS"))
	for _, cidr := range c.HTTP.TrustedProxyCIDRs {
		if _, _, e := net.ParseCIDR(cidr); e != nil && net.ParseIP(cidr) == nil {
			return c, fmt.Errorf("TRUST_PROXY_CIDRS contains an invalid CIDR or IP")
		}
	}
	c.HTTP.ReadHeaderTimeout = 5 * time.Second
	c.HTTP.ReadTimeout = 15 * time.Second
	c.HTTP.WriteTimeout = 30 * time.Second
	c.HTTP.IdleTimeout = 60 * time.Second
	if c.Snowflake.DatacenterID, err = intValue("SNOWFLAKE_DATACENTER_ID", 1, 0, 31); err != nil {
		return c, err
	}
	if c.Snowflake.WorkerID, err = intValue("SNOWFLAKE_WORKER_ID", int(process), 0, 31); err != nil {
		return c, err
	}
	c.PasswordHashWriteMode = value("PASSWORD_HASH_WRITE_MODE", "legacy")
	if c.PasswordHashWriteMode != "legacy" && c.PasswordHashWriteMode != "scrypt-v1" {
		return c, fmt.Errorf("PASSWORD_HASH_WRITE_MODE must be legacy or scrypt-v1")
	}
	if c.SMTP, err = parseSMTP(env); err != nil {
		return c, err
	}
	if c.Upload, err = parseUpload(env); err != nil {
		return c, err
	}
	c.Database.URL = getenv("DATABASE_URL")
	if c.Database.PoolMax, err = intValue("DATABASE_POOL_MAX", 20, 1, 1000); err != nil {
		return c, err
	}
	statementMS, err := intValue("DATABASE_STATEMENT_TIMEOUT_MS", 10000, 1, 2147483647)
	if err != nil {
		return c, err
	}
	c.Database.StatementTimeout = time.Duration(statementMS) * time.Millisecond
	c.Redis.Addr = value("REDIS_ADDR", "127.0.0.1:6379")
	if _, port, err = net.SplitHostPort(c.Redis.Addr); err != nil {
		return c, fmt.Errorf("REDIS_ADDR must be host:port")
	}
	p, err = strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return c, fmt.Errorf("REDIS_ADDR port must be between 1 and 65535")
	}
	c.Redis.Password = getenv("REDIS_PASSWORD")
	if c.Redis.DB, err = intValue("REDIS_DB", 0, 0, 15); err != nil {
		return c, err
	}
	if c.Redis.AsynqDB, err = intValue("ASYNQ_REDIS_DB", 1, 0, 15); err != nil {
		return c, err
	}
	if c.Redis.DB == c.Redis.AsynqDB {
		return c, fmt.Errorf("ASYNQ_REDIS_DB must differ from REDIS_DB")
	}
	c.Redis.Prefix = value("REDIS_PREFIX", "go-web:"+c.Environment)
	if len(c.Redis.Prefix) > 64 || !redisKeyPrefix.MatchString(c.Redis.Prefix) || strings.Contains(c.Redis.Prefix, "..") {
		return c, fmt.Errorf("REDIS_PREFIX must be at most 64 characters without spaces or glob characters")
	}
	if c.JWT.SingleSignOn, err = boolValue("LOGIN_SINGLE_SIGN_ON", false); err != nil {
		return c, err
	}
	c.JWT.Secret = getenv("JWT_SECRET")
	c.JWT.RefreshSecret = getenv("JWT_REFRESH_SECRET")
	if c.JWT.Secret != "" && len(c.JWT.Secret) < 32 {
		return c, fmt.Errorf("JWT_SECRET must contain at least 32 bytes")
	}
	if c.JWT.RefreshSecret != "" && len(c.JWT.RefreshSecret) < 32 {
		return c, fmt.Errorf("JWT_REFRESH_SECRET must contain at least 32 bytes")
	}
	if c.JWT.ExpiresIn, err = jwtDuration(value("JWT_EXPIRES_IN", "15m")); err != nil {
		return c, fmt.Errorf("JWT_EXPIRES_IN: %w", err)
	}
	if c.JWT.RefreshExpiresIn, err = jwtDuration(value("JWT_REFRESH_EXPIRES_IN", "7d")); err != nil {
		return c, fmt.Errorf("JWT_REFRESH_EXPIRES_IN: %w", err)
	}
	c.JWT.RefreshMode = value("REFRESH_TOKEN_EXPIRATION_MODE", "sliding")
	if c.JWT.RefreshMode != "fixed" && c.JWT.RefreshMode != "sliding" {
		return c, fmt.Errorf("REFRESH_TOKEN_EXPIRATION_MODE must be fixed or sliding")
	}
	c.Logging.Level = value("LOG_LEVEL", "info")
	if c.Logging.Level != "debug" && c.Logging.Level != "info" && c.Logging.Level != "warn" && c.Logging.Level != "error" {
		return c, fmt.Errorf("LOG_LEVEL must be debug, info, warn or error")
	}
	c.Logging.Format = value("LOG_FORMAT", "json")
	if c.Logging.Format != "json" && c.Logging.Format != "text" {
		return c, fmt.Errorf("LOG_FORMAT must be json or text")
	}
	c.Logging.Directory = value("LOG_DIR", "")
	if c.Logging.MaxSizeBytes, err = intValue("LOG_MAX_FILE_SIZE_BYTES", 20<<20, 1024, 1<<30); err != nil {
		return c, err
	}
	if c.Logging.RetentionDays, err = intValue("LOG_RETENTION_DAYS", 14, 1, 3650); err != nil {
		return c, err
	}
	if c.Logging.Compress, err = boolValue("LOG_COMPRESS", true); err != nil {
		return c, err
	}
	if c.Logging.Console, err = boolValue("LOG_CONSOLE", true); err != nil {
		return c, err
	}
	return c, nil
}

type lookup func(string) string

func (env lookup) value(key, fallback string) string {
	if s := strings.TrimSpace(env(key)); s != "" {
		return s
	}
	return fallback
}

func (env lookup) intValue(key string, fallback, min, max int) (int, error) {
	s := env.value(key, strconv.Itoa(fallback))
	n, err := strconv.Atoi(s)
	if err != nil || n < min || n > max {
		return 0, fmt.Errorf("%s must be between %d and %d", key, min, max)
	}
	return n, nil
}

func (env lookup) boolValue(key string, fallback bool) (bool, error) {
	s := strings.ToLower(env.value(key, strconv.FormatBool(fallback)))
	if s == "1" {
		return true, nil
	}
	if s == "0" {
		return false, nil
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean", key)
	}
	return b, nil
}

func splitCSV(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func jwtDuration(s string) (time.Duration, error) {
	if len(s) < 2 {
		return 0, fmt.Errorf("expected positive duration ending in s, m, h or d")
	}
	unit := s[len(s)-1]
	n, err := strconv.ParseInt(s[:len(s)-1], 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("expected positive duration ending in s, m, h or d")
	}
	mult := time.Second
	switch unit {
	case 's':
	case 'm':
		mult = time.Minute
	case 'h':
		mult = time.Hour
	case 'd':
		mult = 24 * time.Hour
	default:
		return 0, fmt.Errorf("expected positive duration ending in s, m, h or d")
	}
	if n > int64((1<<63-1)/mult) {
		return 0, fmt.Errorf("duration is too large")
	}
	return time.Duration(n) * mult, nil
}
