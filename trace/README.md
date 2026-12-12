# Trace ID di go-core

go-core **tidak** mengimpor OpenTelemetry. Yang ada di sini hanya pembawa traceparent
(string W3C) dan beberapa kait (hook). Akibatnya:

- Service yang belum memakai trace ID: **tidak ada yang berubah**. Tidak ada dependensi
  baru, tidak ada env baru, tidak ada keluaran log baru, tidak ada header baru di pesan
  RabbitMQ maupun panggilan HTTP/gRPC.
- Service yang memakai trace ID: mengisi hook sekali saat boot, lalu trace ID otomatis
  ikut di log, di panggilan keluar, dan di pesan antrean.

## Memasang di sebuah service (yang memakai OpenTelemetry)

```go
xtremetrace.Register(xtremetrace.Hooks{
    IDs: func(ctx context.Context) (string, string) {
        sc := trace.SpanContextFromContext(ctx)
        if !sc.IsValid() {
            return "", ""
        }
        return sc.TraceID().String(), sc.SpanID().String()
    },
    Inject: func(ctx context.Context) string {
        c := propagation.MapCarrier{}
        otel.GetTextMapPropagator().Inject(ctx, c)
        return c["traceparent"]
    },
    Extract: func(ctx context.Context, tp string) context.Context {
        return otel.GetTextMapPropagator().Extract(ctx,
            propagation.MapCarrier{"traceparent": tp})
    },
    Panic: func(ctx context.Context, rec any, stack []byte, bug bool) {
        // catat ke span (RecordError) dan ke log JSON ber-trace_id
    },
})
```

Contoh lengkapnya ada di ASA: `internal/pkg/telemetry/hooks.go`.

## Env

| Env | Default | Arti |
| --- | --- | --- |
| `LOG_STDOUT_JSON` | kosong (mati) | `xtremepkg.Log*` ikut menulis satu record JSON per kejadian ke stdout, dengan `trace_id` bila ada. File `.log` tetap ditulis seperti biasa. |
| `DB_LOG_STDOUT` | kosong (mati) | Logger gorm menulis JSON ke stdout (query gagal + query lambat) dengan `trace_id`. Kosong = file `STORAGE_DIR/logs/<driver>.log` seperti sebelumnya. |
| `DB_LOG_ALL` | kosong (mati) | Ikut mencatat query yang normal. Hanya untuk dev. |

## Yang ikut membawa trace ID

| Jalur | Caranya | Perlu perubahan di service? |
| --- | --- | --- |
| HTTP masuk | middleware service (mis. otelhttp) | ya, sekali |
| Panic / error | `xtrememdw.PanicHandler` → hook `Panic` | tidak |
| Log | `xtremepkg.Log*Ctx` | hanya bila ingin `trace_id` di baris log itu |
| Query SQL | logger gorm membaca ctx dari `db.WithContext(ctx)` | ya, ctx harus sampai ke repository |
| HTTP keluar | `XtremeAPIOption{Context: ctx}` | isi satu field |
| gRPC keluar | `xtremegrpc.OutgoingContext(ctx)` | pakai sebagai ctx pemanggilan |
| gRPC masuk | interceptor bawaan `NewServer` | tidak |
| RabbitMQ kirim | `.WithContext(ctx)` sebelum `Push()` | satu baris |
| RabbitMQ terima | `ConsumeContext` (opsional) | hanya bila mau |
| Antrean (gocraft/work) | `xtremetrace.PutArgs(ctx, args)` dan `ArgsContext(job.Args)` | dua baris |
