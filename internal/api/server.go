// Package api serves garage-manager data as read-only JSON over HTTP.
package api

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/monobilisim/garage-manager/internal/garage"
	"github.com/monobilisim/garage-manager/internal/service"
)

type Options struct {
	Listen      string
	Token       string
	AllowRemote bool
}

// Check validates the options before the server starts.
func (o Options) Check() error {
	if len(o.Token) < 32 {
		return errors.New("api token must be at least 32 characters (e.g. openssl rand -hex 32)")
	}
	host, _, err := net.SplitHostPort(o.Listen)
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", o.Listen, err)
	}
	if ip := net.ParseIP(host); !o.AllowRemote && (ip == nil || !ip.IsLoopback()) && host != "localhost" {
		return fmt.Errorf("listen address %s is not loopback; put a TLS proxy in front or set api.allowRemote", o.Listen)
	}
	return nil
}

// Handler returns the HTTP routes. Every route except /healthz needs the bearer token.
func Handler(svc *service.Service, token string) http.Handler {
	h := &handler{svc: svc}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	auth := func(f http.HandlerFunc) http.HandlerFunc {
		want := []byte("Bearer " + token)
		return func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
				writeError(w, http.StatusUnauthorized, errors.New("missing or invalid bearer token"))
				return
			}
			f(w, r)
		}
	}
	mux.HandleFunc("GET /v1/buckets", auth(h.buckets))
	mux.HandleFunc("GET /v1/buckets/{name}", auth(h.bucket))
	mux.HandleFunc("GET /v1/keys", auth(h.keys))
	mux.HandleFunc("GET /v1/keys/{id}", auth(h.key))
	mux.HandleFunc("GET /v1/cluster", auth(h.cluster))
	mux.HandleFunc("GET /v1/audit", auth(h.audit))
	return mux
}

func Serve(svc *service.Service, o Options) error {
	if err := o.Check(); err != nil {
		return err
	}
	srv := &http.Server{Addr: o.Listen, Handler: Handler(svc, o.Token), ReadHeaderTimeout: 10 * time.Second}
	return srv.ListenAndServe()
}

type handler struct{ svc *service.Service }

// Bucket is the API view of a bucket: sizes in bytes, quota usage in percent (null without a quota).
type Bucket struct {
	Name              string             `json:"name"`
	ID                string             `json:"id"`
	Aliases           []string           `json:"aliases"`
	Created           time.Time          `json:"created"`
	Bytes             int64              `json:"bytes"`
	Objects           int64              `json:"objects"`
	QuotaBytes        *int64             `json:"quotaBytes"`
	QuotaObjects      *int64             `json:"quotaObjects"`
	UsagePercent      *int               `json:"usagePercent"`
	Website           bool               `json:"website"`
	UnfinishedUploads int64              `json:"unfinishedUploads"`
	UnfinishedBytes   int64              `json:"unfinishedMultipartBytes"`
	Customer          string             `json:"customer"`
	Keys              []garage.BucketKey `json:"keys"`
}

func (h *handler) toBucket(b *garage.Bucket) Bucket {
	out := Bucket{
		Name: b.Name(), ID: b.ID, Aliases: b.GlobalAliases, Created: b.Created, Bytes: b.Bytes, Objects: b.Objects,
		QuotaBytes: b.Quotas.MaxSize, QuotaObjects: b.Quotas.MaxObjects, Website: b.WebsiteAccess,
		UnfinishedUploads: b.UnfinishedUploads, UnfinishedBytes: b.UnfinishedMultipartUploadBytes,
		Customer: service.CustomerOf(h.svc.Cfg.Limits.Naming, b.Name()), Keys: b.Keys,
	}
	if p := service.UsagePercent(b); p >= 0 {
		out.UsagePercent = &p
	}
	if out.Keys == nil {
		out.Keys = []garage.BucketKey{}
	}
	return out
}

// buckets lists buckets. Filters: ?customer=telligrup, ?website=true|false, ?noquota=true.
func (h *handler) buckets(w http.ResponseWriter, r *http.Request) {
	bs, err := h.svc.C.ListBucketsInfo(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	q := r.URL.Query()
	out := []Bucket{}
	for i := range bs {
		b := h.toBucket(&bs[i])
		if c := q.Get("customer"); c != "" && b.Customer != c {
			continue
		}
		if v := q.Get("website"); v != "" && (v == "true") != b.Website {
			continue
		}
		if q.Get("noquota") == "true" && b.QuotaBytes != nil {
			continue
		}
		out = append(out, b)
	}
	slices.SortFunc(out, func(a, b Bucket) int { return strings.Compare(a.Name, b.Name) })
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) bucket(w http.ResponseWriter, r *http.Request) {
	b, err := h.svc.C.GetBucket(r.Context(), r.PathValue("name"))
	if err != nil {
		writeError(w, statusOf(err), err)
		return
	}
	writeJSON(w, http.StatusOK, h.toBucket(b))
}

func (h *handler) keys(w http.ResponseWriter, r *http.Request) {
	ks, err := h.svc.C.ListKeys(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	if ks == nil {
		ks = []garage.KeyListItem{}
	}
	writeJSON(w, http.StatusOK, ks)
}

// key never returns the secret key.
func (h *handler) key(w http.ResponseWriter, r *http.Request) {
	k, err := h.svc.C.GetKey(r.Context(), r.PathValue("id"), false)
	if err != nil {
		writeError(w, statusOf(err), err)
		return
	}
	k.SecretAccessKey = nil
	writeJSON(w, http.StatusOK, k)
}

func (h *handler) cluster(w http.ResponseWriter, r *http.Request) {
	health, err := h.svc.C.ClusterHealth(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	status, err := h.svc.C.ClusterStatus(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"health": health, "layoutVersion": status.LayoutVersion, "nodes": status.Nodes})
}

func (h *handler) audit(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.Audit(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	if f == nil {
		f = []service.Finding{}
	}
	writeJSON(w, http.StatusOK, f)
}

func statusOf(err error) int {
	var e *garage.APIError
	if errors.As(err, &e) && e.Status == http.StatusNotFound {
		return http.StatusNotFound
	}
	return http.StatusBadGateway
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
