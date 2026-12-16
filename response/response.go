package xtremeres

import (
	"encoding/json"
	"net/http"
)

/**
 * Response sukses. Semua sukses tetap memakai HTTP 200; yang berubah hanya isi status: code berisi kode Response
 * Catalog, bukan angka 200.
 *
 * Handler yang belum punya kode katalog sukses membiarkan Code kosong: status.code ikut kosong dan message-nya
 * "Success", persis seperti versi sebelumnya. Begitu kodenya ada di katalog, handler tinggal mengisi Code.
 *
 * Request diisi handler bersama Code supaya bahasa teksnya ikut Accept-Language, sama seperti response error
 * (PanicHandler). Tanpa Request, teks memakai bahasa bawaan service (env DEFAULT_LANGUAGE).
 */

const responseDefaultMessage = "Success"

type Response struct {
	Code       string
	Request    *http.Request
	Array      []interface{}
	Object     interface{}
	Pagination *any
}

func (res Response) Success(w http.ResponseWriter, args ...string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	result := res.Object
	if len(res.Array) > 0 {
		result = res.Array
	}

	internalMsg := ""
	if len(args) > 0 {
		internalMsg = args[0]
	}

	status := Status{
		Code:        res.Code,
		Message:     responseDefaultMessage,
		InternalMsg: internalMsg,
	}

	if res.Code != "" {
		catalog := Catalog{}
		language := RequestLanguage(res.Request)

		if entry := catalog.Find(catalog.Service(), res.Code); entry != nil {
			if message := catalog.Text(entry.Message, nil, language); message != "" {
				status.Message = message
			}

			status.Solution = catalog.Text(entry.Solution, nil, language)
		}
	}

	if res.Pagination != nil {
		json.NewEncoder(w).Encode(ResponseSuccessWithPagination{
			Status:     status,
			Result:     result,
			Pagination: res.Pagination,
		})

		return
	}

	json.NewEncoder(w).Encode(ResponseSuccess{
		Status: status,
		Result: result,
	})
}
