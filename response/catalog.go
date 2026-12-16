package xtremeres

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gomodule/redigo/redis"
)

/**
 * Response Catalog: teks response (message dan solution) per bahasa disimpan terpusat di service Workspaces, lalu
 * dibaca service mana pun lewat hash Redis bersama "response-catalog:{service}" (field = kode response).
 *
 * Rantai cadangan saat kode dicari (lihat error.go):
 *   1. Redis -> isi paling baru, ditulis Workspaces setiap kali katalog berubah.
 *   2. Berkas storage/responseCatalog.json -> hasil command response-catalog-pull. Berkas ini TIDAK di-embed di
 *      binary supaya katalog bisa diperbarui tanpa build ulang; path-nya diatur env RESPONSE_CATALOG_FILE
 *      (boleh folder maupun path berkas lengkap), relatif terhadap working directory.
 *   3. Tidak ada lagi: kode yang tidak ada di katalog mana pun menghasilkan pesan umum, bukan teks yang ditulis
 *      ulang di kode pemanggil. Satu kode = satu sumber teks.
 *
 * Redis-nya khusus katalog (env REDIS_WORKSPACE_*: Redis milik service Workspaces, tempat katalog tinggal),
 * bukan Redis queue milik service pemakai. Pool-nya ada di package ini, bukan di xtremepkg, karena xtremepkg
 * sudah mengimpor package ini (pkg/helper.go) dan Go tidak mengizinkan siklus import. Runner yang perlu katalog
 * memanggil InitCatalogRedisPool(); tanpa itu katalog dibaca dari berkas cadangan saja.
 *
 * Redis hanya disentuh saat response error dibentuk, bukan di setiap request, dan kegagalan Redis tidak pernah
 * menghentikan alur: Find mengembalikan nil lalu cadangan berikutnya dipakai.
 */

const catalogPrefix = "response-catalog"

const catalogDefaultLanguage = "en"

const catalogFileName = "responseCatalog.json"

const catalogDefaultFile = "storage/" + catalogFileName

// CatalogRedisPool: koneksi ke Redis katalog. Nil berarti katalog hanya dibaca dari berkas cadangan.
var CatalogRedisPool *redis.Pool

var catalogStored map[string]map[string]CatalogEntry

var catalogStoredFile string

var catalogStoredMutex sync.Mutex

type CatalogEntry struct {
	Service    string            `json:"service"`
	Code       string            `json:"code"`
	StatusId   int               `json:"statusId"`
	HttpStatus int               `json:"httpStatus"`
	Message    map[string]string `json:"message"`
	Solution   map[string]string `json:"solution"`
}

type Catalog struct{}

// InitCatalogRedisPool: pool Redis katalog (env REDIS_WORKSPACE_HOST/PORT/PASSWORD). HOST kosong berarti service
// ini tidak memakai Redis katalog, jadi pool dibiarkan nil dan tidak ada koneksi yang dibuka.
func InitCatalogRedisPool() {
	host := os.Getenv("REDIS_WORKSPACE_HOST")
	if host == "" {
		return
	}

	var err error

	maxActive := 5000
	if value := os.Getenv("REDIS_WORKSPACE_MAX_ACTIVE"); value != "" {
		maxActive, err = strconv.Atoi(value)
		if err != nil {
			log.Panicf("Failed to parse REDIS_WORKSPACE_MAX_ACTIVE env var: %s", err)
		}
	}

	maxIdle := 100
	if value := os.Getenv("REDIS_WORKSPACE_MAX_IDLE"); value != "" {
		maxIdle, err = strconv.Atoi(value)
		if err != nil {
			log.Panicf("Failed to parse REDIS_WORKSPACE_MAX_IDLE env var: %s", err)
		}
	}

	idleTimeout := 180
	if value := os.Getenv("REDIS_WORKSPACE_IDLE_TIMEOUT"); value != "" {
		idleTimeout, err = strconv.Atoi(value)
		if err != nil {
			log.Panicf("Failed to parse REDIS_WORKSPACE_IDLE_TIMEOUT env var: %s", err)
		}
	}

	CatalogRedisPool = &redis.Pool{
		MaxIdle:     maxIdle,
		MaxActive:   maxActive,
		IdleTimeout: time.Duration(idleTimeout) * time.Second,
		Dial: func() (redis.Conn, error) {
			conn, err := redis.Dial("tcp", fmt.Sprintf("%s:%s", host, os.Getenv("REDIS_WORKSPACE_PORT")))
			if err != nil {
				return nil, err
			}

			if password := os.Getenv("REDIS_WORKSPACE_PASSWORD"); password != "" {
				if _, err := conn.Do("AUTH", password); err != nil {
					conn.Close()

					return nil, err
				}
			}

			return conn, nil
		},
	}
}

