package xtrememdw

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime/debug"

	xtremepkg "github.com/globalxtreme/go-core/v2/pkg"
	xtremeres "github.com/globalxtreme/go-core/v2/response"
	xtremetrace "github.com/globalxtreme/go-core/v2/trace"
)

func PanicHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				w.Header().Set("Content-Type", "application/json")

				var res *xtremeres.ResponseError
				if panicData, ok := rec.(*xtremeres.ResponseError); ok {
					res = panicData
				} else {
					res = &xtremeres.ResponseError{
						Status: xtremeres.StatusError{
							Bug: true,
							Status: xtremeres.Status{
								Code:    http.StatusInternalServerError,
								Message: "An error Occurred.",
							},
						},
					}
				}

				// Trace ID dikembalikan ke pemanggil supaya satu error bisa ditelusuri
				// tanpa menebak. Kosong (dan header tidak dipasang) di service yang
				// belum memakai trace ID.
				if traceID := xtremetrace.TraceID(r.Context()); traceID != "" {
					w.Header().Set("X-Trace-Id", traceID)
				}

				// Satu-satunya tempat seluruh error service GX berhenti. Service yang
				// memakai trace ID mencatat error + stack ke span dan ke log JSON dari
				// sini; service lain tidak terpengaruh karena hook-nya kosong.
				xtremetrace.NotifyPanic(r.Context(), rec, debug.Stack(), res.Status.Bug)

				fmt.Fprintf(os.Stderr, "panic: %v\n", rec)
				xtremepkg.LogErrorCtx(r.Context(), rec, res.Status.Bug)

				w.WriteHeader(res.Status.Code)

				jsonData, err := json.Marshal(res)
				if err != nil {
					log.Println("Failed to marshal error response:", err)
					return
				}

				w.Write(jsonData)
			}
		}()

		next.ServeHTTP(w, r)
	})
}
