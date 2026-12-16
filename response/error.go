package xtremeres

import (
	"net/http"
)

/**
 * Error: cara membentuk response error. Pemanggil hanya menyebut KODE Response Catalog; status HTTP, message, dan
 * solution-nya diambil dari katalog, jadi teks tidak ditulis dua kali (di kode dan di katalog).
 *
 * Fungsi ini panic seperti Error versi sebelumnya: eksekusi berhenti dan transaction ikut rollback. Pemakainya
 * tetap internal/pkg/error ({domain}.go) di tiap service, bukan service atau handler.
 *
 * Kode yang tidak ada di katalog (Redis mati dan berkas cadangan belum ada) tidak membuat service berhenti:
 * status 500 dengan pesan umum, dan status.code tetap berisi kodenya sehingga masih bisa ditelusuri.
 *
 * ErrorStatus adalah bentuk lama (status HTTP + teks ditulis di kode), dipertahankan untuk error yang belum punya
 * kode katalog: ErrXtreme* di bawah, go-identifier, dan validator. Response-nya sama, hanya status.code kosong.
 */

const errorFallbackHttpStatus = http.StatusInternalServerError

const errorFallbackMessage = "An error occurred."

func Error(code string, internalMsg string, params ...map[string]string) {
	ErrorOf("", code, internalMsg, params...)
}

// ErrorOf: Error untuk kode milik katalog service lain (kunci service di katalog, mis. "workspaces").
func ErrorOf(service string, code string, internalMsg string, params ...map[string]string) {
	panic(newError(service, code, internalMsg, errorParams(params)))
}

// ErrorStatus: error tanpa kode katalog. httpStatus dipakai apa adanya dan teksnya ditulis pemanggil.
func ErrorStatus(httpStatus int, message string, internalMsg string, bug bool, attributes any) {
	panic(&ResponseError{
		HttpStatus: httpStatus,
		Status: StatusError{
			Bug: bug,
			Status: Status{
				Message:     message,
				InternalMsg: internalMsg,
				Attributes:  attributes,
			},
		},
	})
}

func ErrXtremeUnauthenticated(internalMsg string) {
	ErrorStatus(http.StatusUnauthorized, "Unauthenticated.", internalMsg, false, nil)
}

func ErrXtremeBadRequest(internalMsg string) {
	ErrorStatus(http.StatusBadRequest, "Bad request!", internalMsg, false, nil)
}

func ErrXtremePayloadVeryLarge(internalMsg string) {
	ErrorStatus(http.StatusRequestEntityTooLarge, "Your payload very large!", internalMsg, false, nil)
}

func ErrXtremeValidation(attributes []interface{}) {
	ErrorStatus(http.StatusBadRequest, "Missing Required Parameter", "", false, attributes)
}

func ErrXtremeNotFound(internalMsg string) {
	ErrorStatus(http.StatusNotFound, "Data not found", internalMsg, false, nil)
}

func ErrXtremeUploadFile(internalMsg string) {
	ErrorStatus(http.StatusInternalServerError, "Unable to upload file", internalMsg, false, nil)
}

func ErrXtremeDeleteFile(internalMsg string) {
	ErrorStatus(http.StatusInternalServerError, "Unable to delete file", internalMsg, false, nil)
}

func ErrXtremeUUID(internalMsg string) {
	ErrorStatus(http.StatusInternalServerError, "Unable to generate uuid", internalMsg, false, nil)
}

func ErrXtremeAPI(internalMsg string) {
	ErrorStatus(http.StatusInternalServerError, "Calling external api is invalid!", internalMsg, false, nil)
}

func ErrXtremeRabbitMQMessageGet(internalMsg string) {
	ErrorStatus(http.StatusNotFound, "RabbitMQ message not found", internalMsg, false, nil)
}

func ErrXtremeRabbitMQMessageDeliveryGet(internalMsg string) {
	ErrorStatus(http.StatusNotFound, "RabbitMQ message delivery not found", internalMsg, false, nil)
}

func ErrXtremeRabbitMQMessageDeliveryValidation(internalMsg string) {
	ErrorStatus(http.StatusBadRequest, "RabbitMQ message delivery form invalid", internalMsg, false, nil)
}

func ErrXtremeRabbitMQAsyncWorkflowGet(internalMsg string) {
	ErrorStatus(http.StatusNotFound, "RabbitMQ async workflow not found", internalMsg, false, nil)
}

func ErrXtremeRabbitMQAsyncWorkflowSave(internalMsg string) {
	ErrorStatus(http.StatusInternalServerError, "Unable to create rabbitMQ async workflow", internalMsg, false, nil)
}

func ErrXtremeRabbitMQAsyncWorkflowValidation(internalMsg string) {
	ErrorStatus(http.StatusBadRequest, "RabbitMQ async workflow form invalid", internalMsg, false, nil)
}

func ErrXtremeRabbitMQAsyncWorkflowStepGet(internalMsg string) {
	ErrorStatus(http.StatusNotFound, "RabbitMQ async workflow step not found", internalMsg, false, nil)
}

func ErrXtremeRabbitMQAsyncWorkflowStepSave(internalMsg string) {
	ErrorStatus(http.StatusInternalServerError, "Unable to create rabbitMQ async workflow step", internalMsg, false, nil)
}

func ErrXtremeRabbitMQAsyncWorkflowStepValidation(internalMsg string) {
	ErrorStatus(http.StatusBadRequest, "RabbitMQ async workflow step form invalid", internalMsg, false, nil)
}

/** --- UNEXPORTED FUNCTIONS --- */

func errorParams(params []map[string]string) map[string]string {
	if len(params) == 0 {
		return nil
	}

	return params[0]
}

func newError(service string, code string, internalMsg string, params map[string]string) *ResponseError {
	catalog := Catalog{}

	if service == "" {
		service = catalog.Service()
	}

	res := &ResponseError{
		HttpStatus: errorFallbackHttpStatus,
		Params:     params,
		Status: StatusError{
			Status: Status{
				Code:        code,
				Message:     errorFallbackMessage,
				InternalMsg: internalMsg,
			},
		},
	}

	entry := catalog.Find(service, code)
	if entry == nil {
		return res
	}

	res.Entry = entry

	if entry.HttpStatus > 0 {
		res.HttpStatus = entry.HttpStatus
	}

	// Bahasa bawaan dipasang di sini supaya error di luar HTTP (consumer, command, job) tetap punya teks;
	// PanicHandler menggantinya dengan bahasa yang diminta client bila request memakai Accept-Language.
	if message := catalog.Text(entry.Message, params); message != "" {
		res.Status.Message = message
	}

	res.Status.Solution = catalog.Text(entry.Solution, params)

	return res
}
