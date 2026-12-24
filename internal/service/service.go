// Package service holds the operations shared by the CLI and the TUI.
package service

import (
	"context"
	"fmt"

	"github.com/monobilisim/garage-manager/internal/config"
	"github.com/monobilisim/garage-manager/internal/garage"
)

type Service struct {
	C   *garage.Client
	Cfg *config.Config
}

func New(cfg *config.Config) (*Service, error) {
	token, err := cfg.AdminToken()
	if err != nil {
		return nil, err
	}
	return &Service{C: garage.New(cfg.Endpoint, token), Cfg: cfg}, nil
}

type CreateBucketInput struct {
	Name       string
	Quota      string
	Unlimited  bool
	MaxObjects int64
	// Key is an existing key (id or name) to grant; NewKey creates a key named after the bucket.
	Key    string
	NewKey bool
	Perm   garage.Perm
}

type CreateBucketResult struct {
	Bucket   *garage.Bucket `json:"bucket"`
	Key      *garage.Key    `json:"key,omitempty"`
	Warnings []string       `json:"warnings,omitempty"`
}

// ValidateBucket checks name and quota without touching Garage.
func (s *Service) ValidateBucket(in CreateBucketInput) (garage.Quotas, []string, error) {
	warnings, err := CheckName(s.Cfg.Limits.Naming, in.Name)
	if err != nil {
		return garage.Quotas{}, nil, err
	}
	q, err := ResolveQuota(s.Cfg.Limits.Quota, in.Quota, in.Unlimited, in.MaxObjects)
	return q, warnings, err
}

// CreateBucket creates a bucket with its quota and, optionally, a key with permissions.
func (s *Service) CreateBucket(ctx context.Context, in CreateBucketInput) (*CreateBucketResult, error) {
	q, warnings, err := s.ValidateBucket(in)
	if err != nil {
		return nil, err
	}
	res := &CreateBucketResult{Warnings: warnings}
	b, err := s.C.CreateBucket(ctx, in.Name)
	if err != nil {
		return nil, err
	}
	if b, err = s.C.UpdateBucket(ctx, b.ID, garage.UpdateBucketRequest{Quotas: &q}); err != nil {
		return nil, fmt.Errorf("bucket %s created but quota failed: %w", in.Name, err)
	}
	res.Bucket = b

	var key *garage.Key
	switch {
	case in.NewKey:
		name := in.Name
		if key, err = s.C.CreateKey(ctx, garage.UpdateKeyRequest{Name: &name}); err != nil {
			return res, fmt.Errorf("bucket created, key failed: %w", err)
		}
	case in.Key != "":
		if key, err = s.C.GetKey(ctx, in.Key, false); err != nil {
			return res, fmt.Errorf("bucket created, key lookup failed: %w", err)
		}
	default:
		return res, nil
	}
	if err := s.C.AllowBucketKey(ctx, b.ID, key.AccessKeyID, in.Perm); err != nil {
		return res, fmt.Errorf("bucket and key ready, permission failed: %w", err)
	}
	res.Key = key
	res.Bucket, _ = s.C.GetBucket(ctx, b.ID)
	return res, nil
}

// SetQuota changes a bucket's quota within the limits.
func (s *Service) SetQuota(ctx context.Context, name, maxSize string, unlimited bool, maxObjects int64) (*garage.Bucket, error) {
	q, err := ResolveQuota(s.Cfg.Limits.Quota, maxSize, unlimited, maxObjects)
	if err != nil {
		return nil, err
	}
	b, err := s.C.GetBucket(ctx, name)
	if err != nil {
		return nil, err
	}
	return s.C.UpdateBucket(ctx, b.ID, garage.UpdateBucketRequest{Quotas: &q})
}

// DeleteBucket deletes an empty bucket. Garage itself refuses non-empty buckets.
func (s *Service) DeleteBucket(ctx context.Context, name string) error {
	b, err := s.C.GetBucket(ctx, name)
	if err != nil {
		return err
	}
	if b.Objects > 0 {
		return fmt.Errorf("bucket %s is not empty (%d objects)", name, b.Objects)
	}
	return s.C.DeleteBucket(ctx, b.ID)
}
