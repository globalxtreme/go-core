package xtremedb

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	xtremetrace "github.com/globalxtreme/go-core/v2/trace"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// JSONLogger adalah logger gorm yang menulis satu baris JSON ke stdout, lengkap dengan
// trace_id bila query dijalankan dengan context yang membawa trace
// (db.WithContext(ctx)). gorm sendiri yang mengantarkan context ke logger-nya, jadi
// tidak ada satu pun query yang perlu diubah untuk mendapatkan ini.
//
// Mati secara default. Dinyalakan dengan DB_LOG_STDOUT=true, jadi service yang belum
// memakai trace ID tetap memakai logger file (lumberjack) seperti sebelumnya.
//
// Yang dicatat: query lambat (di atas SlowThreshold) dan query yang gagal. Semua query
// hanya bila DB_LOG_ALL=true — di dev berguna, di production membanjiri.
type JSONLogger struct {
	SlowThreshold time.Duration
	LogAll        bool
	Level         logger.LogLevel

	log *slog.Logger
}

func NewJSONLogger(slow time.Duration) logger.Interface {
	return &JSONLogger{
		SlowThreshold: slow,
		LogAll:        os.Getenv("DB_LOG_ALL") == "true",
		Level:         logger.Warn,
		log:           slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
}

func (l *JSONLogger) LogMode(level logger.LogLevel) logger.Interface {
	clone := *l
	clone.Level = level

	return &clone
}

func (l *JSONLogger) Info(ctx context.Context, msg string, data ...interface{}) {
	if l.Level < logger.Info {
		return
	}

	l.log.Info(msg, l.attrs(ctx, "data", data)...)
}

func (l *JSONLogger) Warn(ctx context.Context, msg string, data ...interface{}) {
	if l.Level < logger.Warn {
		return
	}

	l.log.Warn(msg, l.attrs(ctx, "data", data)...)
}

func (l *JSONLogger) Error(ctx context.Context, msg string, data ...interface{}) {
	if l.Level < logger.Error {
		return
	}

	l.log.Error(msg, l.attrs(ctx, "data", data)...)
}

func (l *JSONLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	if l.Level <= logger.Silent {
		return
	}

	elapsed := time.Since(begin)
	sql, rows := fc()

	attrs := l.attrs(ctx,
		"sql", sql,
		"rows", rows,
		"duration_ms", float64(elapsed.Nanoseconds())/1e6,
	)

	switch {
	case err != nil && l.Level >= logger.Error && !errors.Is(err, gorm.ErrRecordNotFound):
		l.log.Error("query gagal", append(attrs, "error", err.Error())...)
	case l.SlowThreshold > 0 && elapsed > l.SlowThreshold && l.Level >= logger.Warn:
		l.log.Warn("query lambat", append(attrs, "slow_threshold_ms", l.SlowThreshold.Milliseconds())...)
	case l.LogAll && l.Level >= logger.Info:
		l.log.Info("query", attrs...)
	}
}

func (l *JSONLogger) attrs(ctx context.Context, extra ...any) []any {
	attrs := []any{"service", os.Getenv("SERVICE")}

	if traceID, spanID := xtremetrace.IDs(ctx); traceID != "" {
		attrs = append(attrs, "trace_id", traceID, "span_id", spanID)
	}

	return append(attrs, extra...)
}
