package garage

import (
	"encoding/json"
	"time"
)

type BucketListItem struct {
	ID            string       `json:"id"`
	Created       time.Time    `json:"created"`
	GlobalAliases []string     `json:"globalAliases"`
	LocalAliases  []LocalAlias `json:"localAliases"`
}

type LocalAlias struct {
	AccessKeyID string `json:"accessKeyId"`
	Alias       string `json:"alias"`
}

type Quotas struct {
	MaxSize    *int64 `json:"maxSize"`
	MaxObjects *int64 `json:"maxObjects"`
}

type Perm struct {
	Read  bool `json:"read"`
	Write bool `json:"write"`
	Owner bool `json:"owner"`
}

func (p Perm) String() string {
	s := []byte("---")
	if p.Read {
		s[0] = 'R'
	}
	if p.Write {
		s[1] = 'W'
	}
	if p.Owner {
		s[2] = 'O'
	}
	return string(s)
}

type BucketKey struct {
	AccessKeyID string `json:"accessKeyId"`
	Name        string `json:"name"`
	Permissions Perm   `json:"permissions"`
}

type WebsiteConfig struct {
	IndexDocument string  `json:"indexDocument"`
	ErrorDocument *string `json:"errorDocument"`
}

type Bucket struct {
	ID                             string          `json:"id"`
	Created                        time.Time       `json:"created"`
	GlobalAliases                  []string        `json:"globalAliases"`
	WebsiteAccess                  bool            `json:"websiteAccess"`
	WebsiteConfig                  *WebsiteConfig  `json:"websiteConfig"`
	Keys                           []BucketKey     `json:"keys"`
	Objects                        int64           `json:"objects"`
	Bytes                          int64           `json:"bytes"`
	UnfinishedUploads              int64           `json:"unfinishedUploads"`
	UnfinishedMultipartUploads     int64           `json:"unfinishedMultipartUploads"`
	UnfinishedMultipartUploadBytes int64           `json:"unfinishedMultipartUploadBytes"`
	Quotas                         Quotas          `json:"quotas"`
	CorsRules                      json.RawMessage `json:"corsRules,omitempty"`
	LifecycleRules                 json.RawMessage `json:"lifecycleRules,omitempty"`
}

// Name returns the first global alias, or the id when there is none.
func (b *Bucket) Name() string {
	if len(b.GlobalAliases) > 0 {
		return b.GlobalAliases[0]
	}
	return b.ID
}

type WebsiteAccessUpdate struct {
	Enabled       bool    `json:"enabled"`
	IndexDocument *string `json:"indexDocument,omitempty"`
	ErrorDocument *string `json:"errorDocument,omitempty"`
}

type UpdateBucketRequest struct {
	Quotas         *Quotas              `json:"quotas,omitempty"`
	WebsiteAccess  *WebsiteAccessUpdate `json:"websiteAccess,omitempty"`
	CorsRules      json.RawMessage      `json:"corsRules,omitempty"`
	LifecycleRules json.RawMessage      `json:"lifecycleRules,omitempty"`
}

type KeyListItem struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Created    *time.Time `json:"created"`
	Expiration *time.Time `json:"expiration"`
	Expired    bool       `json:"expired"`
}

type KeyPerm struct {
	CreateBucket bool `json:"createBucket"`
}

type KeyBucket struct {
	ID            string   `json:"id"`
	GlobalAliases []string `json:"globalAliases"`
	LocalAliases  []string `json:"localAliases"`
	Permissions   Perm     `json:"permissions"`
}

type Key struct {
	AccessKeyID     string      `json:"accessKeyId"`
	Name            string      `json:"name"`
	SecretAccessKey *string     `json:"secretAccessKey,omitempty"`
	Created         *time.Time  `json:"created"`
	Expiration      *time.Time  `json:"expiration"`
	Expired         bool        `json:"expired"`
	Permissions     KeyPerm     `json:"permissions"`
	Buckets         []KeyBucket `json:"buckets"`
}

type UpdateKeyRequest struct {
	Name         *string    `json:"name,omitempty"`
	Allow        *KeyPerm   `json:"allow,omitempty"`
	Deny         *KeyPerm   `json:"deny,omitempty"`
	Expiration   *time.Time `json:"expiration,omitempty"`
	NeverExpires bool       `json:"neverExpires,omitempty"`
}

type PermChange struct {
	BucketID    string `json:"bucketId"`
	AccessKeyID string `json:"accessKeyId"`
	Permissions Perm   `json:"permissions"`
}

type AdminToken struct {
	ID         *string    `json:"id"`
	Name       string     `json:"name"`
	Created    *time.Time `json:"created"`
	Expiration *time.Time `json:"expiration"`
	Expired    bool       `json:"expired"`
	Scope      []string   `json:"scope"`
}

type ClusterHealth struct {
	Status           string `json:"status"`
	KnownNodes       int    `json:"knownNodes"`
	ConnectedNodes   int    `json:"connectedNodes"`
	StorageNodes     int    `json:"storageNodes"`
	StorageNodesUp   int    `json:"storageNodesUp"`
	Partitions       int    `json:"partitions"`
	PartitionsQuorum int    `json:"partitionsQuorum"`
	PartitionsAllOk  int    `json:"partitionsAllOk"`
}

type FreeSpace struct {
	Available int64 `json:"available"`
	Total     int64 `json:"total"`
}

type NodeRole struct {
	Zone     string   `json:"zone"`
	Capacity *int64   `json:"capacity"`
	Tags     []string `json:"tags"`
}

type Node struct {
	ID              string     `json:"id"`
	Hostname        *string    `json:"hostname"`
	Addr            *string    `json:"addr"`
	GarageVersion   *string    `json:"garageVersion"`
	IsUp            bool       `json:"isUp"`
	Draining        bool       `json:"draining"`
	LastSeenSecsAgo *int64     `json:"lastSeenSecsAgo"`
	Role            *NodeRole  `json:"role"`
	DataPartition   *FreeSpace `json:"dataPartition"`
	MetaPartition   *FreeSpace `json:"metadataPartition"`
	ResyncQueueLen  *int64     `json:"resyncQueueLen"`
}

type ClusterStatus struct {
	LayoutVersion int64  `json:"layoutVersion"`
	Nodes         []Node `json:"nodes"`
}

type ClusterStatistics struct {
	BucketCount *int64 `json:"bucketCount"`
	DataAvail   *int64 `json:"dataAvail"`
	Freeform    string `json:"freeform"`
}

type ClusterLayout struct {
	Version           int64             `json:"version"`
	StagedRoleChanges []json.RawMessage `json:"stagedRoleChanges"`
}

type BlockError struct {
	BlockHash  string `json:"blockHash"`
	ErrorCount int64  `json:"errorCount"`
	Refcount   int64  `json:"refcount"`
}
