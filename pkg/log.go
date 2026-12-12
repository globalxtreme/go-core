package xtremepkg

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"os"
	"runtime/debug"
	"sync"
	"time"

	log2 "github.com/globalxtreme/go-core/v2/grpc/pkg/log"
	xtremetrace "github.com/globalxtreme/go-core/v2/trace"
)

type LogForm struct {
	Type            string      `json:"type"`
	DateTime        string      `json:"dateTime"`
	Content         any         `json:"content"`
	Stack           []byte      `json:"stack"`
	Bug             bool        `json:"bug"`
	Payload         interface{} `json:"payload"`
	PerformedBy     string      `json:"performedBy"`
	PerformedByName string      `json:"performedByName"`
	PerformedByType string      `json:"performedByType"`
}

/** --- API LAMA: dipakai service yang belum memakai trace ID, perilakunya tidak berubah --- */

func Log(form LogForm) { LogCtx(nil, form) }

func LogInfo(content any) { LogInfoCtx(nil, content) }

func LogError(content any, bug bool) { LogErrorCtx(nil, content, bug) }

func LogDebug(content any) { LogDebugCtx(nil, content) }

/** --- API BER-CONTEXT: trace_id ikut tercatat bila service memakai trace ID --- */

// LogCtx, LogInfoCtx, LogErrorCtx, dan LogDebugCtx sama persis dengan versi tanpa Ctx,
// hanya menerima context supaya trace_id dan span_id ikut tertulis di log JSON stdout.
// ctx boleh nil: artinya "tidak ada trace", dan hasilnya sama dengan versi lama.

func LogCtx(ctx context.Context, form LogForm) {
	if LogRPCActive {
		message, _ := json.Marshal(form.Content)

		request := log2.LogRequest{
			Service:         os.Getenv("SERVICE"),
			DateTime:        form.DateTime,
			Message:         string(message),
			Type:            form.Type,
			Stack:           form.Stack,
			Bug:             form.Bug,
			PerformedBy:     form.PerformedBy,
			PerformedByName: form.PerformedByName,
			PerformedByType: form.PerformedByType,
		}

		if request.Type == "" {
			request.Type = "INFO"
		}

		if form.Payload != nil {
			payload, _ := json.Marshal(form.Payload)
			request.Payload = payload
		}

		sendLog(&request)
	} else {
		setLogOutput(form.Type, form.Content)
	}

	logStdout(ctx, form.Type, form.Content, form.Stack, form.Bug)
}

func LogInfoCtx(ctx context.Context, content any) {
	logType := "INFO"
	if LogRPCActive {
		message, _ := json.Marshal(content)

		sendLog(&log2.LogRequest{
			Service: os.Getenv("SERVICE"),
			Type:    logType,
			Message: string(message),
		})
	} else {
		setLogOutput(logType, content)
	}

	logStdout(ctx, logType, content, nil, false)
}

func LogErrorCtx(ctx context.Context, content any, bug bool) {
	stack := debug.Stack()

	// Stack mentah ke stderr dipertahankan sebagai perilaku lama. Saat log JSON stdout
	// dinyalakan, stack sudah ikut di dalam satu record JSON yang bisa dicari dengan
	// trace ID, jadi salinan mentahnya (puluhan baris tanpa trace_id) tidak dicetak lagi.
	if !stdoutJSONEnabled() {
		debug.PrintStack()
	}

	logType := "ERROR"
	if LogRPCActive {
		sendLog(&log2.LogRequest{
			Service: os.Getenv("SERVICE"),
			Type:    logType,
			Message: fmt.Sprintf("panic: %v", content),
			Stack:   stack,
			Bug:     bug,
		})
	} else {
		setLogOutput(logType, fmt.Sprintf("panic: %v", content))
		setLogOutput(logType, string(stack))
	}

	logStdout(ctx, logType, fmt.Sprintf("panic: %v", content), stack, bug)
}

