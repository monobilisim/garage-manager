#!/usr/bin/env bash
# Starts a single-node Garage for local development on 127.0.0.1:3900-3903.
# Usage: GARAGE_BIN=/path/to/garage scripts/dev-garage.sh   (stop with: kill $(cat $DIR/garage.pid))
set -euo pipefail
GARAGE_BIN=${GARAGE_BIN:-garage}
DIR=${DIR:-/tmp/garage-manager-dev}
TOKEN=${GARAGE_ADMIN_TOKEN:-dev-admin-token-0123456789abcdef0123456789abcdef}
mkdir -p "$DIR"
cat > "$DIR/garage.toml" <<EOF
metadata_dir = "$DIR/meta"
data_dir = "$DIR/data"
db_engine = "sqlite"
replication_factor = 1
rpc_bind_addr = "127.0.0.1:3901"
rpc_public_addr = "127.0.0.1:3901"
rpc_secret = "$(printf '%064d' 0)"

[s3_api]
s3_region = "garage"
api_bind_addr = "127.0.0.1:3900"
root_domain = ".s3.localhost"

[s3_web]
bind_addr = "127.0.0.1:3902"
root_domain = ".web.localhost"

[admin]
api_bind_addr = "127.0.0.1:3903"
admin_token = "$TOKEN"
EOF
"$GARAGE_BIN" -c "$DIR/garage.toml" server > "$DIR/garage.log" 2>&1 &
echo $! > "$DIR/garage.pid"
sleep 2
NODE=$("$GARAGE_BIN" -c "$DIR/garage.toml" node id -q | cut -d@ -f1)
if "$GARAGE_BIN" -c "$DIR/garage.toml" layout show | grep -q "No nodes currently have a role"; then
  "$GARAGE_BIN" -c "$DIR/garage.toml" layout assign -z dev -c 10G "$NODE"
  "$GARAGE_BIN" -c "$DIR/garage.toml" layout apply --version 1
fi
echo "Garage running. export GARAGE_ADMIN_ENDPOINT=http://127.0.0.1:3903 GARAGE_ADMIN_TOKEN=$TOKEN"
