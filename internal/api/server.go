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
	Listen string
	// Token, when set, is required as a bearer token.
	Token string
	// AllowedNetworks, when set, limits clients to these networks (CIDR).
	AllowedNetworks []string
}

// Check validates the options before the server starts. The API needs a token, an
// allowed network list, or both; a non-loopback address without allowed networks needs a token.
func (o Options) Check() error {
	if o.Token != "" && len(o.Token) < 32 {
		return errors.New("api token must be at least 32 characters (e.g. openssl rand -hex 32)")
	}
	if _, err := parseNetworks(o.AllowedNetworks); err != nil {
		return err
	}
	if o.Token == "" && len(o.AllowedNetworks) == 0 {
		return errors.New("set an api token, api.allowedNetworks, or both")
	}
	host, _, err := net.SplitHostPort(o.Listen)
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", o.Listen, err)
	}
	if ip := net.ParseIP(host); (ip == nil || !ip.IsLoopback()) && host != "localhost" && len(o.AllowedNetworks) == 0 {
		return fmt.Errorf("listen address %s is not loopback; set api.allowedNetworks", o.Listen)
	}
	return nil
}

func parseNetworks(cidrs []string) ([]*net.IPNet, error) {
	var out []*net.IPNet
	for _, c := range cidrs {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			return nil, fmt.Errorf("invalid network %q in api.allowedNetworks", c)
		}
		out = append(out, n)
	}
	return out, nil
}

// Handler returns the HTTP routes. With a token every route except /healthz needs it;
// with allowed networks every route refuses other client addresses.
func Handler(svc *service.Service, o Options) http.Handler {
	h := &handler{svc: svc}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	auth := func(f http.HandlerFunc) http.HandlerFunc {
		want := []byte("Bearer " + o.Token)
		return func(w http.ResponseWriter, r *http.Request) {
			if o.Token != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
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
	nets, _ := parseNetworks(o.AllowedNetworks)
	if len(nets) == 0 {
		return mux
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if ip == nil || !slices.ContainsFunc(nets, func(n *net.IPNet) bool { return n.Contains(ip) }) {
			writeError(w, http.StatusForbidden, fmt.Errorf("client %s is not in api.allowedNetworks", host))
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func Serve(svc *service.Service, o Options) error {
	if err := o.Check(); err != nil {
		return err
	}
	srv := &http.Server{Addr: o.Listen, Handler: Handler(svc, o), ReadHeaderTimeout: 10 * time.Second}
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
