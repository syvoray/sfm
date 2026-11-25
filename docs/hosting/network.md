# Network modes

Set one network mode in `COMPOSE_PROFILES`. Add `,qdrant` when using bundled Qdrant.

| Mode | Use it when | Ports published | Outbound calls by the proxy | What devices need |
|---|---|---|---|---|
| `http` | Private LAN or VPN | `SFM_HTTP_PORT` | None | The apps show a plaintext warning |
| `tls-provided` | You have a certificate | HTTP redirect and HTTPS | None | Trust in the signing CA |
| `tls-auto` | You have a public DNS name | HTTP redirect and HTTPS | ACME CA | Trust in the signing CA |

## Mode http

Set `SFM_BIND_ADDR` to the host's private LAN or VPN address. Keep plaintext HTTP off the
public internet.

## Mode tls-provided

Set `SFM_DOMAIN` to the name in the certificate. Set `SFM_TLS_CERT_FILE` and
`SFM_TLS_KEY_FILE` to absolute paths on the host. Use the full PEM chain and an unencrypted
PEM key restricted to root. Preflight checks expiry and that the key matches the certificate.
Caddy uses the supplied files with ACME and OCSP stapling disabled.

After renewal, recreate the proxy so Docker binds the current files even if the renewal
process replaced them by renaming.

```sh
sudo /opt/sfm/infra/scripts/prod.sh up --force-recreate proxy-tls-provided
```

If you use a private CA, install its trust root in the system trust store on each device.

## Mode tls-auto

Point the public DNS A and, if applicable, AAAA records at the host. Open ports 80 and 443
for the HTTP and TLS-ALPN challenges. Set `SFM_DOMAIN` and `SFM_ACME_EMAIL` in `.env`.
ACME is the only outbound call the proxy makes, to the configured CA and its staging endpoint
when the issuer uses one for retries. To rehearse issuance, set:

```dotenv
SFM_ACME_CA=https://acme-staging-v02.api.letsencrypt.org/directory
```

Keep the `caddy_data` volume across upgrades and restores. Deleting it forces new issuance,
which counts toward the CA's rate limits.

## How the apps reach the server

Run SFM on a Docker host on your LAN. Devices on the LAN or a VPN can connect directly.
For internet access, use TLS at Caddy or at your existing reverse proxy. The apps use the
device's system trust store.

## Behind another reverse proxy

If a proxy already owns ports 80 and 443 on this host, set the SFM mode to `http` with
`SFM_BIND_ADDR=127.0.0.1` and `SFM_HTTP_PORT=8080`. Terminate TLS at your existing proxy.
Set `SFM_PROXY_TRUSTED_PROXIES` to the source address or CIDR that Caddy actually sees.
For a proxy on the same host this can be the Docker gateway. Inspect it on the host:

```sh
sudo docker network inspect sfm-prod_edge -f '{{range .IPAM.Config}}{{.Gateway}}{{end}}'
```

The outer proxy must preserve `Host` and set `X-Forwarded-For` and `X-Forwarded-Proto`.
Disable request and response buffering for tus uploads and server-sent events. Allow at
least `SFM_MAX_UPLOAD_BYTES` (50 GiB by default) and an idle timeout longer than a minute.
Caddy reads the chain from its trusted peer toward the client and sends the resolved
client IP to SFM. SFM trusts forwarded addresses from the Caddy-facing Docker subnet.

## Switching modes

Edit `COMPOSE_PROFILES` and the settings for the new mode, then run `prod.sh up`. It removes
the previous proxy for this project before starting the new one. When leaving `tls-provided`,
clear `SFM_TLS_CERT_FILE` and `SFM_TLS_KEY_FILE` so that preflight no longer needs those paths.
Automatic redirects target the default HTTPS port. When clients use a custom public HTTPS
port, give them the full HTTPS URL.

## Firewall

Open only the proxy ports needed by your network mode. The two metrics ports bind to
`127.0.0.1`. Use `prod.sh ps` to see the published endpoints.
