<div align="center">
  <a href="https://mono.tr/">
    <img src="https://r2.mono.tr/logo/Mono-Logo.svg" width="340"/>
  </a>

  <h1 align="center">garage-manager</h1>
</div>

`garage-manager` manages a [Garage](https://garagehq.deuxfleurs.fr/) S3 cluster from the terminal: buckets, keys, permissions, quotas, website access, admin tokens and cluster health. It talks only to the Garage Admin API v2, so it runs from any machine that can reach a node; no SSH or root on the Garage hosts.

It enforces limits that Garage leaves optional: every bucket gets a size quota, bucket names start with a customer identifier, and quotas stay within a minimum and maximum. `audit` reports what breaks these rules.

Tested with Garage v2.6.0.

## Features

* **Buckets**: create with quota and key in one step, list with usage against quota, quota changes, aliases, website access, CORS and lifecycle rules, incomplete upload cleanup, delete (empty buckets only).
* **Keys**: create, import, rename, expiration, bucket create permission, per-bucket read/write/owner permissions, delete.
* **Provision**: bucket + key with the same name + read/write access, credentials printed once.
* **Limits**: required quota, min/max quota, default quota, customer prefixes and a name pattern, warning thresholds. Editable in the TUI settings tab.
* **Audit**: buckets without quota or near their quota, keys that can create buckets, expiring keys and admin tokens, full-scope admin tokens, nodes down or without a role, staged layout changes, block errors. Exit code 1 for warnings, 2 for critical findings.
* **Cluster**: health, nodes, statistics, layout, admin tokens.
* **Any Admin API endpoint**: `garage-manager api <Endpoint>` for layout changes, workers, blocks, repair and snapshots.
* **JSON API**: `garage-manager serve` for dashboards and reports (read-only).
* **TUI** for interactive work, **CLI** with `--json` and `--dry-run` for scripts.

## Installation

Download a binary from the [Releases](https://github.com/monobilisim/garage-manager/releases) page, or build from source (Go 1.24+):

```bash
git clone https://github.com/monobilisim/garage-manager.git
cd garage-manager
make build
sudo make install
```

## Configuration

garage-manager reads the first file found from `--config`, `$GARAGE_MANAGER_CONFIG`, `~/.config/garage-manager/config.yaml` and `/etc/garage-manager.yaml`. `garage-manager config init` writes one with default limits; see [`garage-manager.example.yaml`](garage-manager.example.yaml).

```yaml
endpoint: "http://garage-node:3903"
tokenFile: "/etc/garage-manager.token"
s3Endpoint: "https://s3.example.com"
region: "garage"

limits:
  quota:
    required: true
    min: 1GiB
    max: 10TiB
    default: ""
  naming:
    customers: [acme, globex]
    pattern: '^[a-z0-9][a-z0-9-]{2,62}$'
    enforce: error
  warnings:
    usageWarnPercent: 80
    usageCritPercent: 95
    keyExpiryDays: 14
    unfinishedUploads: 10GiB
```

| Variable | Description |
|----------|-------------|
| `GARAGE_ADMIN_ENDPOINT` | Admin API URL, overrides `endpoint` |
| `GARAGE_ADMIN_TOKEN` | Admin token, overrides `token` / `tokenFile` |
| `GARAGE_MANAGER_CONFIG` | Config file path |
| `GARAGE_MANAGER_API_TOKEN` | Bearer token required by `serve` (optional) |

Sizes accept binary units (`500GiB`, `1T`) and decimal units (`500GB`). Output always uses binary units.

## Usage

### Interactive mode

Run without arguments:

```bash
garage-manager
```

Tabs: Buckets, Keys, Tokens, Cluster, Audit, Settings. Press `?` in the TUI for all keys.

### CLI

```bash
# Bucket with quota and a new key
garage-manager bucket create acme-prod-media --quota 500GiB --new-key

# Same, as one step with read/write access
garage-manager provision acme-prod-media --quota 500GiB

# Check a name and quota without creating anything
garage-manager --dry-run bucket create acme-prod-media --quota 500GiB

# Buckets, buckets without quota first
garage-manager bucket list --sort usage
garage-manager bucket list --unlimited --json

# Quota, website access, rules
garage-manager bucket quota acme-prod-media --max-size 1TiB --max-objects 1000000
garage-manager bucket website acme-prod-site on --index index.html --error 404.html
garage-manager bucket cors acme-prod-site set -f cors.json
garage-manager bucket lifecycle acme-prod-logs set -f lifecycle.json
garage-manager bucket cleanup-uploads acme-prod-media --older-than 168h

# Keys
garage-manager key create acme-backup --expires 2027-06-30
garage-manager key allow acme-backup acme-prod-media --perm r
garage-manager key deny acme-backup acme-prod-media --perm w
garage-manager key create-bucket-perm acme-backup off

# Cluster and audit
garage-manager cluster status
garage-manager audit            # exit 0 / 1 (warn) / 2 (crit)
garage-manager audit --json

# Any Admin API endpoint
garage-manager api GetClusterLayout
garage-manager api LaunchRepairOperation -d '{"repairType":"tables"}'
garage-manager api GetBucketInfo -p globalAlias=acme-prod-media
```

### JSON API

`garage-manager serve` serves the same data as read-only JSON over HTTP, for dashboards, reports or a quick look from a browser. It never changes anything in Garage and never returns secret keys.

Access is limited by client network, by a bearer token, or by both:

```yaml
api:
  listen: "10.0.0.5:8080"            # default 127.0.0.1:8080
  allowedNetworks: ["10.0.0.0/8"]    # only these clients; required for a non-loopback address
  tokenFile: "/etc/garage-manager-api.token"   # optional: also require "Authorization: Bearer <token>"
```

* **Internal network only**: set `listen` to an internal address and `allowedNetworks` to your internal ranges. Open `http://10.0.0.5:8080/v1/buckets` in a browser.
* **Token**: set `tokenFile` (or `GARAGE_MANAGER_API_TOKEN`, at least 32 characters, `openssl rand -hex 32`). With only a token, the API listens on loopback; put a TLS reverse proxy in front for remote access.

The API is plain HTTP. A systemd unit is in [`garage-manager-api.service`](garage-manager-api.service).

The API only reads, so it can use its own read-only admin token while the CLI on the same host uses a token that can write. Put `GARAGE_ADMIN_TOKEN=<read-only token>` in `/etc/default/garage-manager` (mode 0600); the unit loads it and it overrides `tokenFile`.

| Method | Path | Description |
|--------|------|-------------|
| GET | `/healthz` | Health check (no auth) |
| GET | `/v1/buckets` | Buckets with usage and quota. Filters: `?customer=acme`, `?website=true`, `?noquota=true` |
| GET | `/v1/buckets/{name}` | One bucket |
| GET | `/v1/keys` | Keys (no secrets) |
| GET | `/v1/keys/{id}` | One key with its buckets and permissions (no secret) |
| GET | `/v1/cluster` | Health, layout version and nodes |
| GET | `/v1/audit` | Audit findings |

```bash
curl -H "Authorization: Bearer $TOKEN" 'http://127.0.0.1:8080/v1/buckets?customer=acme'
```

```json
[
  {
    "name": "acme-prod-media",
    "id": "f750f676a90b...",
    "aliases": ["acme-prod-media"],
    "created": "2026-12-24T08:05:42.458Z",
    "bytes": 340000000,
    "objects": 1,
    "quotaBytes": 1099511627776,
    "quotaObjects": null,
    "usagePercent": 0,
    "website": false,
    "unfinishedUploads": 0,
    "unfinishedMultipartBytes": 0,
    "customer": "acme",
    "keys": [{"accessKeyId": "GK5c27...", "name": "acme-prod-media", "permissions": {"read": true, "write": true, "owner": false}}]
  }
]
```

Sizes are bytes. `usagePercent` and `quotaBytes` are `null` for buckets without a size quota. `customer` is the configured customer prefix the name starts with, or empty.

### Public buckets

Garage has no anonymous S3 read and no bucket policies. The way to serve a bucket publicly is website access: objects are served read-only on the web endpoint (`s3_web` in `garage.toml`). `bucket website <bucket> on` enables it.

### Quotas

Garage checks quotas when objects are written. They are not proven to be exact under many concurrent uploads, so treat them as limits that can be slightly exceeded.

## Development

```bash
make test
GARAGE_BIN=/path/to/garage make dev-garage   # single-node Garage on 127.0.0.1:3900-3903
export GARAGE_ADMIN_ENDPOINT=http://127.0.0.1:3903 GARAGE_ADMIN_TOKEN=dev-admin-token-0123456789abcdef0123456789abcdef
go run .
```

## License

GNU General Public License v3.0. See [LICENSE](LICENSE).
