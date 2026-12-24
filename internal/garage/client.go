// Package garage is a small client for the Garage Admin API v2.
package garage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	endpoint string
	token    string
	http     *http.Client
}

func New(endpoint, token string) *Client {
	return &Client{endpoint: strings.TrimRight(endpoint, "/"), token: token, http: &http.Client{Timeout: 60 * time.Second}}
}

// APIError is a non-2xx answer from Garage.
type APIError struct {
	Op      string `json:"-"`
	Status  int
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("garage: %s (%d %s)", e.Message, e.Status, e.Code)
	}
	return fmt.Sprintf("garage: HTTP %d", e.Status)
}

// Call sends a request to /v2/<op>. A nil body sends GET, otherwise POST.
// It is exported so every Admin API endpoint stays reachable, typed or not.
func (c *Client) Call(ctx context.Context, op string, query url.Values, body, out any) error {
	method := http.MethodGet
	var rd io.Reader
	if body != nil {
		method = http.MethodPost
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	u := c.endpoint + "/v2/" + op
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		e := &APIError{Op: op, Status: resp.StatusCode}
		_ = json.Unmarshal(data, e)
		return e
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	if raw, ok := out.(*json.RawMessage); ok {
		*raw = data
		return nil
	}
	return json.Unmarshal(data, out)
}

func q(kv ...string) url.Values {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v
}

// empty is sent as the body of POST calls that take no body.
var empty = struct{}{}

// Buckets

func (c *Client) ListBuckets(ctx context.Context) ([]BucketListItem, error) {
	var out []BucketListItem
	return out, c.Call(ctx, "ListBuckets", nil, nil, &out)
}

func (c *Client) ListBucketsInfo(ctx context.Context) ([]Bucket, error) {
	var out []Bucket
	return out, c.Call(ctx, "ListBucketsInfo", nil, nil, &out)
}

// GetBucket finds a bucket by global alias, falling back to id or search.
func (c *Client) GetBucket(ctx context.Context, nameOrID string) (*Bucket, error) {
	var out Bucket
	err := c.Call(ctx, "GetBucketInfo", q("globalAlias", nameOrID), nil, &out)
	if e, ok := err.(*APIError); ok && e.Status == http.StatusNotFound {
		err = c.Call(ctx, "GetBucketInfo", q("search", nameOrID), nil, &out)
	}
	return &out, err
}

func (c *Client) CreateBucket(ctx context.Context, globalAlias string) (*Bucket, error) {
	var out Bucket
	return &out, c.Call(ctx, "CreateBucket", nil, map[string]any{"globalAlias": globalAlias}, &out)
}

func (c *Client) UpdateBucket(ctx context.Context, id string, req UpdateBucketRequest) (*Bucket, error) {
	var out Bucket
	return &out, c.Call(ctx, "UpdateBucket", q("id", id), req, &out)
}

func (c *Client) DeleteBucket(ctx context.Context, id string) error {
	return c.Call(ctx, "DeleteBucket", q("id", id), empty, nil)
}

func (c *Client) AddBucketAlias(ctx context.Context, bucketID, alias string) error {
	return c.Call(ctx, "AddBucketAlias", nil, map[string]string{"bucketId": bucketID, "globalAlias": alias}, nil)
}

func (c *Client) RemoveBucketAlias(ctx context.Context, bucketID, alias string) error {
	return c.Call(ctx, "RemoveBucketAlias", nil, map[string]string{"bucketId": bucketID, "globalAlias": alias}, nil)
}

func (c *Client) CleanupIncompleteUploads(ctx context.Context, bucketID string, olderThan time.Duration) (int64, error) {
	var out struct {
		UploadsDeleted int64 `json:"uploadsDeleted"`
	}
	err := c.Call(ctx, "CleanupIncompleteUploads", nil, map[string]any{"bucketId": bucketID, "olderThanSecs": int64(olderThan.Seconds())}, &out)
	return out.UploadsDeleted, err
}

// Keys

func (c *Client) ListKeys(ctx context.Context) ([]KeyListItem, error) {
	var out []KeyListItem
	return out, c.Call(ctx, "ListKeys", nil, nil, &out)
}

// GetKey finds a key by id or name search.
func (c *Client) GetKey(ctx context.Context, idOrName string, showSecret bool) (*Key, error) {
	var out Key
	v := q("search", idOrName)
	if showSecret {
		v.Set("showSecretKey", "true")
	}
	return &out, c.Call(ctx, "GetKeyInfo", v, nil, &out)
}

func (c *Client) CreateKey(ctx context.Context, req UpdateKeyRequest) (*Key, error) {
	var out Key
	return &out, c.Call(ctx, "CreateKey", nil, req, &out)
}

func (c *Client) ImportKey(ctx context.Context, name, accessKeyID, secret string) (*Key, error) {
	var out Key
	return &out, c.Call(ctx, "ImportKey", nil, map[string]string{"name": name, "accessKeyId": accessKeyID, "secretAccessKey": secret}, &out)
}

func (c *Client) UpdateKey(ctx context.Context, id string, req UpdateKeyRequest) (*Key, error) {
	var out Key
	return &out, c.Call(ctx, "UpdateKey", q("id", id), req, &out)
}

func (c *Client) DeleteKey(ctx context.Context, id string) error {
	return c.Call(ctx, "DeleteKey", q("id", id), empty, nil)
}

func (c *Client) AllowBucketKey(ctx context.Context, bucketID, keyID string, p Perm) error {
	return c.Call(ctx, "AllowBucketKey", nil, PermChange{BucketID: bucketID, AccessKeyID: keyID, Permissions: p}, nil)
}

func (c *Client) DenyBucketKey(ctx context.Context, bucketID, keyID string, p Perm) error {
	return c.Call(ctx, "DenyBucketKey", nil, PermChange{BucketID: bucketID, AccessKeyID: keyID, Permissions: p}, nil)
}

// Admin tokens

func (c *Client) ListAdminTokens(ctx context.Context) ([]AdminToken, error) {
	var out []AdminToken
	return out, c.Call(ctx, "ListAdminTokens", nil, nil, &out)
}

func (c *Client) CurrentAdminToken(ctx context.Context) (*AdminToken, error) {
	var out AdminToken
	return &out, c.Call(ctx, "GetCurrentAdminTokenInfo", nil, nil, &out)
}

// Cluster

func (c *Client) ClusterHealth(ctx context.Context) (*ClusterHealth, error) {
	var out ClusterHealth
	return &out, c.Call(ctx, "GetClusterHealth", nil, nil, &out)
}

func (c *Client) ClusterStatus(ctx context.Context) (*ClusterStatus, error) {
	var out ClusterStatus
	return &out, c.Call(ctx, "GetClusterStatus", nil, nil, &out)
}

func (c *Client) ClusterStatistics(ctx context.Context) (*ClusterStatistics, error) {
	var out ClusterStatistics
	return &out, c.Call(ctx, "GetClusterStatistics", nil, nil, &out)
}

func (c *Client) ClusterLayout(ctx context.Context) (*ClusterLayout, error) {
	var out ClusterLayout
	return &out, c.Call(ctx, "GetClusterLayout", nil, nil, &out)
}

// BlockErrors returns block errors per node id ("*" asks every node).
func (c *Client) BlockErrors(ctx context.Context) (map[string][]BlockError, error) {
	var out struct {
		Success map[string][]BlockError `json:"success"`
		Error   map[string]string       `json:"error"`
	}
	if err := c.Call(ctx, "ListBlockErrors", q("node", "*"), nil, &out); err != nil {
		return nil, err
	}
	if len(out.Error) > 0 {
		for node, msg := range out.Error {
			return out.Success, fmt.Errorf("node %s: %s", node, msg)
		}
	}
	return out.Success, nil
}
