package xtremeres

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// useCatalog menulis katalog contoh ke folder sementara dan mengarahkan env ke sana (tanpa Redis: pool nil,
// jadi katalog dibaca dari berkas cadangan).
func useCatalog(t *testing.T) {
	t.Helper()

	entries := []CatalogEntry{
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
		{
			Service:    "workspaces",
			Code:       "WPS-DR200003",
			StatusId:   1,
			HttpStatus: http.StatusOK,
			Message: map[string]string{
				"en": "Daily report saved.",
				"id": "Laporan harian berhasil disimpan.",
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
}

// Letak berkas: env boleh folder maupun path berkas lengkap, kosong berarti storage/responseCatalog.json.
func TestCatalogFile(t *testing.T) {
	catalog := Catalog{}

	t.Setenv("RESPONSE_CATALOG_FILE", "")

	if file := catalog.File(); file != "storage/responseCatalog.json" {
		t.Errorf("tanpa env harus storage/responseCatalog.json, dapat %q", file)
	}

	t.Setenv("RESPONSE_CATALOG_FILE", "/data/katalog/")

	if file := catalog.File(); file != "/data/katalog/responseCatalog.json" {
		t.Errorf("folder harus dilengkapi nama berkas, dapat %q", file)
	}

	t.Setenv("RESPONSE_CATALOG_FILE", "/etc/gx/katalog.json")

	if file := catalog.File(); file != "/etc/gx/katalog.json" {
		t.Errorf("path berkas harus dipakai apa adanya, dapat %q", file)
	}
}

// Error dari katalog: status HTTP, teks, dan solusi datang dari entry, penanda {nama} diisi params.
func TestErrorFromCatalog(t *testing.T) {
	useCatalog(t)

	res := catchError(t, func() {
		Error("WPS-DR000011", "internal", map[string]string{"start": "14:00"})
	})

	if res.HttpStatus != http.StatusBadRequest {
		t.Errorf("status HTTP harus dari katalog (400), dapat %d", res.HttpStatus)
	}

	if res.Status.Code != "WPS-DR000011" {
		t.Errorf("status.code harus kode katalog, dapat %q", res.Status.Code)
	}

	if res.Status.Message != "Daily report for today can be filled starting at 14:00." {
		t.Errorf("message bahasa bawaan salah: %q", res.Status.Message)
	}

	res.UseLanguage("id")

	if res.Status.Message != "Laporan harian hari ini baru bisa diisi mulai pukul 14:00." {
		t.Errorf("message bahasa id salah: %q", res.Status.Message)
	}

	if res.Status.Solution != "Silakan kembali setelah pukul 14:00." {
		t.Errorf("solution bahasa id salah: %q", res.Status.Solution)
	}
}

// Kode yang tidak ada di katalog tidak menghentikan service: 500 + pesan umum, kode tetap terbawa.
func TestErrorTanpaEntry(t *testing.T) {
	useCatalog(t)

	res := catchError(t, func() { Error("WPS-XX999999", "internal") })

	if res.HttpStatus != http.StatusInternalServerError {
		t.Errorf("kode tak dikenal harus 500, dapat %d", res.HttpStatus)
	}

	if res.Status.Code != "WPS-XX999999" || res.Status.Message != errorFallbackMessage {
		t.Errorf("isi status salah: %+v", res.Status)
	}
}

// Error tanpa kode katalog (ErrXtreme*, go-identifier, validator): status HTTP apa adanya, code kosong.
func TestErrorStatus(t *testing.T) {
	useCatalog(t)

	res := catchError(t, func() { ErrXtremeUnauthenticated("token is missing") })

	if res.HttpStatus != http.StatusUnauthorized || res.Status.Code != "" {
		t.Errorf("isi status salah: http %d, %+v", res.HttpStatus, res.Status)
	}

	if res.Status.Message != "Unauthenticated." {
		t.Errorf("message salah: %q", res.Status.Message)
	}
}

// Response sukses: message dari katalog dan ikut Accept-Language; tanpa Code tetap "Success".
func TestResponseSuccess(t *testing.T) {
	useCatalog(t)

	request := httptest.NewRequest(http.MethodPost, "/daily-reports", nil)
	request.Header.Set("Accept-Language", "id-ID,id;q=0.9")

	status, code := successStatus(t, Response{Code: "WPS-DR200003", Request: request})

	if code != http.StatusOK {
		t.Errorf("sukses harus 200, dapat %d", code)
	}

	if status.Code != "WPS-DR200003" || status.Message != "Laporan harian berhasil disimpan." {
		t.Errorf("status sukses salah: %+v", status)
	}

	status, _ = successStatus(t, Response{})

	if status.Code != "" || status.Message != responseDefaultMessage {
		t.Errorf("tanpa kode harus Success, dapat %+v", status)
	}
}

// Response service yang masih memakai versi lama mengirim "code" berupa angka; client harus tetap bisa membacanya.
func TestStatusUnmarshalKodeLama(t *testing.T) {
	var res ResponseError

	payload := `{"status":{"code":404,"message":"Data not found","internalMsg":"x","attributes":null,"bug":true}}`

	if err := json.Unmarshal([]byte(payload), &res); err != nil {
		t.Fatalf("gagal membaca response lama: %v", err)
	}

	if res.Status.Code != "404" || res.Status.Message != "Data not found" || !res.Status.Bug {
		t.Errorf("isi response lama salah: %+v", res.Status)
	}
}

func TestRequestLanguage(t *testing.T) {
	cases := map[string]string{
		"id-ID,id;q=0.9,en;q=0.8": "id",
		"en-US":                   "en",
		"*":                       "",
		"":                        "",
	}

	for header, want := range cases {
		request := httptest.NewRequest(http.MethodGet, "/x", nil)
		if header != "" {
			request.Header.Set("Accept-Language", header)
		}

		if got := RequestLanguage(request); got != want {
			t.Errorf("Accept-Language %q harus %q, dapat %q", header, want, got)
		}
	}

	if got := RequestLanguage(nil); got != "" {
		t.Errorf("request nil harus kosong, dapat %q", got)
	}
}

/** --- UNEXPORTED FUNCTIONS --- */

func catchError(t *testing.T, fn func()) *ResponseError {
	t.Helper()

	var res *ResponseError

	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				if err, ok := recovered.(*ResponseError); ok {
					res = err

					return
				}

				t.Fatalf("panic bukan *ResponseError: %#v", recovered)
			}
		}()

		fn()
	}()

	if res == nil {
		t.Fatal("fungsi tidak panic")
	}

	return res
}

func successStatus(t *testing.T, res Response) (Status, int) {
	t.Helper()

	recorder := httptest.NewRecorder()
	res.Success(recorder)

	var body struct {
		Status Status `json:"status"`
	}

	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("response bukan JSON yang sah: %v", err)
	}

	return body.Status, recorder.Code
}
