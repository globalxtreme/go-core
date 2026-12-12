// Package xtremetrace adalah titik sambung trace ID untuk seluruh service GX.
//
// go-core SENGAJA tidak mengimpor OpenTelemetry. Service yang belum memakai trace ID
// tidak ikut menanggung dependensinya, tidak perlu menaikkan versi Go, dan perilakunya
// TIDAK BERUBAH SAMA SEKALI: selama tidak ada yang memanggil Register, setiap fungsi di
// paket ini tidak melakukan apa pun dan tidak mengalokasikan apa pun.
//
// Yang disediakan di sini hanya dua hal:
//
//  1. Pembawa (carrier) traceparent berupa string biasa. Trace ID W3C memang cuma
//     string, jadi go-core cukup meneruskannya lewat header HTTP, metadata gRPC,
//     header pesan RabbitMQ, payload job antrean, atau kolom database — tanpa perlu
//     tahu apa pun tentang OpenTelemetry.
//
//  2. Kait (hook) yang DIISI OLEH SERVICE yang memang memakai OpenTelemetry. Contoh
//     pengisinya: ASA, di service/internal/pkg/telemetry.
//
// Pola ini yang membuat satu library bisa melayani dua keadaan sekaligus: service lama
// jalan persis seperti sebelumnya, service yang sudah ber-trace mendapat trace ID di
// log, di span, dan di setiap panggilan keluar.
package xtremetrace

import (
	"context"
	"sync/atomic"
)

const (
	// Header adalah nama header W3C Trace Context. Dipakai sama persis untuk HTTP,
	// metadata gRPC, dan header pesan RabbitMQ.
	Header = "traceparent"

	// StateHeader membawa vendor state W3C (opsional).
	StateHeader = "tracestate"

	// ArgKey adalah nama field traceparent di payload job antrean (gocraft/work), di
	// kolom outbox, dan di data workflow yang dilanjutkan berjam-jam kemudian. Satu
	// konstanta supaya penulis dan pembaca tidak pernah berbeda ejaan.
	ArgKey = "traceparent"
)

// Hooks diisi oleh service yang memakai OpenTelemetry. Field yang dibiarkan nil
// dianggap tidak ada, jadi service boleh mengisi sebagian saja.
type Hooks struct {
	// IDs mengembalikan trace ID dan span ID yang sedang berjalan, atau dua string
	// kosong bila tidak ada. Dipakai untuk menempelkan trace_id ke log.
	IDs func(ctx context.Context) (traceID string, spanID string)

	// Inject mengubah trace yang sedang berjalan menjadi satu nilai header
	// traceparent. Kosong bila tidak ada trace aktif.
	Inject func(ctx context.Context) string

	// Extract memulihkan trace dari nilai header traceparent yang diterima.
	Extract func(ctx context.Context, traceparent string) context.Context

	// Panic dipanggil saat PanicHandler menangkap panic: di sinilah service mencatat
	// error beserta stack ke span (exception) dan ke log ber-trace_id.
	Panic func(ctx context.Context, recovered any, stack []byte, bug bool)
}

type ctxKey struct{}

var hooks atomic.Pointer[Hooks]

// Register dipanggil sekali saat boot oleh service yang memakai trace ID.
// Aman dipanggil dari goroutine mana pun; pembacaan hook memakai atomic.
func Register(h Hooks) { hooks.Store(&h) }

// Registered melaporkan apakah ada service yang sudah mengisi hook.
func Registered() bool { return hooks.Load() != nil }

// Traceparent mengambil nilai header traceparent untuk dikirim keluar: lewat hook bila
// ada trace yang sedang berjalan, kalau tidak lewat nilai mentah yang pernah dititipkan
// WithTraceparent. Kosong berarti "tidak ada trace" — pemanggil tidak boleh mengirim
// header kosong.
func Traceparent(ctx context.Context) string {
	if ctx == nil {
		return ""
	}

	if h := hooks.Load(); h != nil && h.Inject != nil {
		if tp := h.Inject(ctx); tp != "" {
			return tp
		}
	}

	if tp, ok := ctx.Value(ctxKey{}).(string); ok {
		return tp
	}

	return ""
}

// WithTraceparent menitipkan traceparent yang diterima dari luar ke dalam context.
// Bila service sudah mengisi hook Extract, trace-nya sekalian dipulihkan sehingga span
// berikutnya menyambung ke trace pengirim.
func WithTraceparent(ctx context.Context, traceparent string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}

	if traceparent == "" {
		return ctx
	}

	if h := hooks.Load(); h != nil && h.Extract != nil {
		ctx = h.Extract(ctx, traceparent)
	}

	return context.WithValue(ctx, ctxKey{}, traceparent)
}

// IDs mengembalikan trace ID dan span ID yang sedang berjalan. Dua string kosong bila
// service ini belum memakai trace ID.
func IDs(ctx context.Context) (string, string) {
	if ctx == nil {
		return "", ""
	}

	if h := hooks.Load(); h != nil && h.IDs != nil {
		return h.IDs(ctx)
	}

	return "", ""
}

// TraceID adalah IDs() bila yang dibutuhkan hanya trace ID-nya.
func TraceID(ctx context.Context) string {
	traceID, _ := IDs(ctx)
	return traceID
}

// NotifyPanic memberi tahu service bahwa sebuah panic ditangkap, lengkap dengan stack
// aslinya. Tidak melakukan apa pun bila hook belum diisi.
//
// bug menandai apakah panic ini kesalahan program (500) atau error bisnis yang memang
// disengaja (404/400 lewat xtremeres.Error) — supaya validasi yang wajar tidak menandai
// span sebagai error dan tidak membanjiri penyimpanan trace.
func NotifyPanic(ctx context.Context, recovered any, stack []byte, bug bool) {
	if h := hooks.Load(); h != nil && h.Panic != nil {
		if ctx == nil {
			ctx = context.Background()
		}

		h.Panic(ctx, recovered, stack, bug)
	}
}

// PutArgs menitipkan traceparent ke payload job antrean. Tidak menambah apa pun bila
// tidak ada trace yang berjalan, jadi payload job service lama tetap sama persis.
func PutArgs(ctx context.Context, args map[string]interface{}) map[string]interface{} {
	tp := Traceparent(ctx)
	if tp == "" {
		return args
	}

	if args == nil {
		args = map[string]interface{}{}
	}

	args[ArgKey] = tp

	return args
}

// ArgsTraceparent membaca traceparent dari payload job antrean. Kosong bila pengirimnya
// belum memakai trace ID.
func ArgsTraceparent(args map[string]interface{}) string {
	if len(args) == 0 {
		return ""
	}

	if tp, ok := args[ArgKey].(string); ok {
		return tp
	}

	return ""
}

// ArgsContext langsung mengubah payload job menjadi context yang menyambung ke trace
// pengirimnya. Dipakai di awal Consume sebuah job.
func ArgsContext(args map[string]interface{}) context.Context {
	return WithTraceparent(context.Background(), ArgsTraceparent(args))
}
