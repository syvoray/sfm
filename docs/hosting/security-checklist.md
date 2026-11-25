# Security checklist

- [ ] Protect the production `.env` with mode `600` and root ownership on a root-managed host.
  Restrict `config/ai.env` the same way when you use AI bootstrap.
- [ ] Generate unique values for the database password and `SFM_SECRET_KEY`. Follow
  [Configure](install.md#configure).
- [ ] Store a copy of `SFM_SECRET_KEY` outside the Docker host in a protected location. A restore
  requires the original key.
- [ ] Use HTTPS outside a private LAN or VPN. Choose `tls-provided` or `tls-auto`, or terminate TLS
  at your existing proxy. The apps show a warning when allowing private HTTP. See
  [Network modes](network.md).
- [ ] Create the first administrator immediately after starting the stack. Keep it private until
  the account exists. See [First administrator setup](install.md#create-the-first-administrator).
- [ ] Open only the proxy ports in the firewall. Use `prod.sh ps` to confirm that PostgreSQL, Tika
  and Qdrant have no published ports and that both metrics ports bind to loopback.
- [ ] Set `SFM_PROXY_TRUSTED_PROXIES` to the addresses Caddy sees from your outer proxy. Correct
  client addresses are needed for login rate limits.
- [ ] Set `SFM_AI_EXTERNAL=deny` when AI must stay local. For any external roles you enable, review
  the data sent and set daily budgets. See [Privacy](privacy.md).
- [ ] Keep bundled Qdrant on the internal network. If you use your own instance, keep it on a
  private network, set an API key and choose a dedicated collection prefix. See
  [Vector database](vector-database.md).
- [ ] Keep Tika on its separate internal network and keep the extraction images updated.
- [ ] Schedule backups, encrypt off-host copies and rehearse a restore into a separate project.
  Backups contain file contents and password hashes. Deleted files can remain in retained copies.
  See [Backup and restore](backup-restore.md).
- [ ] Read the release notes and upgrade promptly when new releases are available. See
  [Upgrade](upgrade.md).
- [ ] Update the host operating system and Docker. Use key authentication for SSH.
- [ ] Keep log rotation enabled and keep credentials out of logs. Restrict access to logs and
  check them before sharing. See [Logs](operations.md#logs).
- [ ] Report vulnerabilities through the private channel in [SECURITY.md](../../SECURITY.md).