// Service: kunci mesin service ini (env SERVICE), dipakai sebagai nama hash katalog di Redis.
func (c Catalog) Service() string {
	return os.Getenv("SERVICE")
}

// Language: bahasa bawaan response (env DEFAULT_LANGUAGE), dipakai bila client tidak meminta bahasa tertentu.
func (c Catalog) Language() string {
	language := strings.TrimSpace(os.Getenv("DEFAULT_LANGUAGE"))
	if language == "" {
		return catalogDefaultLanguage
	}

	return language
}

// File: berkas katalog cadangan yang dibaca saat Redis tidak punya kodenya. Env-nya boleh diisi folder
// (mis. "storage") maupun path berkas lengkap (mis. "/etc/gx/responseCatalog.json").
func (c Catalog) File() string {
	file := strings.TrimSpace(os.Getenv("RESPONSE_CATALOG_FILE"))
	if file == "" {
		return catalogDefaultFile
	}

	if strings.HasSuffix(file, "/") {
		return file + catalogFileName
	}

	if info, err := os.Stat(file); err == nil && info.IsDir() {
		return filepath.Join(file, catalogFileName)
	}

	return file
}

// Find: kode dicari di Redis dulu, lalu di berkas cadangan. Nil berarti kode tidak ada di katalog mana pun.
func (c Catalog) Find(service string, code string) *CatalogEntry {
	if service == "" || code == "" {
		return nil
	}

	entry := c.fromRedis(service, code)
	if entry != nil {
		return entry
	}

	return c.fromFile(service, code)
}

// Publish: menulis entri ke Redis (satu hash per service). Dipakai Workspaces setelah katalog berubah.
func (c Catalog) Publish(entries []CatalogEntry) {
	pool := CatalogRedisPool
	if pool == nil || len(entries) == 0 {
		return
	}

	conn := pool.Get()
	defer conn.Close()

	for _, entry := range entries {
		if entry.Service == "" || entry.Code == "" {
			continue
		}

		payload, err := json.Marshal(entry)
		if err != nil {
			continue
		}

		_, _ = conn.Do("HSET", catalogKey(entry.Service), entry.Code, payload)
	}
}

// Forget: menghapus satu kode dari hash service (dipakai saat response dihapus).
func (c Catalog) Forget(service string, code string) {
	pool := CatalogRedisPool
	if pool == nil || service == "" || code == "" {
		return
	}

	conn := pool.Get()
	defer conn.Close()

	_, _ = conn.Do("HDEL", catalogKey(service), code)
}

// Replace: menulis ulang seluruh hash satu service (rekonsiliasi; dipakai command response-catalog-publish).
func (c Catalog) Replace(service string, entries []CatalogEntry) {
	pool := CatalogRedisPool
	if pool == nil || service == "" {
		return
	}

	conn := pool.Get()
	defer conn.Close()

	_, _ = conn.Do("DEL", catalogKey(service))

	c.Publish(entries)
}

// Stored: isi berkas cadangan, dipakai command dan tes untuk memeriksa katalog yang ikut dikirim bersama binary.
func (c Catalog) Stored() []CatalogEntry {
	services := c.load()

	var entries []CatalogEntry
	for _, codes := range services {
		for _, entry := range codes {
			entries = append(entries, entry)
		}
	}

	sort.Slice(entries, func(i int, j int) bool {
		if entries[i].Service != entries[j].Service {
			return entries[i].Service < entries[j].Service
		}

		return entries[i].Code < entries[j].Code
	})

	return entries
}

