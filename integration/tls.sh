#!/bin/sh
# Run from the repository root on a Linux Docker host.
set -eu
tmp=$(mktemp -d)
proxy=
origin=
cleanup() {
  if [ -n "$proxy" ]; then docker rm -f "$proxy" >/dev/null || true; fi
  if [ -n "$origin" ]; then docker rm -f "$origin" >/dev/null || true; fi
  rm -rf "$tmp"
}
trap cleanup EXIT
mkdir "$tmp/aliases"
sed '/http_port 8081/a\
    local_certs
' deploy/Caddyfile > "$tmp/Caddyfile"
cat > "$tmp/aliases/demo.caddy" <<'ALIAS'
alias.test {
    import pushpad_alias demo.test
}
ALIAS
cat > "$tmp/origin.conf" <<'NGINX'
server {
    listen 80;
    listen 8080;
    return 200 "$host";
}
NGINX
origin=$(docker run -d --rm -p 127.0.0.1::443 -v "$tmp/origin.conf:/etc/nginx/conf.d/default.conf:ro" nginx:1.27-alpine)
port=$(docker port "$origin" 443/tcp | cut -d: -f2)
image=caddy:2.10-alpine
pass=$(openssl rand -hex 16)
hash=$(printf '%s\n' "$pass" | docker run --rm -i "$image" caddy hash-password)
proxy=$(docker run -d --network "container:$origin" -v "$tmp:/etc/caddy:ro" \
  -e DASHBOARD_DOMAIN=panel.test -e APPLICATION_DOMAINS=demo.test \
  -e ADMIN_USER=admin -e ADMIN_HASH="$hash" "$image")
request() {
  host=$1
  path=$2
  shift 2
  curl --noproxy '*' --max-time 5 --silent --show-error --cacert "$tmp/root.crt" \
    --resolve "$host:$port:127.0.0.1" "$@" "https://$host:$port$path"
}
for i in $(seq 1 30); do
  if docker cp "$proxy:/data/caddy/pki/authorities/local/root.crt" "$tmp/root.crt" 2>/dev/null &&
    [ "$(request alias.test /)" = demo.test ]; then break; fi
  if [ "$i" = 30 ]; then docker logs "$proxy"; exit 1; fi
  sleep 1
done
[ "$(request demo.test /)" = demo.test ]
[ "$(request panel.test / -o /dev/null -w '%{http_code}')" = 401 ]
[ "$(request panel.test / -u "admin:$pass")" = panel.test ]
[ "$(request panel.test /webhooks/github/demo)" = panel.test ]
