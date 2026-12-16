package xtremeres

import (
	"encoding/json"
	"strconv"
)

/**
 * Bentuk response GX.
 *
 * Perubahan terhadap versi sebelumnya (v2.2.0):
 *   1. status.code berisi KODE RESPONSE CATALOG (string, mis. "WPS-DR000001"), bukan status HTTP. Status HTTP
 *      hanya ada di HTTP header, tempatnya memang di sana.
 *   2. status.solution: saran penyelesaian untuk pemakai, teksnya juga dari katalog.
 *   3. Teks message dan solution tidak lagi ditulis di kode pemanggil: satu kode menentukan status HTTP, message,
 *      dan solution sekaligus (lihat catalog.go dan error.go).
 *   4. Bahasa dipilih per request dari header Accept-Language oleh PanicHandler, bukan dari env DEFAULT_LANGUAGE
 *      untuk semua client sekaligus.
 *
 * Error yang belum punya kode katalog (ErrXtreme* di bawah, go-identifier, validator) tetap dilayani lewat
 * ErrorStatus: status.code-nya kosong dan status HTTP-nya dipakai apa adanya.
 */

type ResponseSuccess struct {
	Status Status `json:"status"`
	Result any    `json:"result"`
}

type ResponseSuccessWithPagination struct {
	Status     Status `json:"status"`
	Result     any    `json:"result"`
	Pagination any    `json:"pagination"`
}

type Status struct {
	Code        string `json:"code"`
	Message     string `json:"message"`
	InternalMsg string `json:"internalMsg"`
	Solution    string `json:"solution"`
	Attributes  any    `json:"attributes"`
}

// UnmarshalJSON: membaca response service yang MASIH memakai go-core lama, yang mengirim "code" berupa angka
// (status HTTP). Tanpa ini, client Private API (api/client.go) gagal membaca response error service lama.
func (s *Status) UnmarshalJSON(data []byte) error {
	type plain Status

	aux := struct {
		Code json.RawMessage `json:"code"`
		*plain
	}{plain: (*plain)(s)}

	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}

	if len(aux.Code) == 0 || string(aux.Code) == "null" {
		return nil
	}

	var code string
	if json.Unmarshal(aux.Code, &code) == nil {
		s.Code = code

		return nil
	}

	var number int
	if json.Unmarshal(aux.Code, &number) == nil {
		s.Code = strconv.Itoa(number)
	}

	return nil
}

type StatusError struct {
	Status
	Bug bool `json:"bug"`
}

// UnmarshalJSON: Status punya UnmarshalJSON sendiri, dan method itu ikut terbawa ke StatusError, sehingga "bug"
// tidak akan terbaca bila tidak dibaca di sini.
func (s *StatusError) UnmarshalJSON(data []byte) error {
	if err := s.Status.UnmarshalJSON(data); err != nil {
		return err
	}

	aux := struct {
		Bug bool `json:"bug"`
	}{}

	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}

	s.Bug = aux.Bug

	return nil
}

/**
 * ResponseError adalah nilai yang di-panic Error(). Field tanpa json tidak ikut dikirim ke client:
 *   HttpStatus -> dipakai PanicHandler untuk WriteHeader (dan error handler di luar HTTP).
 *   Entry, Params -> teks semua bahasa, supaya PanicHandler bisa memilih bahasa sesuai Accept-Language.
 */
type ResponseError struct {
	Status     StatusError       `json:"status"`
	HttpStatus int               `json:"-"`
	Entry      *CatalogEntry     `json:"-"`
	Params     map[string]string `json:"-"`
}

// UseLanguage: mengisi ulang message dan solution dalam bahasa yang diminta client. Bahasa yang tidak ada di
// katalog diabaikan (teks bawaan yang sudah terpasang dipertahankan).
func (res *ResponseError) UseLanguage(language string) {
	if res == nil || res.Entry == nil || language == "" {
		return
	}

	catalog := Catalog{}

	if message := catalog.Text(res.Entry.Message, res.Params, language); message != "" {
		res.Status.Message = message
	}

	if solution := catalog.Text(res.Entry.Solution, res.Params, language); solution != "" {
		res.Status.Solution = solution
	}
}