// Text: memilih teks satu bahasa dan mengisi penanda {nama} dengan params. Bahasa yang diminta client boleh
// dikirim lewat languages; bila kosong dipakai bahasa bawaan (env DEFAULT_LANGUAGE).
func (c Catalog) Text(texts map[string]string, params map[string]string, languages ...string) string {
	if len(texts) == 0 {
		return ""
	}

	language := ""
	if len(languages) > 0 {
		language = languages[0]
	}

	if language == "" {
		language = c.Language()
	}

	text := texts[language]
	if text == "" {
		text = texts[catalogDefaultLanguage]
	}

	if text == "" {
		keys := make([]string, 0, len(texts))
		for key := range texts {
			keys = append(keys, key)
		}

		sort.Strings(keys)

		for _, key := range keys {
			if texts[key] != "" {
				text = texts[key]
				break
			}
		}
	}

	return catalogFill(text, params)
}

// Texts: semua bahasa sekaligus, penandanya sudah diisi (dipakai saat semua bahasa perlu dikirim, mis. ke client
// yang memilih bahasanya sendiri).
func (c Catalog) Texts(texts map[string]string, params map[string]string) map[string]string {
	if len(texts) == 0 {
		return nil
	}

	filled := make(map[string]string, len(texts))
	for language, text := range texts {
		filled[language] = catalogFill(text, params)
	}

	return filled
}

// RequestLanguage: bahasa yang diminta client lewat Accept-Language ("id-ID,id;q=0.9,en;q=0.8" -> "id").
// Kosong berarti client tidak memilih, jadi bahasa bawaan service yang dipakai.
func RequestLanguage(r *http.Request) string {
	if r == nil {
		return ""
	}

	header := strings.TrimSpace(r.Header.Get("Accept-Language"))
	if header == "" || header == "*" {
		return ""
	}

	language := strings.TrimSpace(strings.SplitN(header, ",", 2)[0])
	language = strings.TrimSpace(strings.SplitN(language, ";", 2)[0])
	language = strings.SplitN(language, "-", 2)[0]

	if language == "*" {
		return ""
	}

	return strings.ToLower(language)
}

/** --- UNEXPORTED FUNCTIONS --- */

func catalogKey(service string) string {
	return catalogPrefix + ":" + service
}

func catalogFill(text string, params map[string]string) string {
	if text == "" || len(params) == 0 {
		return text
	}

	for name, value := range params {
		text = strings.ReplaceAll(text, "{"+name+"}", value)
	}

	return text
}

// load: isi berkas cadangan, dibaca sekali lalu disimpan. Berkas dibaca ulang bila path-nya berganti (tes),
// dan berkas yang tidak ada bukan error: katalog hanya kosong.
func (c Catalog) load() map[string]map[string]CatalogEntry {
	file := c.File()

	catalogStoredMutex.Lock()
	defer catalogStoredMutex.Unlock()

	if catalogStored != nil && catalogStoredFile == file {
		return catalogStored
	}

	services := map[string]map[string]CatalogEntry{}

	payload, err := os.ReadFile(file)
	if err == nil {
		var entries []CatalogEntry
		if json.Unmarshal(payload, &entries) == nil {
			for _, entry := range entries {
				if entry.Service == "" || entry.Code == "" {
					continue
				}

				if services[entry.Service] == nil {
					services[entry.Service] = map[string]CatalogEntry{}
				}

				services[entry.Service][entry.Code] = entry
			}
		}
	}

	catalogStored = services
	catalogStoredFile = file

	return services
}

func (c Catalog) fromRedis(service string, code string) *CatalogEntry {
	pool := CatalogRedisPool
	if pool == nil {
		return nil
	}

	conn := pool.Get()
	defer conn.Close()

	reply, err := conn.Do("HGET", catalogKey(service), code)
	if err != nil || reply == nil {
		return nil
	}

	payload, ok := reply.([]byte)
	if !ok {
		return nil
	}

	var entry CatalogEntry
	if json.Unmarshal(payload, &entry) != nil {
		return nil
	}

	return &entry
}

func (c Catalog) fromFile(service string, code string) *CatalogEntry {
	codes, ok := c.load()[service]
	if !ok {
		return nil
	}

	entry, ok := codes[code]
	if !ok {
		return nil
	}

	return &entry
}
