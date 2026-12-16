package xtrememdw

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	xtremeres "github.com/globalxtreme/go-core/v2/response"
)

// useCatalog menulis katalog contoh ke folder sementara dan mengarahkan env ke sana (tanpa Redis).
func useCatalog(t *testing.T) {
	t.Helper()

	entries := []xtremeres.CatalogEntry{
		{
			Service:    "workspaces",
			Code:       "WPS-DR000011",
			StatusId:   2,
			HttpStatus: http.StatusBadRequest,
			Message: map[string]string{
				"en": "Daily report for today can be filled starting at {start}.",
				"id": "Laporan harian hari ini baru bisa diisi mulai pukul {start}.",
			},
			Solution: map[string]string{
				"en": "Please come back after {start}.",
				"id": "Silakan kembali setelah pukul {start}.",
			},
		},
	}

	payload, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "responseCatalog.json"), payload, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("RESPONSE_CATALOG_FILE", dir)
	t.Setenv("SERVICE", "workspaces")
	t.Setenv("DEFAULT_LANGUAGE", "en")
	t.Setenv("STORAGE_DIR", t.TempDir()) // LogError menulis ke STORAGE_DIR/logs
}

// serve menjalankan handler lewat PanicHandler dan mengembalikan status HTTP serta isi status response.
func serve(t *testing.T, language string, handler http.HandlerFunc) (int, map[string]any) {
	t.Helper()

	request := httptest.NewRequest(http.MethodGet, "/x", nil)
	if language != "" {
		request.Header.Set("Accept-Language", language)
	}

	recorder := httptest.NewRecorder()
	PanicHandler(handler).ServeHTTP(recorder, request)

	var payload map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("body bukan JSON: %v (%s)", err, recorder.Body.String())
	}

	status, ok := payload["status"].(map[string]any)
	if !ok {
		t.Fatalf("response tanpa status: %s", recorder.Body.String())
	}

	return recorder.Code, status
}

// Error katalog: status HTTP dari katalog, code berisi kode, bahasa ikut Accept-Language.
func TestPanicHandlerErrorKatalog(t *testing.T) {
	useCatalog(t)

	status, body := serve(t, "id-ID,id;q=0.9", func(w http.ResponseWriter, r *http.Request) {
		xtremeres.Error("WPS-DR000011", "internal", map[string]string{"start": "14:00"})
	})

	if status != http.StatusBadRequest {
		t.Errorf("status HTTP harus 400, dapat %d", status)
	}

	if body["code"] != "WPS-DR000011" {
		t.Errorf("status.code harus kode katalog, dapat %v", body["code"])
	}

	if body["message"] != "Laporan harian hari ini baru bisa diisi mulai pukul 14:00." {
		t.Errorf("message bahasa id salah: %v", body["message"])
	}

	if body["solution"] != "Silakan kembali setelah pukul 14:00." {
		t.Errorf("solution bahasa id salah: %v", body["solution"])
	}
}

// Tanpa Accept-Language: bahasa bawaan service.
func TestPanicHandlerBahasaBawaan(t *testing.T) {
	useCatalog(t)

	_, body := serve(t, "", func(w http.ResponseWriter, r *http.Request) {
		xtremeres.Error("WPS-DR000011", "internal", map[string]string{"start": "14:00"})
	})

	if body["message"] != "Daily report for today can be filled starting at 14:00." {
		t.Errorf("message bahasa bawaan salah: %v", body["message"])
	}
}

// Error tanpa kode katalog (ErrXtreme*, go-identifier, validator) dilayani apa adanya.
func TestPanicHandlerErrorTanpaKode(t *testing.T) {
	useCatalog(t)

	status, body := serve(t, "id", func(w http.ResponseWriter, r *http.Request) {
		xtremeres.ErrXtremeUnauthenticated("token is missing")
	})

	if status != http.StatusUnauthorized {
		t.Errorf("status HTTP harus 401, dapat %d", status)
	}

	if body["code"] != "" || body["message"] != "Unauthenticated." {
		t.Errorf("isi status salah: %v", body)
	}
}

// Panic yang bukan ResponseError: 500 dan ditandai bug.
func TestPanicHandlerPanicTakDikenal(t *testing.T) {
	useCatalog(t)

	status, body := serve(t, "", func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})

	if status != http.StatusInternalServerError || body["bug"] != true {
		t.Errorf("harus 500 + bug, dapat %d %v", status, body)
	}
}

// Tanpa panic, response handler tidak disentuh.
func TestPanicHandlerTanpaPanic(t *testing.T) {
	useCatalog(t)

	recorder := httptest.NewRecorder()

	PanicHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte("ok"))
	})).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/x", nil))

	if recorder.Code != http.StatusCreated || recorder.Body.String() != "ok" {
		t.Errorf("response handler berubah: %d %q", recorder.Code, recorder.Body.String())
	}
}