func LogDebugCtx(ctx context.Context, content any) {
	logType := "DEBUG"
	if LogRPCActive {
		message, _ := json.Marshal(content)

		sendLog(&log2.LogRequest{
			Service: os.Getenv("SERVICE"),
			Type:    logType,
			Message: string(message),
		})
	} else {
		setLogOutput(logType, content)
	}

	logStdout(ctx, logType, content, nil, false)
}

/** --- UNEXPORTED FUNCTIONS --- */

func sendLog(req *log2.LogRequest) (*log2.LGResponse, error) {
	ctx, cancel := context.WithTimeout(context.Background(), LogRPCTimeout)
	defer cancel()

	return LogRPCClient.Log(ctx, req)
}

var (
	logFileMu     sync.Mutex
	logFileLogger *log.Logger
	logFileName   string

	stdoutOnce   sync.Once
	stdoutLogger *slog.Logger
)

// setLogOutput menulis ke STORAGE_DIR/logs/<tanggal>.log dengan format yang sama persis
// seperti sebelumnya.
//
// Yang berubah: dulu fungsi ini memanggil log.SetOutput(file), yang mengalihkan logger
// GLOBAL milik stdlib ke file itu untuk selamanya. Akibatnya setiap log.Println di mana
// pun dalam proses — termasuk milik library pihak ketiga — ikut pindah ke file begitu
// satu error pertama terjadi, dan hilang dari stdout. Sekarang file punya logger
// sendiri, jadi tidak ada lagi efek samping ke seluruh proses.
func setLogOutput(action string, content any) {
	storageDir := os.Getenv("STORAGE_DIR") + "/logs"
	CheckAndCreateDirectory(storageDir)

	filename := time.Now().Format("2006-01-02") + ".log"

	logFileMu.Lock()
	defer logFileMu.Unlock()

	if logFileLogger == nil || logFileName != filename {
		file, err := os.OpenFile(storageDir+"/"+filename, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil {
			// Gagal menulis log tidak boleh mematikan service (dulu log.Fatal, yang
			// memanggil os.Exit). Di container ber-filesystem read-only hal ini nyata.
			fmt.Fprintf(os.Stderr, "unable to open log file %s: %v\n", filename, err)
			return
		}

		logFileLogger = log.New(file, "", log.LstdFlags)
		logFileName = filename
	}

	logFileLogger.Println(fmt.Sprintf("[%s]:", action), content)
}

// stdoutJSONEnabled: log JSON satu baris ke stdout. Mati secara default, jadi service
// yang belum memakai trace ID tidak berubah sama sekali. Dinyalakan dengan
// LOG_STDOUT_JSON=true (ASA menyalakannya lewat values chart).
func stdoutJSONEnabled() bool { return os.Getenv("LOG_STDOUT_JSON") == "true" }

// logStdout menulis satu record JSON ke stdout, lengkap dengan trace_id dan span_id
// bila service ini memakai trace ID. Inilah yang dibaca Loki/agent log di Kubernetes:
// file .log tetap ditulis seperti biasa untuk kebiasaan lama, stdout untuk yang baru.
func logStdout(ctx context.Context, logType string, content any, stack []byte, bug bool) {
	if !stdoutJSONEnabled() {
		return
	}

	stdoutOnce.Do(func() {
		stdoutLogger = slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})

	attrs := []any{"service", os.Getenv("SERVICE")}

	if traceID, spanID := xtremetrace.IDs(ctx); traceID != "" {
		attrs = append(attrs, "trace_id", traceID, "span_id", spanID)
	}

	if bug {
		attrs = append(attrs, "bug", true)
	}

	if len(stack) > 0 {
		attrs = append(attrs, "stack", string(stack))
	}

	message := fmt.Sprintf("%v", content)

	switch logType {
	case "ERROR":
		stdoutLogger.Error(message, attrs...)
	case "DEBUG":
		stdoutLogger.Debug(message, attrs...)
	default:
		stdoutLogger.Info(message, attrs...)
	}
}
