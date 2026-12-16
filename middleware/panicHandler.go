package xtrememdw

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"runtime/debug"

	xtremepkg "github.com/globalxtreme/go-core/v2/pkg"
	xtremeres "github.com/globalxtreme/go-core/v2/response"
	xtremetrace "github.com/globalxtreme/go-core/v2/trace"
)

/**
 * Satu-satunya tempat seluruh error service GX berhenti dan menjadi response.
 *
 * Yang berubah dibanding versi sebelumnya: status HTTP dibaca dari ResponseError.HttpStatus (status.code kini
 * berisi kode Response Catalog, bukan angka HTTP), dan bahasa message serta solution dipilih per request dari
 * header Accept-Language. Client yang tidak mengirim header itu menerima bahasa bawaan (env DEFAULT_LANGUAGE).
 */

func PanicHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}

			res := responseError(recovered)
			res.UseLanguage(xtremeres.RequestLanguage(r))

			w.Header().Set("Content-Type", "application/json")

			// Trace ID dikembalikan ke pemanggil supaya satu error bisa ditelusuri tanpa menebak. Kosong
			// (dan header tidak dipasang) di service yang belum memakai trace ID.
			if traceID := xtremetrace.TraceID(r.Context()); traceID != "" {
				w.Header().Set("X-Trace-Id", traceID)
			}

			// Service yang memakai trace ID mencatat error + stack ke span dan ke log JSON dari sini; service
			// lain tidak terpengaruh karena hook-nya kosong.
			xtremetrace.NotifyPanic(r.Context(), recovered, debug.Stack(), res.Status.Bug)

			fmt.Fprintf(os.Stderr, "panic: %v\n", recovered)
			xtremepkg.LogErrorCtx(r.Context(), recovered, res.Status.Bug)

			w.WriteHeader(res.HttpStatus)

			payload, err := json.Marshal(res)
			if err != nil {
				fmt.Fprintf(os.Stderr, "unable to marshal error response: %v\n", err)

				return
			}

			w.Write(payload)
		}()

		next.ServeHTTP(w, r)
	})
}

/** --- UNEXPORTED FUNCTIONS --- */

func responseError(recovered any) *xtremeres.ResponseError {
	res, ok := recovered.(*xtremeres.ResponseError)
	if !ok || res == nil {
		return &xtremeres.ResponseError{
			HttpStatus: http.StatusInternalServerError,
			Status: xtremeres.StatusError{
				Bug: true,
				Status: xtremeres.Status{
					Message: "An error Occurred.",
				},
			},
		}
	}

	if res.HttpStatus <= 0 {
		res.HttpStatus = http.StatusInternalServerError
	}

	return res
}
