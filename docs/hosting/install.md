# Install SFM on a Linux host

## Requirements

Use an x86-64 or ARM64 Linux host with Git, Docker Engine 28.0.0 or later, and the Docker
Compose plugin (tested with Compose v5.1.4). SFM relies on Docker's loopback isolation for
first-time setup and metrics. [Docker port publishing](https://docs.docker.com/engine/network/port-publishing/#publishing-ports)

See [sizing.md](sizing.md) for memory and disk estimates. Automatic TLS needs a public DNS
name pointing to the host and internet access to ports 80 and 443.

## Get the files

Replace `X.Y.Z` with the release to install. The checkout and server image must use the same
release.

```sh
sudo git clone --branch vX.Y.Z --depth 1 https://github.com/syvoray/sfm.git /opt/sfm
```

## Configure

```sh
cd /opt/sfm/infra/compose/prod
sudo cp .env.example .env
sudo chmod 600 .env
sudoedit .env
```

Set `SFM_VERSION` to the release number without the leading `v`. Generate fresh values for
`SFM_POSTGRES_PASSWORD` and `SFM_SECRET_KEY`, respectively.

```sh
head -c 24 /dev/urandom | base64 | tr '+/' '-_' | tr -d '='
head -c 32 /dev/urandom | base64
```

Keep a copy of the master key outside this host, for example in a password manager.
Restoring a backup requires the same key. For the first start, use HTTP on loopback until
the administrator account exists.

```dotenv
COMPOSE_PROFILES=http,qdrant
SFM_BIND_ADDR=127.0.0.1
SFM_HTTP_PORT=8080
```

Omit `qdrant` and configure the connection if you
[use your own vector database](vector-database.md#use-your-own-qdrant). After setup, switch
to the [network mode](network.md) you plan to use.

## Check

```sh
sudo /opt/sfm/infra/scripts/prod.sh check
```

The check ends with `prod-check: OK` on success. A line such as
`ERROR SFM_VERSION: is empty. Fix: set it to the release you install, for example 1.0.0`
identifies what to fix before starting. The stack refuses to start while any error remains.

## Start

```sh
sudo /opt/sfm/infra/scripts/prod.sh up
sudo /opt/sfm/infra/scripts/prod.sh ps
curl -fsS http://127.0.0.1:8080/healthz
```

The first start downloads the images and waits for the services to become healthy. The
health check returns `{"status":"ok"}`.

## Create the first administrator

The first account becomes the administrator. Until it exists, anyone who reaches the server
can claim it. `prod.sh up` warns while setup is open.

Create the account interactively on the server.

```sh
sudo /opt/sfm/infra/scripts/prod.sh exec server sfm admin user create \
  --email you@example.org --name "Your Name" --role admin
```

For automation, use `exec -T` and provide the password as the first line of standard input.
For setup through the app, open an SSH tunnel and connect the app to `http://localhost:8080`.
The first-run screen uses `POST /v1/setup` to create the account.

```sh
ssh -N -L 8080:127.0.0.1:8080 you@files.example.org
```

After setup, choose your network mode and update the bind address and ports for the
intended interface. Use TLS for public access, then run `prod.sh up` again.

## Configure AI

AI is optional. Open **Administration › AI** in the app and follow [ai-recipes.md](ai-recipes.md)
to choose local models, a cloud provider, or a mix. Review [Privacy](privacy.md) before enabling
external roles.

## Back up from day one

Create a backup as soon as the installation is running. See [backup and restore](backup-restore.md).

## Everyday commands

```sh
sudo /opt/sfm/infra/scripts/prod.sh ps
sudo /opt/sfm/infra/scripts/prod.sh logs -f --tail 100 server worker
sudo /opt/sfm/infra/scripts/prod.sh restart server
sudo /opt/sfm/infra/scripts/prod.sh down
sudo /opt/sfm/infra/scripts/prod.sh up
```

`down` stops the stack and preserves its volumes. `down -v` deletes the volumes and their data.
