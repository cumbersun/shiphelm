package config

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// PGConf configures one PostgreSQL primary and its shared connection pool.
type PGConf struct {
	Sources         []PGSource
	Replicas        []PGSource    `json:",optional"`
	MaxIdleConns    int           `json:",optional"`
	MaxOpenConns    int           `json:",optional"`
	ConnMaxIdleTime time.Duration `json:",optional"`
	ConnMaxLifetime time.Duration `json:",optional"`
}

type PGSource struct {
	Path     string
	Dbname   string
	Username string
	Password string `json:",optional"`
	Port     int    `json:",default=5432"`
	SslMode  string `json:",default=require"`
	TimeZone string `json:",optional"`
	Driver   string `json:",default=postgres"`
}

func (p *PGConf) UnmarshalJSON(data []byte) error {
	type plain PGConf
	wire := struct {
		plain
		ConnMaxIdleTime durationJSON
		ConnMaxLifetime durationJSON
	}{
		plain:           plain(*p),
		ConnMaxIdleTime: durationJSON(p.ConnMaxIdleTime),
		ConnMaxLifetime: durationJSON(p.ConnMaxLifetime),
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*p = PGConf(wire.plain)
	p.ConnMaxIdleTime = time.Duration(wire.ConnMaxIdleTime)
	p.ConnMaxLifetime = time.Duration(wire.ConnMaxLifetime)
	return nil
}

type durationJSON time.Duration

func (d *durationJSON) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*d = 0
		return nil
	}
	if len(data) > 0 && data[0] == '"' {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		if value == "" {
			*d = 0
			return nil
		}
		duration, err := time.ParseDuration(value)
		if err != nil {
			return err
		}
		*d = durationJSON(duration)
		return nil
	}
	var nanos int64
	if err := json.Unmarshal(data, &nanos); err != nil {
		return err
	}
	*d = durationJSON(nanos)
	return nil
}

func (p PGConf) Validate() error {
	_, err := p.ConnectionString()
	return err
}

// ConnectionString validates the single-primary configuration and escapes DSN components.
func (p PGConf) ConnectionString() (string, error) {
	switch {
	case len(p.Replicas) != 0:
		return "", errors.New("PostgreSQL replicas are unsupported; configure exactly one primary source")
	case len(p.Sources) != 1:
		return "", errors.New("configure exactly one PostgreSQL primary source")
	case p.MaxIdleConns < 0 || p.MaxOpenConns < 0 || p.ConnMaxIdleTime < 0 || p.ConnMaxLifetime < 0:
		return "", errors.New("PostgreSQL pool limits and durations must be nonnegative")
	case p.MaxOpenConns > 0 && p.MaxIdleConns > p.MaxOpenConns:
		return "", errors.New("PostgreSQL MaxIdleConns must not exceed MaxOpenConns")
	}
	source := p.Sources[0]
	if source.Driver != "" && source.Driver != "postgres" {
		return "", errors.New("PostgreSQL source Driver must be postgres")
	}
	if strings.TrimSpace(source.Path) == "" || strings.TrimSpace(source.Dbname) == "" || strings.TrimSpace(source.Username) == "" {
		return "", errors.New("PostgreSQL source Path, Dbname and Username are required")
	}
	port := source.Port
	if port == 0 {
		port = 5432
	}
	if port < 1 || port > 65535 {
		return "", errors.New("PostgreSQL source Port must be between 1 and 65535")
	}
	sslMode := source.SslMode
	if sslMode == "" {
		sslMode = "require"
	}
	switch sslMode {
	case "disable", "require", "verify-ca", "verify-full":
	default:
		return "", errors.New("unsupported PostgreSQL SslMode; use disable, require, verify-ca or verify-full")
	}
	query := url.Values{"sslmode": {sslMode}}
	target := url.URL{
		Scheme: "postgresql", Path: "/" + source.Dbname,
		RawPath: "/" + url.PathEscape(source.Dbname),
		User:    url.UserPassword(source.Username, source.Password),
	}
	if strings.ContainsAny(source.Path, ",\x00\r\n") {
		return "", errors.New("PostgreSQL source Path must identify one host or socket directory")
	}
	if strings.HasPrefix(source.Path, "/") {
		query.Set("host", source.Path)
		query.Set("port", strconv.Itoa(port))
	} else {
		if strings.ContainsAny(source.Path, ",/[]@?#% \t\r\n") ||
			(strings.Contains(source.Path, ":") && net.ParseIP(source.Path) == nil) {
			return "", errors.New("PostgreSQL source Path must be a single host or an absolute Unix socket directory")
		}
		target.Host = net.JoinHostPort(source.Path, strconv.Itoa(port))
	}
	if source.TimeZone != "" {
		query.Set("timezone", source.TimeZone)
	}
	target.RawQuery = query.Encode()
	return target.String(), nil
}

// Connect opens the primary, applies pool limits and verifies startup connectivity.
func (p PGConf) Connect() (*gorm.DB, error) {
	dsn, err := p.ConnectionString()
	if err != nil {
		return nil, err
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(p.MaxOpenConns)
	pool.SetMaxIdleConns(p.MaxIdleConns)
	pool.SetConnMaxIdleTime(p.ConnMaxIdleTime)
	pool.SetConnMaxLifetime(p.ConnMaxLifetime)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.PingContext(ctx); err != nil {
		_ = pool.Close()
		return nil, err
	}
	return db, nil
}
