// Package storage owns reusable database and Redis connection lifecycle helpers.
package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"net"
	"strings"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"

	"example.com/stock-analysis-flow/internal/platform/fault"
)

const (
	defaultSQLMaxOpenConns    = 20
	defaultSQLMaxIdleConns    = 5
	defaultSQLConnMaxLifetime = 30 * time.Minute
	defaultSQLConnMaxIdleTime = 5 * time.Minute
	defaultPingTimeout        = 5 * time.Second
	maxSQLMaxOpenConns        = 128
	defaultRedisPoolSize      = 20
	maxRedisPoolSize          = 128
	maxPingTimeout            = 30 * time.Second
)


type SQLConfig struct {
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
	PingTimeout     time.Duration
}

// DefaultSQLConfig returns conservative pool settings for a single service instance.
func DefaultSQLConfig() SQLConfig {
	return SQLConfig{
		MaxOpenConns:    defaultSQLMaxOpenConns,
		MaxIdleConns:    defaultSQLMaxIdleConns,
		ConnMaxLifetime: defaultSQLConnMaxLifetime,
		ConnMaxIdleTime: defaultSQLConnMaxIdleTime,
		PingTimeout:     defaultPingTimeout,
	}
}

// OpenSQL opens a database from a driver connector, applies bounded pool settings,
// and verifies connectivity before returning ownership to the caller.
func OpenSQL(ctx context.Context, connector driver.Connector, config SQLConfig) (*sql.DB, error) {
	if ctx == nil || connector == nil {
		return nil, fault.New(fault.ClassValidation, "platform.storage.invalid_sql_config", "SQL connection configuration is invalid", nil)
	}
	config, err := normalizeSQLConfig(config)
	if err != nil {
		return nil, fault.New(fault.ClassValidation, "platform.storage.invalid_sql_config", "SQL connection configuration is invalid", err)
	}

	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(config.MaxOpenConns)
	db.SetMaxIdleConns(config.MaxIdleConns)
	db.SetConnMaxLifetime(config.ConnMaxLifetime)
	db.SetConnMaxIdleTime(config.ConnMaxIdleTime)

	pingCtx, cancel := context.WithTimeout(ctx, config.PingTimeout)
	defer cancel()
	if err := PingSQL(pingCtx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// PingSQL verifies an SQL database connection using the caller's deadline.
func PingSQL(ctx context.Context, db *sql.DB) error {
	if ctx == nil || db == nil {
		return fault.New(fault.ClassValidation, "platform.storage.invalid_sql", "SQL database is not configured", nil)
	}
	if err := db.PingContext(ctx); err != nil {
		return dependencyFault("sql", "platform.storage.sql_unavailable", "SQL database is unavailable", err)
	}
	return nil
}

// OpenRedis opens a Redis client and verifies connectivity before returning it.
// The caller owns the returned client's lifecycle and must call Close.
func OpenRedis(ctx context.Context, options redis.Options, pingTimeout time.Duration) (*redis.Client, error) {
	if ctx == nil {
		return nil, fault.New(fault.ClassValidation, "platform.storage.invalid_redis_config", "Redis connection configuration is invalid", nil)
	}
	options, err := normalizeRedisOptions(options)
	if err != nil {
		return nil, fault.New(fault.ClassValidation, "platform.storage.invalid_redis_config", "Redis connection configuration is invalid", err)
	}
	pingTimeout, err = normalizePingTimeout(pingTimeout)
	if err != nil {
		return nil, fault.New(fault.ClassValidation, "platform.storage.invalid_redis_config", "Redis connection configuration is invalid", err)
	}

	client := redis.NewClient(&options)
	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	if err := PingRedis(pingCtx, client); err != nil {
		_ = client.Close()
		return nil, err
	}
	return client, nil
}

// PingRedis verifies Redis connectivity using the caller's deadline.
func PingRedis(ctx context.Context, client *redis.Client) error {
	if ctx == nil || client == nil {
		return fault.New(fault.ClassValidation, "platform.storage.invalid_redis", "Redis client is not configured", nil)
	}
	if err := client.Ping(ctx).Err(); err != nil {
		return dependencyFault("redis", "platform.storage.redis_unavailable", "Redis is unavailable", err)
	}
	return nil
}

func normalizeSQLConfig(config SQLConfig) (SQLConfig, error) {
	defaults := DefaultSQLConfig()
	if config.MaxOpenConns < 0 || config.MaxIdleConns < 0 ||
		config.ConnMaxLifetime < 0 || config.ConnMaxIdleTime < 0 || config.PingTimeout < 0 {
		return config, errors.New("SQL pool settings cannot be negative")
	}
	if config.MaxOpenConns == 0 {
		config.MaxOpenConns = defaults.MaxOpenConns
	}
	if config.MaxIdleConns == 0 {
		config.MaxIdleConns = defaults.MaxIdleConns
	}
	if config.ConnMaxLifetime == 0 {
		config.ConnMaxLifetime = defaults.ConnMaxLifetime
	}
	if config.ConnMaxIdleTime == 0 {
		config.ConnMaxIdleTime = defaults.ConnMaxIdleTime
	}
	if config.PingTimeout == 0 {
		config.PingTimeout = defaults.PingTimeout
	}
	if config.MaxOpenConns > maxSQLMaxOpenConns || config.MaxIdleConns > config.MaxOpenConns {
		return config, errors.New("SQL connection pool limits are invalid")
	}
	if config.PingTimeout > maxPingTimeout {
		return config, errors.New("SQL ping timeout exceeds 30 seconds")
	}
	return config, nil
}

func normalizeRedisOptions(options redis.Options) (redis.Options, error) {
	if strings.TrimSpace(options.Addr) == "" || options.DB < 0 ||
		options.PoolSize < 0 || options.PoolSize > maxRedisPoolSize ||
		options.MaxActiveConns < 0 || options.MaxActiveConns > maxRedisPoolSize ||
		options.MinIdleConns < 0 || options.MaxIdleConns < 0 ||
		options.DialTimeout < 0 || options.ReadTimeout < 0 || options.WriteTimeout < 0 ||
		options.PoolTimeout < 0 || options.ConnMaxIdleTime < 0 || options.ConnMaxLifetime < 0 {
		return options, errors.New("Redis pool and timeout settings are invalid")
	}
	if options.PoolSize == 0 {
		options.PoolSize = defaultRedisPoolSize
	}
	if options.MaxActiveConns == 0 {
		options.MaxActiveConns = maxRedisPoolSize
	}
	if options.MaxIdleConns == 0 {
		options.MaxIdleConns = options.PoolSize
	}
	if options.PoolSize > options.MaxActiveConns ||
		options.MaxIdleConns > options.MaxActiveConns ||
		options.MinIdleConns > options.MaxIdleConns {
		return options, errors.New("Redis connection pool limits are inconsistent")
	}
	return options, nil
}

func normalizePingTimeout(timeout time.Duration) (time.Duration, error) {
	if timeout < 0 {
		return 0, errors.New("ping timeout cannot be negative")
	}
	if timeout == 0 {
		return defaultPingTimeout, nil
	}
	if timeout > maxPingTimeout {
		return 0, errors.New("ping timeout exceeds 30 seconds")
	}
	return timeout, nil
}

func dependencyFault(dependency, code, message string, cause error) *fault.Fault {
	class := fault.ClassUnavailable
	retryable := false
	if errors.Is(cause, context.DeadlineExceeded) {
		class = fault.ClassTimeout
	} else if !errors.Is(cause, context.Canceled) {
		var networkError net.Error
		if errors.As(cause, &networkError) {
			if networkError.Timeout() {
				class = fault.ClassTimeout
			}
			retryable = networkError.Timeout() || networkError.Temporary()
		}
	}
	retryable = retryable || errors.Is(cause, syscall.ECONNREFUSED) ||
		errors.Is(cause, syscall.ECONNRESET) ||
		errors.Is(cause, syscall.ECONNABORTED) ||
		errors.Is(cause, syscall.EPIPE) ||
		errors.Is(cause, syscall.ETIMEDOUT)
	return &fault.Fault{
		Class: class, Code: code, SafeMessage: message,
		Dependency: dependency, Retryable: retryable, Cause: cause,
	}
}
