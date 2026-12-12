package xtremetrace

import (
	"context"
	"testing"
)

// Yang paling penting dijaga: service yang BELUM memakai trace ID tidak boleh berubah
// perilakunya. Tanpa Register, setiap fungsi harus diam dan tidak menambah apa pun.
func TestTanpaHookTidakMelakukanApaPun(t *testing.T) {
	hooks.Store(nil)

	ctx := context.Background()

	if tp := Traceparent(ctx); tp != "" {
		t.Fatalf("traceparent harus kosong, dapat %q", tp)
	}

	if traceID, spanID := IDs(ctx); traceID != "" || spanID != "" {
		t.Fatalf("id harus kosong, dapat %q/%q", traceID, spanID)
	}

	args := map[string]interface{}{"executionId": 1}
	if got := PutArgs(ctx, args); len(got) != 1 {
		t.Fatalf("payload job tidak boleh bertambah: %v", got)
	}

	// Tidak boleh panic walau hook kosong.
	NotifyPanic(ctx, "apa saja", []byte("stack"), true)
	NotifyPanic(nil, "apa saja", nil, false)

	if Registered() {
		t.Fatal("Registered harus false sebelum Register dipanggil")
	}
}

func TestTraceparentMentahTetapTerbawaTanpaOpenTelemetry(t *testing.T) {
	hooks.Store(nil)

	const tp = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"

	ctx := WithTraceparent(context.Background(), tp)

	if got := Traceparent(ctx); got != tp {
		t.Fatalf("traceparent hilang: %q", got)
	}

	args := PutArgs(ctx, nil)
	if got := ArgsTraceparent(args); got != tp {
		t.Fatalf("traceparent tidak masuk payload job: %q", got)
	}

	if got := Traceparent(ArgsContext(args)); got != tp {
		t.Fatalf("traceparent tidak pulih dari payload job: %q", got)
	}
}

func TestHookDipakaiBilaDiisi(t *testing.T) {
	defer hooks.Store(nil)

	var panicCalled bool
	Register(Hooks{
		IDs: func(context.Context) (string, string) { return "trace-1", "span-1" },
		Inject: func(context.Context) string {
			return "00-11111111111111111111111111111111-2222222222222222-01"
		},
		Extract: func(ctx context.Context, _ string) context.Context { return ctx },
		Panic: func(context.Context, any, []byte, bool) {
			panicCalled = true
		},
	})

	ctx := context.Background()

	if traceID, spanID := IDs(ctx); traceID != "trace-1" || spanID != "span-1" {
		t.Fatalf("hook IDs tidak dipakai: %q/%q", traceID, spanID)
	}

	if TraceID(ctx) != "trace-1" {
		t.Fatal("TraceID tidak memakai hook")
	}

	if Traceparent(ctx) == "" {
		t.Fatal("hook Inject tidak dipakai")
	}

	NotifyPanic(ctx, "boom", nil, true)
	if !panicCalled {
		t.Fatal("hook Panic tidak dipanggil")
	}

	if !Registered() {
		t.Fatal("Registered harus true sesudah Register")
	}
}
